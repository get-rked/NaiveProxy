package main

import (
 "encoding/json"
 "os"
 "path/filepath"
 "strings"
 "testing"
)

func TestRoutingDraftIsPrivateAndOrdered(t *testing.T){
 dir:=t.TempDir()
 b:=bridge{subscriptionFile:filepath.Join(dir,"subscriptions.json")}
 cfg:=defaultClientRouting()
 cfg.RoutingVersion=2
 cfg.Rules=[]clientRouteRule{
  {Action:"direct",Kind:"domain",Value:"one.example",Comment:"private note"},
  {Action:"direct",Kind:"domain",Value:"two.example"},
  {Action:"block",Kind:"domain",Value:"off.example",Disabled:true},
  {Action:"block",Kind:"domain",Value:"three.example"},
  {Action:"direct",Kind:"domain",Value:"four.example"},
 }
 raw,_:=json.Marshal(cfg)
 r:=b.handle(request{Operation:"routing.preview",Payload:raw})
 if !r.OK{t.Fatal(r.Error)}
 if _,err:=os.Stat(b.clientRoutingPath());!os.IsNotExist(err){t.Fatal("preview modified disk")}
 body,_:=json.Marshal(r.Data)
 for _,forbidden:=range []string{"private note","off.example","password","username"}{
  if strings.Contains(string(body),forbidden){t.Fatal("private or disabled row in preview",forbidden)}
 }
 if strings.Count(string(body),`["one.example","two.example"]`)!=2 || !strings.Contains(string(body),`["four.example"]`){
  t.Fatal("wrong grouping in DNS or routes",string(body))
 }
 if !b.updateClientRouting(request{Payload:raw}).OK {t.Fatal("save failed")}
 saved,err:=b.readClientRouting()
 if err!=nil || !saved.Rules[2].Disabled || saved.Rules[0].Comment!="private note" {t.Fatal("metadata lost",err)}
}

func TestTrafficCheckDoesNotModifyOrDiscloseSnapshot(t *testing.T){
 path:=filepath.Join(t.TempDir(),"usage.json")
 b:=bridge{usageFile:path}
 for _,tc:=range []struct{usage,status string}{{"2","error"},{"8","ok"}}{
  raw:=`{"users":{"sensitive-login":{"used_bytes":`+tc.usage+`,"uploaded_bytes":4,"downloaded_bytes":3}}}`
  if err:=os.WriteFile(path,[]byte(raw),0600);err!=nil{t.Fatal(err)}
  result:=b.handle(request{Operation:"diagnostics.local",Payload:json.RawMessage(`{"key":"traffic"}`)})
  payload,_:=json.Marshal(result.Data)
  after,err:=os.ReadFile(path)
  if err!=nil || string(after)!=raw || !result.OK || strings.Contains(string(payload),"sensitive-login") || !strings.Contains(string(payload),`"status":"`+tc.status+`"`){t.Fatal(result,err)}
 }
}
