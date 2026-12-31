package forwardproxy

import (
    "crypto/subtle"
    "encoding/base64"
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

// Live credentials are immutable until the next complete table is published.
// Never use a secret as a map key. Always compare the original encoded value.
type credentialIndex map[string][]byte

func credentialUser(token string) string {
    raw, err := base64.StdEncoding.DecodeString(token)
    if err != nil { return "" }
    name, _, ok := strings.Cut(string(raw), ":")
    if !ok { return "" }
    return name
}

func indexCredentials(creds [][]byte) credentialIndex {
    index := make(credentialIndex, len(creds))
    for _, key := range creds {
        if user := credentialUser(string(key)); user != "" {
            index[user] = key
        }
    }
    return index
}

func (index credentialIndex) matches(user string, key []byte) bool {
    expected := index[user]
    return len(expected) != 0 && subtle.ConstantTimeCompare(expected, key) == 1
}

func (s *accountingStore) register(q *quotaTracker, header string) bool {
    _, token, _ := strings.Cut(header, " ")
    if q.username == "" { q.username = credentialUser(token) }
    s.authMu.Lock()
    defer s.authMu.Unlock()
    if s.blocked[q.username] || !s.index.matches(q.username, []byte(token)) { return false }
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
    index := indexCredentials(next)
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
        if !index.matches(q.username, q.key) {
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
            ready:=!active && s.users[c.Username].ActiveSessions==0
            if v, ok := s.counters.Load(c.Username); ok {
                counter := v.(*trafficCounter)
                counter.mu.Lock()
                ready = ready && counter.reserved == 0
                counter.mu.Unlock()
            }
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
    s.index=index
    // Also cover sessions registered during a password rotation.
    for q:=range s.sessions {
        if !index.matches(q.username, q.key) {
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
        v:=s.mergeTrafficLocked(c.Username, s.users[c.Username])
        if value, ok := s.counters.Load(c.Username); ok {
            counter := value.(*trafficCounter)
            counter.mu.Lock()
            counter.used -= old.UsedBytes
            counter.up -= old.UploadedBytes
            counter.down -= old.DownloadedBytes
            counter.mu.Unlock()
        }
        v.UsedBytes-=old.UsedBytes
        v.UploadedBytes-=old.UploadedBytes
        v.DownloadedBytes-=old.DownloadedBytes
        s.users[c.Username]=v
    } else {
        if c.Operation=="users.rename" { s.users[c.NewUsername]=old }
        delete(s.users,c.Username)
        delete(s.activeClients,c.Username)
        s.counters.Delete(c.Username)
    }
    s.invalidateUsageLocked(c.Username)
    if c.NewUsername != "" { s.invalidateUsageLocked(c.NewUsername) }
    return nil
}
