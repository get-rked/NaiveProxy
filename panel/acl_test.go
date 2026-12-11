package main

import (
 "encoding/json"
 "net/http"
 "net/http/httptest"
 "strings"
 "testing"
)

func TestForwardProxyACLHTTPReadsRulesThroughManagerSocket(t *testing.T) {
 path:=startManagerTestSocket(t,func(req managerRequest) managerResponse {
  if req.Operation!="acl.get"||len(req.Payload)!=0{t.Errorf("unexpected request: %+v",req)}
  return managerResponse{OK:true,Data:json.RawMessage(`{"rules":[{"action":"deny","subjects":["127.0.0.0/8","::1/128"]},{"action":"allow","subjects":["all"]}]}`)}
 })
 s:=&server{manager:newManagerClient(path)}
 w:=httptest.NewRecorder()
 s.forwardProxyACL(w,httptest.NewRequest(http.MethodGet,"/api/acl",nil))
 if w.Code!=http.StatusOK{t.Fatalf("ACL endpoint returned %d: %s",w.Code,w.Body.String())}
 var got forwardProxyACLResponse
 if err:=json.Unmarshal(w.Body.Bytes(),&got);err!=nil{t.Fatal(err)}
 if len(got.Rules)!=2||got.Rules[0].Action!="deny"||strings.Join(got.Rules[0].Subjects," ")!="127.0.0.0/8 ::1/128"||got.Rules[1].Action!="allow"||strings.Join(got.Rules[1].Subjects," ")!="all"{t.Fatalf("unexpected ACL response: %s",w.Body.String())}
 if allowedManagerOperations["acl.update"]||allowedManagerOperations["acl.set"]{t.Fatal("ACL mutation unexpectedly enabled")}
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
