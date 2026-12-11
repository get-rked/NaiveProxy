package main

import (
 "encoding/json"
 "net/http"
 "net/http/httptest"
 "strings"
 "testing"
)

func TestDecoyHTTPThroughManagerSocket(t *testing.T) {
 // Both pages can contain the maximum allowed HTML with characters that
 // encoding/json escapes, including <, >, and &.
 html:=strings.Repeat("<",48*1024)
 domains:=[]string{"proxy.example.com","probe.example.com"}
 path:=startManagerTestSocket(t,func(req managerRequest)managerResponse{
  switch req.Operation{
  case "decoy.get":
   data,err:=json.Marshal(panelDecoyConfig{Domains:domains,Sites:map[string]string{domains[0]:html,domains[1]:html}})
   if err!=nil{t.Error(err)}
   return managerResponse{OK:true,Data:data}
  case "decoy.update":
   var payload map[string]string
   if err:=json.Unmarshal(req.Payload,&payload);err!=nil||len(payload)!=2||payload["domain"]!=domains[0]||payload["html"]!=html{t.Errorf("invalid update payload: keys=%d error=%v",len(payload),err)}
   return managerResponse{OK:true,Data:json.RawMessage(`{"operation_id":"`+strings.Repeat("a",64)+`","status":"accepted"}`)}
  default:t.Errorf("unexpected operation %q",req.Operation);return managerResponse{Error:"unexpected operation"}
  }
 })
 s:=&server{manager:newManagerClient(path)}
 w:=httptest.NewRecorder()
 s.decoyConfig(w,httptest.NewRequest(http.MethodGet,"/api/decoy",nil))
 if w.Code!=200{t.Fatalf("GET: %d %s",w.Code,w.Body.String())}
 var cfg panelDecoyConfig
 if err:=json.Unmarshal(w.Body.Bytes(),&cfg);err!=nil||cfg.Sites[domains[0]]!=html||cfg.Sites[domains[1]]!=html{t.Fatal("decoy read did not preserve both pages")}
 body,err:=json.Marshal(panelDecoyUpdate{Domain:domains[0],HTML:html});if err!=nil{t.Fatal(err)}
 w=httptest.NewRecorder();s.updateDecoy(w,httptest.NewRequest(http.MethodPost,"/api/decoy/update",strings.NewReader(string(body))))
 if w.Code!=202{t.Fatalf("POST: %d %s",w.Code,w.Body.String())}
 for _,bad:=range []string{`{"domain":"proxy.example.com","html":"hello","sites":null}`,`{"domain":"proxy.example.com","html":""}`,`{"domain":"../etc","html":"hello"}`}{
  w=httptest.NewRecorder();s.updateDecoy(w,httptest.NewRequest(http.MethodPost,"/api/decoy/update",strings.NewReader(bad)))
  if w.Code!=400{t.Fatalf("invalid request accepted: %d",w.Code)}
 }
}
