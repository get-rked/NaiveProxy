package forwardproxy

import (
    "encoding/json"
    "fmt"
    "net"
    "net/http"
    "net/http/httptest"
    "os"
    "path/filepath"
    "strings"
    "sync"
    "testing"
    "time"
)

func TestConcurrentAccountingLoad(t *testing.T) {
    path:=filepath.Join(t.TempDir(),"usage.json")
    s,err:=newAccountingStore(path)
    if err!=nil { t.Fatal(err) }
    var wg sync.WaitGroup
    start:=make(chan struct{})
    for i:=0;i<1000;i++ {
        wg.Add(1)
        go func(i int){
            defer wg.Done()
            <-start
            user:=fmt.Sprint(i%500)
            direction:="download"
            if i<500 { direction="upload" }
            if err:=s.session(user,1,"127.0.0.1","load");err!=nil { t.Error(err);return }
            defer s.session(user,-1,"127.0.0.1","load")
            for j:=0;j<100;j++ {
                n,err:=s.reserve(user,4096,819200)
                if err!=nil || n!=4096 { t.Errorf("reserve: %d %v",n,err);return }
                if err:=s.commitDirection(user,n,n,direction);err!=nil { t.Error(err);return }
            }
        }(i)
    }
    close(start)
    for i:=0;i<5;i++ { if err:=s.flush();err!=nil { t.Fatal(err) } }
    wg.Wait()
    if err:=s.flush();err!=nil { t.Fatal(err) }
    restored,err:=newAccountingStore(path)
    if err!=nil { t.Fatal(err) }
    for i:=0;i<500;i++ {
        v:=restored.usage(fmt.Sprint(i))
        if v.ActiveSessions!=0 || v.ActiveDevices!=0 || v.UploadedBytes!=409600 || v.DownloadedBytes!=409600 || v.UsedBytes!=819200 {
            t.Fatalf("user %d: %+v",i,v)
        }
    }
}

func TestLargeUsageAndHistoryCompaction(t *testing.T) {
    path:=filepath.Join(t.TempDir(),"usage.json")
    v:=accountUsage{UsedBytes:1234}
    for i:=0;i<4500;i++ {
        v.ActiveDeviceDetails=append(v.ActiveDeviceDetails,activeDeviceDetails{UserAgent:strings.Repeat("x",1024)})
    }
    raw,err:=json.Marshal(accountUsageDocument{Users:map[string]accountUsage{"a":v}})
    if err!=nil || len(raw)<=4<<20 { t.Fatal("bad fixture") }
    if err=os.WriteFile(path,raw,0600);err!=nil { t.Fatal(err) }
    s,err:=newAccountingStore(path)
    if err!=nil { t.Fatal(err) }
    if got:=s.usage("a");got.UsedBytes!=1234 || len(got.ActiveDeviceDetails)!=32 { t.Fatal("history migration failed") }
}

func TestGeoWaitDoesNotBlockTraffic(t *testing.T) {
    entered,release:=make(chan struct{}),make(chan struct{})
    srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
        close(entered)
        <-release
        fmt.Fprint(w,`{"success":true,"country_code":"US","country":"United States","city":"Test"}`)
    }))
    defer srv.Close()
    s,err:=newAccountingStore(filepath.Join(t.TempDir(),"usage.json"))
    if err!=nil { t.Fatal(err) }
    s.geoIP.client=srv.Client()
    s.geoIP.client.Transport=rewriteHostTransport{base:srv.Client().Transport,target:srv.URL}
    s.startFlushLoop()
    defer s.close()
    defer close(release)
    go s.session("a",1,"8.8.8.8","test")
    select { case <-entered: case <-time.After(3*time.Second): t.Fatal("no worker") }
    done:=make(chan error,1)
    go func(){ done<-s.addBytes("b",100) }()
    select { case err:=<-done: if err!=nil { t.Fatal(err) }; case <-time.After(time.Second): t.Fatal("traffic blocked") }
}

