package forwardproxy

import (
    "crypto/subtle"
    "encoding/json"
    "errors"
    "io"
    "net"
    "os"
    "strings"
    "time"
)

// The manager owns the durable Caddyfile. Only the running service opens
// this local endpoint; "caddy validate" must never touch a live socket.
type liveChange struct {
    Config json.RawMessage
    ReloadRoutes bool
    Operation string
    Username string
    NewUsername string
    Users [][]string
}

func (s *accountingStore) listenControl(path string) error {
    ln,err:=net.Listen("unix",path)
    if err!=nil { return err }
    if err=os.Chmod(path,0600); err!=nil { ln.Close(); return err }
    s.listener=ln
    return nil
}

func (s *accountingStore) serveControl() {
    defer s.workers.Done()
    for {
        conn,err:=s.listener.Accept()
        if err!=nil { return }
        _=conn.SetDeadline(time.Now().Add(15*time.Second))
        var req liveChange
        dec:=json.NewDecoder(io.LimitReader(conn,1<<20))
        dec.DisallowUnknownFields()
        var ok any=false
        if rootPeer(conn) && dec.Decode(&req)==nil {
            if req.Operation=="health.direct" { ok=s.health.issue(req.Username) } else if s.routes!=nil && strings.HasPrefix(req.Operation,"outbounds.") { ok=s.routes.command(req) } else { ok=s.applyChange(req)==nil }
        }
        _=json.NewEncoder(conn).Encode(ok)
        conn.Close()
    }
}

func containsCredential(creds [][]byte, key []byte) bool {
    for _,v:=range creds { if subtle.ConstantTimeCompare(v,key)==1 { return true } }
    return false
}

func (s *accountingStore) register(q *quotaTracker,header string) bool {
    s.authMu.Lock()
    defer s.authMu.Unlock()
    _,token,_:=strings.Cut(header," ")
    if s.blocked[q.username] || !containsCredential(s.credentials,[]byte(token)) { return false }
    q.key=[]byte(token)
    q.revoked=make(chan struct{})
    s.sessions[q]=struct{}{}
    return true
}

func (s *accountingStore) unregister(q *quotaTracker) {
    s.authMu.Lock()
    delete(s.sessions,q)
    s.authMu.Unlock()
}

func (s *accountingStore) applyChange(c liveChange) error {
    invalid:=errors.New("invalid live user update")
    if len(c.Users)>500 { return invalid }
    next:=make([][]byte,0,len(c.Users))
    names:=make(map[string]bool)
    for _,u:=range c.Users {
        if len(u)!=2 || u[0]=="" || strings.Contains(u[0],":") || u[1]=="" || names[u[0]] { return invalid }
        names[u[0]]=true
        next=append(next,EncodeAuthCredentials(u[0],u[1]))
    }
    switch c.Operation {
    case "users.rename":
        if names[c.Username] || !names[c.NewUsername] { return invalid }
    case "users.reset-traffic":
        if !names[c.Username] { return invalid }
    case "users.delete":
        if names[c.Username] { return invalid }
    case "users.create","users.rotate","sync":
    default: return invalid
    }
    s.reloadPolicies()
    s.policyMu.RLock()
    policyErr:=s.policyErr
    s.policyMu.RUnlock()
    // A missing policy already denies every authentication via policy().
    // Do not prevent credential revocation or counter maintenance during
    // such an outage. New access and route changes must fail closed.
    if policyErr!=nil && (c.Operation=="users.create" || c.ReloadRoutes || c.Operation=="sync") {
        return policyErr
    }
    // Quiesce only the affected account. The new name must not authenticate
    // with an empty quota while the old streams finish their accounting.
    moving:=c.Operation=="users.rename" || c.Operation=="users.delete"
    s.authMu.Lock()
    if moving { s.blocked=map[string]bool{c.Username:true,c.NewUsername:true} }
    for q:=range s.sessions {
        if !containsCredential(next,q.key) {
            select { case <-q.revoked: default: close(q.revoked) }
        }
    }
    s.authMu.Unlock()
    defer func(){
        s.authMu.Lock()
        s.blocked=nil
        s.authMu.Unlock()
    }()
    if moving {
        deadline:=time.Now().Add(8*time.Second)
        for {
            s.authMu.RLock()
            active:=false
            for q:=range s.sessions {
                if q.username==c.Username { active=true; break }
            }
            s.authMu.RUnlock()
            s.mu.Lock()
            ready:=!active && s.users[c.Username].ActiveSessions==0 && s.reserved[c.Username]==0
            s.mu.Unlock()
            if ready { break }
            if time.Now().After(deadline) { return errors.New("sessions still draining") }
            time.Sleep(10*time.Millisecond)
        }
    }
    if c.ReloadRoutes {
        if s.routes==nil { return invalid }
        if st,err:=os.Lstat(s.routes.path);err!=nil || !st.Mode().IsRegular() { return invalid }
    }
    if s.routes!=nil && (moving || c.Operation=="sync" || c.ReloadRoutes) {
        if err:=s.routes.reload();err!=nil{return err}
    }
    if moving || c.Operation=="users.reset-traffic" {
        if err:=s.updateCounters(c);err!=nil { return err }
    }
    s.authMu.Lock()
    s.credentials=next
    // Also cover sessions registered during a password rotation.
    for q:=range s.sessions {
        if !containsCredential(next,q.key) {
            select { case <-q.revoked: default: close(q.revoked) }
        }
    }
    s.authMu.Unlock()
    return nil
}

// Commit the candidate snapshot before publishing changes. Other users
// keep accumulating traffic and their dirty state survives the write.
func (s *accountingStore) updateCounters(c liveChange) error {
    s.writer.Lock()
    defer s.writer.Unlock()
    snap:=&accountingStore{path:s.path,users:s.snapshot()}
    old:=snap.users[c.Username]
    switch c.Operation {
    case "users.reset-traffic":
        v:=old
        v.UsedBytes,v.UploadedBytes,v.DownloadedBytes=0,0,0
        snap.users[c.Username]=v
    case "users.rename":
        if _,exists:=snap.users[c.NewUsername];exists { return errors.New("target usage already exists") }
        snap.users[c.NewUsername]=old
        fallthrough
    case "users.delete":
        delete(snap.users,c.Username)
    }
    if err:=snap.persistLocked();err!=nil { return err }
    s.mu.Lock()
    defer s.mu.Unlock()
    if c.Operation=="users.reset-traffic" {
        v:=s.users[c.Username]
        v.UsedBytes-=old.UsedBytes
        v.UploadedBytes-=old.UploadedBytes
        v.DownloadedBytes-=old.DownloadedBytes
        s.users[c.Username]=v
    } else {
        if c.Operation=="users.rename" { s.users[c.NewUsername]=old }
        delete(s.users,c.Username)
        delete(s.activeClients,c.Username)
        delete(s.policyKnown,c.Username)
        delete(s.policyLimits,c.Username)
        delete(s.reserved,c.Username)
    }
    s.changed=true
    return nil
}
