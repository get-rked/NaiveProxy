package main
import (
 "testing"
 "net/http/httptest"
 "strings"
 "encoding/json"
 "time"
)
func TestDelegatedPermissions(t *testing.T){
 for _,role:=range []string{"viewer","operator","invalid"}{
  for _,path:=range []string{"/api/updates/install","/api/team","/api/security","/api/automation","/api/users/alice/edit","/api/users/create","/api/key/register/start","/api/fleet"}{
   if roleAllows(role,"GET",path)||roleAllows(role,"POST",path){t.Fatal(role,path)}
  }
 }
 if !roleAllows("operator","POST","/api/team/toggle")||roleAllows("viewer","POST","/api/team/toggle"){t.Fatal("role mismatch")}
}
func TestPushOrigins(t *testing.T){
 for _,raw:=range []string{"http://web.push.apple.com/hello","https://web.push.apple.com.evil.example/a","https://127.0.0.1/x","https://user@web.push.apple.com/x"}{
  if validPushURL(raw){t.Fatal(raw)}
 }
 if !validPushURL("https://web.push.apple.com/abc"){t.Fatal("Apple push")}
}
func TestStaffLifecycle(t *testing.T){
 s,creds:=testServer(t)
 cookie,csrf:=loginRequestWithCSRF(t,s,creds)
 handler:=s.routes()
 call:=func(action string)*httptest.ResponseRecorder{
  body,_:=json.Marshal(map[string]string{"Action":action,"Username":"operator-test","Role":"operator","Password":creds.Password})
  req:=httptest.NewRequest("POST","/api/team",strings.NewReader(string(body)))
  req.AddCookie(cookie);req.Header.Set("X-CSRF-Token",csrf)
  w:=httptest.NewRecorder();handler.ServeHTTP(w,req);return w
 }
 out:=call("add")
 var created struct{Password,Secret string}
 if out.Code!=200||json.Unmarshal(out.Body.Bytes(),&created)!=nil||created.Password==""||created.Secret==""{t.Fatal(out.Code)}
 body,_:=json.Marshal(map[string]string{"username":"operator-test","password":created.Password,"code":totpCode(created.Secret,time.Now().Unix()/30)})
 login:=httptest.NewRequest("POST","/api/login",strings.NewReader(string(body)))
 w:=httptest.NewRecorder();handler.ServeHTTP(w,login)
 if w.Code!=200{t.Fatal(w.Code)}
 staff:=w.Result().Cookies()[0]
 check:=func(want int){
  req:=httptest.NewRequest("GET","/api/security",nil)
  req.AddCookie(staff)
  rec:=httptest.NewRecorder();handler.ServeHTTP(rec,req)
  if rec.Code!=want{t.Fatal(want,rec.Code)}
 }
 check(403)
 if out:=call("remove");out.Code!=200{t.Fatal(out.Code)}
 check(401)
}
