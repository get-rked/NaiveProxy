package main

import (
 "encoding/json"
 "net/http"
 "net/http/httptest"
 "strings"
 "sync/atomic"
 "testing"
)

func TestForwardProxyACLHTTPReadsRulesThroughManagerSocket(t *testing.T) {
 path:=startManagerTestSocket(t,func(req managerRequest) managerResponse {
  if req.Operation!="acl.get"||len(req.Payload)!=0{t.Errorf("unexpected request: %+v",req)}
  return managerResponse{OK:true,Data:json.RawMessage(`{"preset":"maximum","rules":[{"action":"deny","subjects":["127.0.0.0/8","::1/128"]},{"action":"allow","subjects":["all"]}]}`)}
 })
 s:=&server{manager:newManagerClient(path)}
 w:=httptest.NewRecorder()
 s.forwardProxyACL(w,httptest.NewRequest(http.MethodGet,"/api/acl",nil))
 if w.Code!=http.StatusOK{t.Fatalf("ACL endpoint returned %d: %s",w.Code,w.Body.String())}
 var got forwardProxyACLResponse
 if err:=json.Unmarshal(w.Body.Bytes(),&got);err!=nil{t.Fatal(err)}
 if len(got.Rules)!=2||got.Rules[0].Action!="deny"||strings.Join(got.Rules[0].Subjects," ")!="127.0.0.0/8 ::1/128"||got.Rules[1].Action!="allow"||strings.Join(got.Rules[1].Subjects," ")!="all"{t.Fatalf("unexpected ACL response: %s",w.Body.String())}
 if got.Preset!="maximum"||!allowedManagerOperations["acl.update"]||allowedManagerOperations["acl.set"]{t.Fatal("invalid ACL preset contract")}
}
func TestForwardProxyACLHTTPDoesNotInventRulesOnFailure(t *testing.T) {
 path:=startManagerTestSocket(t,func(req managerRequest) managerResponse {
  return managerResponse{Error:"forwardproxy ACL configuration is unavailable"}
 })
 s:=&server{manager:newManagerClient(path)}
 w:=httptest.NewRecorder()
 s.forwardProxyACL(w,httptest.NewRequest(http.MethodGet,"/api/acl",nil))
 if w.Code!=http.StatusServiceUnavailable||strings.Contains(w.Body.String(),`"rules"`){t.Fatalf("unexpected ACL failure: %d %s",w.Code,w.Body.String())}
}

func TestACLPresetUpdateRequiresAuthCSRFAndOnlyAllowsPresets(t *testing.T){
 s,credentials:=testServer(t)
 var calls atomic.Int32
 id:=strings.Repeat("a",64)
 s.manager=newManagerClient(startManagerTestSocket(t,func(req managerRequest)managerResponse{
  calls.Add(1)
  if req.Operation!="acl.update"||string(req.Payload)!=`{"preset":"balanced"}`{t.Errorf("unexpected request: %+v",req)}
  return managerResponse{OK:true,Data:json.RawMessage(`{"status":"accepted","operation_id":"`+id+`"}`)}
 }))
 send:=func(body string,cookie *http.Cookie,csrf string)int{
  req:=httptest.NewRequest(http.MethodPost,"/api/acl/update",strings.NewReader(body))
  if cookie!=nil{req.AddCookie(cookie)}
  if csrf!=""{req.Header.Set("X-CSRF-Token",csrf)}
  w:=httptest.NewRecorder();s.routes().ServeHTTP(w,req);return w.Code
 }
 if code:=send(`{"preset":"balanced"}`,nil,"");code!=401{t.Fatal(code)}
 cookie,csrf:=loginRequestWithCSRF(t,s,credentials)
 if code:=send(`{"preset":"balanced"}`,cookie,"");code!=403{t.Fatal(code)}
 for _,body:=range []string{`{"preset":"off"}`,`{"preset":"basic","rules":[]}`,`{}`}{
  if code:=send(body,cookie,csrf);code!=400{t.Fatalf("%s: %d",body,code)}
 }
 if code:=send(`{"preset":"balanced"}`,cookie,csrf);code!=202{t.Fatal(code)}
 if calls.Load()!=1{t.Fatalf("unexpected bridge calls: %d",calls.Load())}
}
