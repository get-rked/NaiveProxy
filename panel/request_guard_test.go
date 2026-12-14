package main
import (
 "fmt"
 "net/http"
 "net/http/httptest"
 "strings"
 "testing"
 "time"
)
func TestRequestGuardPerIPAndGlobalBudgets(t *testing.T){
 var g requestGuard
 now:=time.Now()
 for i:=0;i<int(requestPolicies[requestLogin].ipBurst);i++{done,status:=g.admit(requestLogin,"one",now);if status!=0{t.Fatal(status)};done()}
 if _,status:=g.admit(requestLogin,"one",now);status!=429{t.Fatal("IP limit",status)}
 for i:=0;i<int(requestPolicies[requestLogin].globalBurst-requestPolicies[requestLogin].ipBurst);i++{done,status:=g.admit(requestLogin,fmt.Sprint(i),now);if status!=0{t.Fatal(status)};done()}
 if _,status:=g.admit(requestLogin,"other",now);status!=429{t.Fatal("global limit",status)}
 done,status:=g.admit(requestLogin,"one",now.Add(time.Minute));if status!=0{t.Fatal("no refill",status)};done()
}
func TestRequestGuardParallelClassesAndRelease(t *testing.T){
 var g requestGuard
 now:=time.Now()
 var releases []func()
 for i:=0;i<requestPolicies[requestPublic].parallel;i++{done,status:=g.admit(requestPublic,"one",now);if status!=0{t.Fatal(status)};releases=append(releases,done)}
 if _,status:=g.admit(requestPublic,"other",now);status!=503{t.Fatal("concurrency limit",status)}
 done,status:=g.admit(requestRead,"one",now);if status!=0{t.Fatal("public traffic blocked administrator",status)};done()
 for _,release:=range releases{release()}
 done,status=g.admit(requestPublic,"one",now);if status!=0{t.Fatal("slot not released",status)};done()
}
func TestRequestGuardClientKeys(t *testing.T){
 req:=httptest.NewRequest("GET","/api/status",nil)
 req.RemoteAddr="198.51.100.11:1234";req.Header.Set("X-Real-IP","203.0.113.1")
 if got:=requestIPKey(req);got!="198.51.100.11"{t.Fatal("trusted unverified header",got)}
 req.RemoteAddr="127.0.0.1:1234";req.Header.Set("X-Real-IP","2001:db8:abcd:1234::1")
 first:=requestIPKey(req);req.Header.Set("X-Real-IP","2001:db8:abcd:1234::2")
 if first!="2001:db8:abcd:1234::/64"||requestIPKey(req)!=first{t.Fatal("IPv6 rotation bypass",first)}
 req.Header.Set("X-Real-IP","::ffff:198.51.100.11")
 if requestIPKey(req)!="198.51.100.11"{t.Fatal("mapped address mismatch")}
}
func TestRequestGuardHTTPRejections(t *testing.T){
 s,credentials:=testServer(t)
 cookie,csrf:=loginRequestWithCSRF(t,s,credentials)
 h:=s.routes()
 call:=func(path,body,site,origin string)*httptest.ResponseRecorder{
  r:=httptest.NewRequest("POST",path,strings.NewReader(body));r.AddCookie(cookie);r.Header.Set("X-CSRF-Token",csrf)
  if site!=""{r.Header.Set("Sec-Fetch-Site",site)};if origin!=""{r.Header.Set("Origin",origin)}
  w:=httptest.NewRecorder();h.ServeHTTP(w,r);return w
 }
 for _,site:=range []string{"cross-site","same-site"}{if w:=call("/api/logout","{}",site,"");w.Code!=403{t.Fatalf("cross origin %s: %d",site,w.Code)}}
 if w:=call("/api/logout","{}","","null");w.Code!=403{t.Fatal("opaque origin accepted")}
 if w:=call("/api/decoy/update",strings.Repeat("x",decoyRequestLimit+1),"","");w.Code!=413{t.Fatal("oversized Decoy",w.Code)}
 if w:=call("/api/users/create",strings.Repeat("x",64*1024+1),"","");w.Code!=413{t.Fatal("oversized API",w.Code)}
 if w:=call("/api/login",strings.Repeat("x",4097),"","");w.Code!=413{t.Fatal("oversized login",w.Code)}
 for _,body:=range []string{`{"username":"bad","password":"bad","extra":true}`,`{"username":"bad","password":"bad"} {}`}{if w:=call("/api/login",body,"","");w.Code!=400{t.Fatal("invalid JSON accepted",w.Code)}}
 if w:=call("/api/logout","{}","same-origin","");w.Code!=200{t.Fatal("valid same origin blocked",w.Code)}
}
func TestAllAdministrativeRoutesRequireAuthenticationAndCSRF(t *testing.T){
 s,credentials:=testServer(t)
 cookie,_:=loginRequestWithCSRF(t,s,credentials)
 reads:=[]string{"/api/status","/api/system/metrics","/api/manager/health","/api/users","/api/users/alice/clients","/api/users/alice/subscription","/api/routing/geo","/api/connections","/api/routing","/api/acl","/api/decoy","/api/operations/"+strings.Repeat("a",64),"/api/backups","/api/connection/diagnostics","/api/diagnostics/selfcheck","/api/account","/api/audit","/api/audit/policy","/api/audit/export","/api/notifications","/api/security","/api/updates"}
 writes:=[]string{"/api/routing/geo/refresh","/api/routing","/api/decoy/update","/api/connection/update","/api/users/create","/api/users/delete","/api/users/rename","/api/users/reset-traffic","/api/users/rotate","/api/users/update","/api/backups/create","/api/backups/restore","/api/backups/delete","/api/logout","/api/account/username","/api/account/password","/api/account","/api/audit/policy","/api/audit/clear","/api/notifications/read","/api/security/totp/setup","/api/security/totp/enable","/api/security/totp/disable","/api/security/sessions/revoke","/api/security/subscription/rotate","/api/updates/check"}
 h:=s.routes()
 for _,method:=range []string{"GET","POST"}{
  paths:=reads;if method=="POST"{paths=writes}
  for _,path:=range paths{
   req:=httptest.NewRequest(method,path,strings.NewReader("{}"));w:=httptest.NewRecorder();h.ServeHTTP(w,req)
   if w.Code!=http.StatusUnauthorized{t.Errorf("%s %s without session: %d",method,path,w.Code)}
   if method=="POST"{req=httptest.NewRequest(method,path,strings.NewReader("{}"));req.AddCookie(cookie);w=httptest.NewRecorder();h.ServeHTTP(w,req);if w.Code!=http.StatusForbidden{t.Errorf("%s without CSRF: %d",path,w.Code)}}
  }
 }
}
