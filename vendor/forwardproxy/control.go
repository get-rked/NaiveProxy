package forwardproxy

import (
    "bytes"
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
        ok:=rootPeer(conn) && dec.Decode(&req)==nil && s.applyChange(req)==nil
        _=json.NewEncoder(conn).Encode(ok)
        conn.Close()
    }
}

func containsCredential(creds [][]byte, key []byte) bool {
    for _,v:=range creds { if bytes.Equal(v,key) { return true } }
    return false
}

func (s *accountingStore) register(q *quotaTracker,header string) bool {
    s.authMu.Lock()
    defer s.authMu.Unlock()
    _,token,_:=strings.Cut(header," ")
    if !containsCredential(s.credentials,[]byte(token)) { return false }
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
    s.authMu.Lock()
    prev:=s.credentials
    s.credentials=next
    for q:=range s.sessions {
        if !containsCredential(next,q.key) {
            select { case <-q.revoked: default: close(q.revoked) }
        }
    }
    s.authMu.Unlock()
    if c.Operation=="users.rename" || c.Operation=="users.delete" {
        deadline:=time.Now().Add(8*time.Second)
        for {
            s.mu.Lock()
            ready:=s.users[c.Username].ActiveSessions==0 && s.reserved[c.Username]==0
            s.mu.Unlock()
            if ready { break }
            if time.Now().After(deadline) {
                s.authMu.Lock()
                s.credentials=prev
                s.authMu.Unlock()
                return errors.New("sessions still draining")
            }
            time.Sleep(10*time.Millisecond)
        }
    }
    s.mu.Lock()
    switch c.Operation {
    case "users.reset-traffic":
        v:=s.users[c.Username]
        v.UsedBytes,v.UploadedBytes,v.DownloadedBytes=0,0,0
        s.users[c.Username]=v
    case "users.rename":
        old:=s.users[c.Username]
        v:=s.users[c.NewUsername]
        v.UsedBytes+=old.UsedBytes
        v.UploadedBytes+=old.UploadedBytes
        v.DownloadedBytes+=old.DownloadedBytes
        v.ActiveDeviceDetails=append(old.ActiveDeviceDetails,v.ActiveDeviceDetails...)
        if old.LastSeen.After(v.LastSeen) { v.LastSeen=old.LastSeen }
        trimHistory(&v)
        syncLastDeviceMetadata(&v)
        s.users[c.NewUsername]=v
        fallthrough
    case "users.delete":
        delete(s.users,c.Username)
        delete(s.activeClients,c.Username)
        delete(s.policyKnown,c.Username)
        delete(s.policyLimits,c.Username)
        delete(s.reserved,c.Username)
    }
    s.changed=true
    s.mu.Unlock()
    return s.flush()
}
