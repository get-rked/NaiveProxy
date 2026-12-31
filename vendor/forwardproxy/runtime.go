package forwardproxy

import (
    "encoding/json"
    "errors"
    "io"
    "net"
    "os"
    "sync"
    "time"
)

type geoJob struct { user, ip, agent string }

type runtimeState struct {
    health healthGrant
    routes *routeManager
    changed bool // protected by accountingStore.mu
    writer sync.Mutex
    geoJobs chan geoJob
    workers sync.WaitGroup

    reloadMu sync.Mutex
    policyMu sync.RWMutex
    policyPath string
    policyInfo os.FileInfo
    policies accountPolicyDocument
    policyErr error

    listener net.Listener
    authMu sync.RWMutex
    blocked map[string]bool
    credentials [][]byte
    index credentialIndex
    sessions map[*quotaTracker]struct{}
}

func cloneUsage(v accountUsage) accountUsage {
    v.ActiveDeviceDetails = append([]activeDeviceDetails(nil), v.ActiveDeviceDetails...)
    return v
}

// Evict only inactive records. Active streams always retain their device.
func trimHistory(v *accountUsage) bool {
    const keep = 32
    if len(v.ActiveDeviceDetails)<=keep { return false }
    n:=0
    for _, d:=range v.ActiveDeviceDetails { if !d.Active { n++ } }
    if n<=keep { return false }
    // Linear compaction, including for large legacy documents.
    out:=make([]activeDeviceDetails,0,len(v.ActiveDeviceDetails)-n+keep)
    for _,d:=range v.ActiveDeviceDetails {
        if !d.Active && n>keep { n--; continue }
        out=append(out,d)
    }
    v.ActiveDeviceDetails=out
    return true
}

// Serialize writers, but never perform JSON encoding, sync or rename under mu.
func (s *accountingStore) flush() error {
    s.writer.Lock()
    defer s.writer.Unlock()
    s.mu.Lock()
    if !s.trafficDirty.Swap(false) && !s.changed { s.mu.Unlock(); return nil }
    snap:=&accountingStore{path:s.path,users:make(map[string]accountUsage,len(s.users))}
    for name,v:=range s.users { snap.users[name]=cloneUsage(s.mergeTrafficLocked(name, v)) }
    s.changed=false
    s.mu.Unlock()
    err:=snap.persistLocked()
    if err!=nil {
        s.mu.Lock()
        s.changed=true
        s.mu.Unlock()
    }
    return err
}

func (s *accountingStore) enqueueGeo(user,ip,agent string) {
    if ip=="" { return }
    select {
    case s.geoJobs<-geoJob{user,ip,agent}:
    default: // Optional metadata. Retry on a subsequent session.
    }
}

func (s *accountingStore) enrich(job geoJob) {
    info:=s.geoIP.lookup(job.ip)
    if !geoIPInfoHasData(info) { return }
    s.mu.Lock()
    defer s.mu.Unlock()
    v:=s.users[job.user]
    for i:=range v.ActiveDeviceDetails {
        d:=&v.ActiveDeviceDetails[i]
        if d.RemoteIP!=job.ip || d.UserAgent!=job.agent { continue }
        if info.CountryCode!="" { d.CountryCode=info.CountryCode }
        if info.Country!="" { d.Country=info.Country }
        if info.Region!="" { d.Region=info.Region }
        if info.City!="" { d.City=info.City }
        if info.ASN!=0 { d.ASN=info.ASN }
        if info.ASOrganization!="" { d.ASOrganization=info.ASOrganization }
        syncLastDeviceMetadata(&v)
        s.users[job.user]=v
        s.changed=true
        return
    }
}

func (s *accountingStore) startWorkers() {
    for i:=0;i<2;i++ {
        s.workers.Add(1)
        go func(){
            defer s.workers.Done()
            for {
                select { case <-s.flushStop: return; default: }
                select {
                case <-s.flushStop: return
                case job:=<-s.geoJobs: s.enrich(job)
                }
            }
        }()
    }
    if s.policyPath!="" {
        s.workers.Add(1)
        go func(){
            defer s.workers.Done()
            tick:=time.NewTicker(500*time.Millisecond)
            defer tick.Stop()
            for {
                select {
                case <-s.flushStop: return
                case <-tick.C: s.reloadPolicies()
                }
            }
        }()
    }
    if s.listener!=nil {
        s.workers.Add(1)
        go s.serveControl()
    }
}

func readPolicies(path string)(doc accountPolicyDocument, err error) {
    if path=="" { return doc,nil }
    info,err:=os.Lstat(path)
    if err!=nil { return doc,err }
    if !info.Mode().IsRegular() || info.Mode().Perm()&0022!=0 || info.Size()>1<<20 {
        return doc,errors.New("unsafe user policy file")
    }
    f,err:=os.Open(path)
    if err!=nil { return doc,err }
    defer f.Close()
    opened,err:=f.Stat()
    if err!=nil || !os.SameFile(info,opened) { return doc,errors.New("policy changed during read") }
    dec:=json.NewDecoder(f)
    if err=dec.Decode(&doc);err!=nil { return doc,err }
    if dec.Decode(new(any))!=io.EOF || doc.Users==nil { return doc,errors.New("invalid policy document") }
    return doc,nil
}

func (s *accountingStore) reloadPolicies() {
    if s.policyPath=="" { return }
    s.reloadMu.Lock()
    defer s.reloadMu.Unlock()
    s.policyMu.RLock()
    prev:=s.policyInfo
    s.policyMu.RUnlock()
    info,err:=os.Lstat(s.policyPath)
    if err==nil && prev!=nil && os.SameFile(prev,info) && prev.Mode()==info.Mode() &&
        prev.Size()==info.Size() && prev.ModTime()==info.ModTime() { return }
    doc,err:=readPolicies(s.policyPath)
    if err!=nil { info=nil }
    s.policyMu.Lock()
    s.policies,s.policyErr,s.policyInfo=doc,err,info
    s.policyMu.Unlock()
}

func (s *accountingStore) policy(path,name string)(accountPolicy,error) {
    if path!=s.policyPath { return loadAccountPolicy(path,name) }
    s.policyMu.RLock()
    p,err:=s.policies.Users[name],s.policyErr
    s.policyMu.RUnlock()
    if err!=nil { return accountPolicy{},err }
    return checkedPolicy(p)
}
