package main

import (
 "encoding/json"
 "testing"
 "time"
)

func TestDiagnosticSelectionAndParallelOrder(t *testing.T) {
 ready:=make(chan struct{})
 tasks:=[]checkTask{
  {"first","first",func()(string,string){
   select {case <-ready:return "ok","";case <-time.After(2*time.Second):return "error","blocked"}
  }},
  {"second","second",func()(string,string){close(ready);return "warning",""}},
 }
 items,err:=runChecks(tasks,"")
 if err!=nil||len(items)!=2||items[0].Status!="ok"||items[1].Status!="warning" {t.Fatal(items,err)}
 items,err=runChecks(tasks,"first")
 if err!=nil||len(items)!=1||items[0].Key!="first"{t.Fatal(items,err)}
 if _,err=runChecks(tasks,"unknown");err==nil{t.Fatal("unknown check accepted")}
}

func TestTCPPreviewUsesFirstMatchAndHonoursBoundaries(t *testing.T){
 raw:=json.RawMessage(`{"route":{"rules":[{"network":"udp","action":"reject"},{"domain_suffix":["special.example"],"action":"route","outbound":"naive-out"},{"domain_suffix":["example"],"action":"reject"},{"ip_cidr":["2001:db8::/32"],"action":"route","outbound":"direct"},{"rule_set":["geo-ru"],"action":"route","outbound":"direct"}]}}`)
 for _,tc:=range []struct{target,action string; partial bool}{
  {"www.special.example","proxy",false},{"example","block",false},{"notexample","proxy",true},{"2001:db8::1","direct",false},{"192.0.2.3","proxy",true},
 }{
  got,err:=predictTCP(raw,tc.target,nil)
  if err!=nil||got.Action!=tc.action||got.Partial!=tc.partial{t.Fatalf("%s: %+v %v",tc.target,got,err)}
 }
 if _,err:=predictTCP(raw,"https://bad.example/path",nil);err==nil{t.Fatal("URL accepted")}
}
