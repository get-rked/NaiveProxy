package forwardproxy

import (
 "net"
 "path/filepath"
 "testing"
 "time"
)

func TestIPAndActivationEnforcement(t *testing.T){
 path:=filepath.Join(t.TempDir(),"usage.json")
 store,err:=newAccountingStore(path);if err!=nil{t.Fatal(err)}
 c:=userConstraints{MaxIPs:1,Days:2}
 for _,agent:=range []string{"mobile","pc"}{
  if err:=store.session("alice",1,"192.0.2.1",agent,c);err!=nil{t.Fatal(err)}
 }
 if store.session("alice",1,"192.0.2.2","mobile",c)==nil{t.Fatal("too many IPs")}
 u:=store.usage("alice")
 if u.ActiveSessions!=2||u.Activated==0||!expiredActivation(u.Activated,c.Days,u.Activated+172800){t.Fatal("bad activation")}
 for _,agent:=range []string{"mobile","pc"}{store.session("alice",-1,"192.0.2.1",agent)}
 if store.session("alice",1,"192.0.2.2","mobile",c)!=nil{t.Fatal("IP not released")}
 if err:=store.flush();err!=nil{t.Fatal(err)}
 loaded,err:=newAccountingStore(path)
 if err!=nil||loaded.usage("alice").Activated!=u.Activated{t.Fatal("activation lost")}
}
func TestPacingAcrossStreams(t *testing.T){
 var c trafficCounter
 now:=time.Now()
 if c.pace(now,125000,1,true)!=time.Second||c.pace(now,125000,1,true)!=2*time.Second||c.pace(now,125000,1,false)!=time.Second{t.Fatal("incorrect aggregate speed")}
}
func TestRuleWindowAndLiveCounters(t *testing.T){
 r:=routeRule{start:22*60,end:7*60}
 if !r.inWindow(23*60)||!r.inWindow(0)||r.inWindow(7*60){t.Fatal("overnight window")}
 m:=routeManager{handler:&Handler{}}
 if _,err:=m.compile([]byte(`{"Default":"direct","ProbeSeconds":1}`));err==nil{t.Fatal("poll frequency")}
 table,err:=m.compile([]byte(`{"Default":"direct","Rules":[{"Match":"domain:example.org","Target":"block","Set":"one"}]}`))
 if err!=nil{t.Fatal(err)}
 table.decision("alice","example.org",net.ParseIP("1.1.1.1"))
 table.choose("alice","example.org",net.ParseIP("1.1.1.1"))
 if table.hits[0].Load()!=1{t.Fatal("simulated route counted")}
}
