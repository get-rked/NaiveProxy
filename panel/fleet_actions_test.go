package main

import (
 "crypto/sha256"
 "fmt"
 "net/http"
 "net/http/httptest"
 "strings"
 "sync/atomic"
 "testing"
)

func TestFleetSecretsSentOnlyToPinnedServer(t *testing.T){
 var calls atomic.Int32
 remote:=httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  calls.Add(1)
  if r.Method!="POST"||r.URL.Path!="/v1/action"{t.Error("wrong operation endpoint")}
  writeJSON(w,200,fleetResult{OK:true})
 }))
 defer remote.Close()
 s:=&server{}
 s.fleet.client=remote.Client()
 peer:=fleetPeer{Address:strings.TrimPrefix(remote.URL,"https://")}
 for _,pin:=range []string{"",strings.Repeat("0",64)}{
  peer.Pin=pin
  if _,err:=s.callFleet(t.Context(),peer,fleetRequest{Action:"copy",Password:"dummy"});err==nil{t.Fatal("untrusted request accepted")}
 }
 if calls.Load()!=0{t.Fatal("request body disclosed before pin verification")}
 peer.Pin=fmt.Sprintf("%x",sha256.Sum256(remote.Certificate().Raw))
 if r,err:=s.callFleet(t.Context(),peer,fleetRequest{Action:"diagnose"});err!=nil||!r.OK||calls.Load()!=1{t.Fatalf("expected trusted request: %v",err)}
 s.fleet.config.Controllers=[]string{peer.Pin}
 w:=httptest.NewRecorder()
 s.acceptFleet(w,httptest.NewRequest(http.MethodPost,"/v1/action",nil))
 if w.Code!=403{t.Fatal("controller without mutual TLS accepted")}
 for _,q:=range []fleetRequest{{Action:"restart",Unit:"sshd"},{Action:"shell"},{Action:"install",Commit:"HEAD"},{Action:"copy",Username:"../root"}}{
  if s.executeFleet(t.Context(),q).OK{t.Fatal("unapproved command")}
 }
}