func TestLiveChangesAndCachedPolicy(t *testing.T) {
    s,err:=newAccountingStore(filepath.Join(t.TempDir(),"usage.json"))
    if err!=nil { t.Fatal(err) }
    s.sessions=make(map[*quotaTracker]struct{})
    s.policyPath=filepath.Join(t.TempDir(),"policy")
    if err=os.WriteFile(s.policyPath,[]byte(`{"users":{"a":{"traffic_limit_bytes":42}}}`),0600);err!=nil { t.Fatal(err) }
    users:=[][]string{{"a","one"},{"b","two"}}
    if err=s.applyChange(liveChange{Operation:"sync",Users:users});err!=nil { t.Fatal(err) }
    if err=os.Remove(s.policyPath);err!=nil { t.Fatal(err) }
    if p,e:=s.policy(s.policyPath,"a");e!=nil || p.TrafficLimitBytes!=42 { t.Fatal("cache miss") }
    s.reloadPolicies()
    if _,e:=s.policy(s.policyPath,"a");e==nil { t.Fatal("missing policy allowed") }
    if err=s.applyChange(liveChange{Operation:"users.create",Username:"new",Users:append(users,[]string{"new","pw"})});err==nil || len(s.credentials)!=2 {
        t.Fatal("missing policy allowed a new account")
    }
    a,b:=&quotaTracker{},&quotaTracker{}
    if !s.register(a,"Basic "+string(EncodeAuthCredentials("a","one"))) || !s.register(b,"Basic "+string(EncodeAuthCredentials("b","two"))) { t.Fatal("auth") }
    users[0][1]="new"
    if err=s.applyChange(liveChange{Operation:"users.rotate",Users:users});err!=nil { t.Fatal(err) }
    select { case <-a.revoked: default: t.Fatal("old session retained") }
    if _,e:=s.policy(s.policyPath,"a");e==nil { t.Fatal("rotation bypassed a missing policy") }
    select { case <-b.revoked: t.Fatal("unrelated session revoked"); default: }
    s.unregister(a)
    s.unregister(b)
    s.addBytes("a",64)
    users[0][0]="c"
    if err=s.applyChange(liveChange{Operation:"users.rename",Username:"a",NewUsername:"c",Users:users});err!=nil || s.usage("c").UsedBytes!=64 { t.Fatal("rename",err) }
    if err=s.applyChange(liveChange{Operation:"users.reset-traffic",Username:"c",Users:users});err!=nil || s.usage("c").UsedBytes!=0 { t.Fatal("reset",err) }
    if err=s.applyChange(liveChange{Operation:"users.delete",Username:"c",Users:users[1:]});err!=nil || len(s.credentials)!=1 { t.Fatal("delete",err) }
}

func BenchmarkParallelAccounting(b *testing.B) {
    s,err:=newAccountingStore("")
    if err!=nil { b.Fatal(err) }
    b.SetBytes(65536)
    b.RunParallel(func(pb *testing.PB){
        for pb.Next() {
            n,_:=s.reserve("shared",65536,0)
            if err:=s.commitDirection("shared",n,n,"download");err!=nil { b.Error(err) }
        }
    })
}

func TestLiveControlSocketPermissionsAndShutdown(t *testing.T) {
    s,err:=newAccountingStore("")
    if err!=nil { t.Fatal(err) }
    path:=filepath.Join(t.TempDir(),"live.sock")
    if err=s.listenControl(path);err!=nil { t.Fatal(err) }
    s.startFlushLoop()
    info,err:=os.Stat(path)
    if err!=nil || info.Mode().Perm()!=0600 { t.Fatal("unsafe endpoint",err) }
    conn,err:=net.DialTimeout("unix",path,time.Second)
    if err!=nil { t.Fatal(err) }
    defer conn.Close()
    conn.SetDeadline(time.Now().Add(2*time.Second))
    // A non-root runner may be disconnected before it can even send.
    err=json.NewEncoder(conn).Encode(liveChange{Operation:"sync",Users:[][]string{{"alice","private"}}})
    var ok bool
    if err==nil { err=json.NewDecoder(conn).Decode(&ok) }
    if os.Geteuid()==0 && (err!=nil || !ok) { t.Fatal("root sync failed",err) }
    if os.Geteuid()!=0 && ok { t.Fatal("unprivileged sync accepted") }
    if err=s.close();err!=nil { t.Fatal(err) }
    if _,err=os.Stat(path);!os.IsNotExist(err) { t.Fatal("socket not removed") }
}

func TestCounterFailureKeepsOriginalAndRetries(t *testing.T) {
    dir:=t.TempDir()
    s,err:=newAccountingStore(filepath.Join(dir,"missing","usage.json"))
    if err!=nil { t.Fatal(err) }
    if err=s.addBytes("a",1024);err!=nil { t.Fatal(err) }
    if err=s.applyChange(liveChange{Operation:"users.reset-traffic",Username:"a",Users:[][]string{{"a","one"}}});err==nil {
        t.Fatal("accepted failed durable reset")
    }
    if s.usage("a").UsedBytes!=1024 { t.Fatal("counter lost") }
    if err=s.flush();err==nil { t.Fatal("expected write error") }
    if err=os.Mkdir(filepath.Dir(s.path),0700);err!=nil { t.Fatal(err) }
    if err=s.flush();err!=nil { t.Fatal(err) }
    restored,err:=newAccountingStore(s.path)
    if err!=nil || restored.usage("a").UsedBytes!=1024 { t.Fatal("retry failed",err) }
}

func TestBatchSessionWritesAndFinalFlush(t *testing.T) {
    path:=filepath.Join(t.TempDir(),"usage.json")
    s,err:=newAccountingStore(path)
    if err!=nil { t.Fatal(err) }
    for i:=0;i<500;i++ {
        if err=s.session("a",1,"127.0.0.1","client");err!=nil { t.Fatal(err) }
        if err=s.session("a",-1,"127.0.0.1","client");err!=nil { t.Fatal(err) }
    }
    if _,err=os.Stat(path);!os.IsNotExist(err) { t.Fatal("session wrote synchronously") }
    s.startFlushLoop()
    if err=s.close();err!=nil { t.Fatal(err) }
    restored,err:=newAccountingStore(path)
    if err!=nil || restored.usage("a").LastSeen.IsZero() { t.Fatal("lost last connection on shutdown",err) }
}
