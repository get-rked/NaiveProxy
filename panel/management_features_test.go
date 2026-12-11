package main

import (
 "bytes"
 "context"
 "encoding/json"
 "net/http"
 "net/http/httptest"
 "path/filepath"
 "strings"
 "testing"
 "time"
)

func TestHistoryPersistsDeltasAndDoesNotDoubleCount(t *testing.T){
 path:=filepath.Join(t.TempDir(),"history.sqlite")
 h,err:=openHistory(path);if err!=nil{t.Fatal(err)}
 sample:=systemMetrics{SampledAt:time.Now(),CPUPercent:30,MemoryUsed:10,MemoryTotal:20,TCPConnections:4}
 ctx:=context.Background()
 if err=h.configureStatistics(ctx,statisticsSettings{Enabled:true,RetentionDays:7});err!=nil{t.Fatal(err)}
 for _,u:=range []panelUser{{Username:"alice",UploadedBytes:100,DownloadedBytes:200,ActiveSessions:2},{Username:"alice",UploadedBytes:150,DownloadedBytes:230,ActiveSessions:3}}{
  if err=h.sample(ctx,sample,[]panelUser{u},true);err!=nil{t.Fatal(err)}
 }
 if err=h.db.Close();err!=nil{t.Fatal(err)}
 h,err=openHistory(path);if err!=nil{t.Fatal(err)};defer h.db.Close()
 // A temporarily unavailable bridge must not reset the stored baseline.
 if err=h.sample(ctx,sample,nil,false);err!=nil{t.Fatal(err)}
 if err=h.sample(ctx,sample,[]panelUser{{Username:"alice",UploadedBytes:160,DownloadedBytes:240}},true);err!=nil{t.Fatal(err)}
 // Counter reset: count only traffic observed in the new counter.
 if err=h.sample(ctx,sample,[]panelUser{{Username:"alice",UploadedBytes:5,DownloadedBytes:7}},true);err!=nil{t.Fatal(err)}
 var up,down,peak int64
 if err=h.db.QueryRow("SELECT sum(up),sum(down),max(peak) FROM traffic WHERE username='alice'").Scan(&up,&down,&peak);err!=nil||up!=65||down!=47||peak!=3{t.Fatalf("history: %d %d %d %v",up,down,peak,err)}
 s:=&server{history:h}
 w:=httptest.NewRecorder();s.historyAPI(w,httptest.NewRequest("GET","/api/history?days=1&user=alice",nil))
 if w.Code!=200||!strings.Contains(w.Body.String(),`"username":"alice"`){t.Fatalf("history API: %d %s",w.Code,w.Body.String())}
 w=httptest.NewRecorder();s.historyAPI(w,httptest.NewRequest("GET","/api/history?days=1&format=csv",nil))
 if w.Code!=200||!strings.Contains(w.Body.String(),"uploaded_bytes"){t.Fatal("CSV export failed")}
}

func TestTOTPVectorReplayAndSecurityEndpoints(t *testing.T){
 // RFC 6238 SHA1 secret with the standard six-digit truncation.
 secret:="GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"
 if got:=totpCode(secret,1);got!="287082"{t.Fatalf("wrong TOTP vector: %q",got)}
 if _,ok:=verifyTOTP(secret,"287082",time.Unix(59,0),1);ok{t.Fatal("replayed code accepted")}
 s,credentials:=testServer(t)
 cookie,csrf:=loginRequestWithCSRF(t,s,credentials)
 call:=func(method,path,body string,authenticated bool)*httptest.ResponseRecorder{
  req:=httptest.NewRequest(method,path,strings.NewReader(body));if authenticated{req.AddCookie(cookie);req.Header.Set("X-CSRF-Token",csrf)}
  w:=httptest.NewRecorder();s.routes().ServeHTTP(w,req);return w
 }
 w:=call("GET","/api/security","",true)
 if w.Code!=200||!strings.Contains(w.Body.String(),`"totp_enabled":false`)||strings.Contains(w.Body.String(),cookie.Value){t.Fatal("security defaults or session exposure")}
 body,_:=json.Marshal(map[string]string{"password":credentials.Password})
 w=call("POST","/api/security/totp/setup",string(body),false);if w.Code!=401{t.Fatal("unauthenticated setup accepted")}
 w=call("POST","/api/security/totp/setup",string(body),true);if w.Code!=200{t.Fatalf("setup: %d",w.Code)}
 var setup struct{Secret string `json:"secret"`};if json.Unmarshal(w.Body.Bytes(),&setup)!=nil||len(setup.Secret)!=32{t.Fatal("bad setup")}
 w=call("GET","/api/security","",true);if strings.Contains(w.Body.String(),setup.Secret){t.Fatal("secret leaked")}
 step:=time.Now().Unix()/30
 code:=totpCode(setup.Secret,step)
 raw,_:=json.Marshal(map[string]string{"code":code})
 if w=call("POST","/api/security/totp/enable",string(raw),true);w.Code!=200{t.Fatalf("enable: %d %s",w.Code,w.Body.String())}
 payload,_:=json.Marshal(map[string]string{"username":credentials.Username,"password":credentials.Password})
 if w=call("POST","/api/login",string(payload),false);w.Code!=401{t.Fatal("password-only login accepted")}
 payload,_=json.Marshal(map[string]string{"username":credentials.Username,"password":credentials.Password,"code":code})
 if w=call("POST","/api/login",string(payload),false);w.Code!=401{t.Fatal("replayed login code accepted")}
 // The next step is inside the allowed one-step clock skew.
 payload,_=json.Marshal(map[string]string{"username":credentials.Username,"password":credentials.Password,"code":totpCode(setup.Secret,step+1)})
 if w=call("POST","/api/login",string(payload),false);w.Code!=200{t.Fatalf("TOTP login: %d",w.Code)}
}

func TestRenameAndResetRoutesReachBridge(t *testing.T){
 s,credentials:=testServer(t);cookie,csrf:=loginRequestWithCSRF(t,s,credentials)
 called:=make(chan string,2)
 path:=startManagerTestSocket(t,func(req managerRequest)managerResponse{
  called<-req.Operation
  return managerResponse{OK:true,Data:json.RawMessage(`{"operation_id":"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef","status":"accepted","username":"alice"}`)}
 })
 s.manager=newManagerClient(path)
 for _,x:=range []struct{path,body string}{{"rename",`{"username":"alice","new_username":"bob"}`},{"reset-traffic",`{"username":"alice"}`}}{
  req:=httptest.NewRequest(http.MethodPost,"/api/users/"+x.path,bytes.NewBufferString(x.body));req.AddCookie(cookie);req.Header.Set("X-CSRF-Token",csrf)
  w:=httptest.NewRecorder();s.routes().ServeHTTP(w,req);if w.Code!=202{t.Fatalf("%s: %d %s",x.path,w.Code,w.Body.String())}
 }
 if first,second:=<-called,<-called;first!="users.rename"||second!="users.reset-traffic"{t.Fatal(first,second)}
}

func TestNotificationReadAndResolve(t *testing.T){
 h,err:=openHistory(filepath.Join(t.TempDir(),"history.sqlite"));if err!=nil{t.Fatal(err)};defer h.db.Close()
 h.notice("quota:alice","Limit","80%","warning")
 s:=&server{history:h}
 w:=httptest.NewRecorder();s.readNotification(w,httptest.NewRequest("POST","/api/notifications/read",strings.NewReader(`{"key":"quota:alice"}`)));if w.Code!=200{t.Fatal(w.Code)}
 h.notice("quota:alice","Limit","90%","warning")
 var seen int;if err=h.db.QueryRow("SELECT seen FROM notices WHERE key='quota:alice'").Scan(&seen);err!=nil||seen!=1{t.Fatal("duplicate notification unread")}
 h.resolve("quota:alice");h.notice("quota:alice","Limit","80%","warning")
 if err=h.db.QueryRow("SELECT seen FROM notices WHERE key='quota:alice'").Scan(&seen);err!=nil||seen!=0{t.Fatal("reactivated notification not unread")}
}

func TestUpdateInstallationUnavailableViaPanel(t *testing.T){
 s,credentials:=testServer(t)
 cookie,csrf:=loginRequestWithCSRF(t,s,credentials)
 req:=httptest.NewRequest(http.MethodPost,"/api/updates/apply",strings.NewReader(`{"commit":"0123456789abcdef0123456789abcdef01234567"}`))
 req.AddCookie(cookie);req.Header.Set("X-CSRF-Token",csrf)
 w:=httptest.NewRecorder();s.routes().ServeHTTP(w,req)
 if w.Code!=http.StatusNotFound{t.Fatalf("removed update endpoint returned %d",w.Code)}
 if allowedManagerOperations["updates.apply"]{t.Fatal("panel RPC still permits update installation")}
}

func TestIndependentAdministratorCredentialChanges(t *testing.T){
 for _,kind:=range []string{"username","password"}{t.Run(kind,func(t *testing.T){
  s,credentials:=testServer(t)
  cookie,csrf:=loginRequestWithCSRF(t,s,credentials)
  other:=loginRequest(t,s,credentials)
  // Simulate an existing TOTP-enabled account and encrypted recovery
  // record after login, to verify these fields are not reset by either form.
  s.auth.mu.Lock()
  s.auth.file.TOTPSecret="GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"
  s.auth.file.TOTPLastStep=12345
  s.auth.file.RecoveryCiphertext="existing-encrypted-password"
  before:=s.auth.file
  err:=writeAuthFile(s.auth.path,before)
  s.auth.mu.Unlock()
  if err!=nil{t.Fatal(err)}
  call:=func(method,path string,body map[string]string,authenticated,withCSRF bool)*httptest.ResponseRecorder{
   raw,_:=json.Marshal(body);req:=httptest.NewRequest(method,path,bytes.NewReader(raw));req.RemoteAddr="127.0.0.1:12345"
   if authenticated{req.AddCookie(cookie)}
   if withCSRF{req.Header.Set("X-CSRF-Token",csrf)}
   w:=httptest.NewRecorder();s.routes().ServeHTTP(w,req);return w
  }
  w:=call("GET","/api/account",nil,true,false)
  var info map[string]string
  if w.Code!=200||json.Unmarshal(w.Body.Bytes(),&info)!=nil||len(info)!=1||info["username"]!=credentials.Username{t.Fatalf("account info leaked or incorrect: %d",w.Code)}
  if w=call("GET","/api/account",nil,false,false);w.Code!=401{t.Fatal("account info is public")}
  payload:=map[string]string{"current_password":credentials.Password}
  if kind=="username"{payload["username"]="renamed-admin"}else{payload["new_password"]="a-new-strong-password-123"}
  path:="/api/account/"+kind
  if w=call("POST",path,payload,false,true);w.Code!=401{t.Fatal("unauthenticated mutation accepted")}
  if w=call("POST",path,payload,true,false);w.Code!=403{t.Fatal("mutation accepted without CSRF")}
  // Strict per-action fields: no accidental combined mutation.
  both:=map[string]string{"current_password":credentials.Password,"username":"other-admin","new_password":"other-long-password"}
  if w=call("POST",path,both,true,true);w.Code!=400{t.Fatal("other credential field accepted")}
  wrong:=map[string]string{"current_password":"wrong-password"}
  for k,v:=range payload{if k!="current_password"{wrong[k]=v}}
  if w=call("POST",path,wrong,true,true);w.Code!=400{t.Fatalf("wrong password status %d",w.Code)}
  if s.auth.file!=before{t.Fatal("rejected changes modified auth record")}
  req:=httptest.NewRequest("GET","/api/account",nil);req.AddCookie(cookie)
  if _,_,ok:=s.auth.session(req);!ok{t.Fatal("incorrect confirmation invalidated session")}
  w=call("POST",path,payload,true,true)
  if w.Code!=200{t.Fatalf("change failed: %d %s",w.Code,w.Body.String())}
  after:=s.auth.file
  if after.BasePath!=before.BasePath||after.TOTPSecret!=before.TOTPSecret||after.TOTPLastStep!=before.TOTPLastStep{t.Fatal("unrelated security settings changed")}
  if kind=="username"{
   if after.Username!=payload["username"]||after.Salt!=before.Salt||after.Hash!=before.Hash||after.RecoveryCiphertext!=before.RecoveryCiphertext||!passwordMatchesRecord(after,credentials.Password){t.Fatal("login change modified password")}
  }else{
   if after.Username!=before.Username||after.Salt==before.Salt||after.Hash==before.Hash||!passwordMatchesRecord(after,payload["new_password"])||passwordMatchesRecord(after,credentials.Password){t.Fatal("password change modified login or kept old password")}
  }
  reloaded,err:=newAuthManager(s.auth.path);if err!=nil||reloaded.file!=after{t.Fatalf("credential change not persisted: %v",err)}
  for _,c:=range []*http.Cookie{cookie,other}{req:=httptest.NewRequest("GET","/api/account",nil);req.AddCookie(c);if _,_,ok:=s.auth.session(req);ok{t.Fatal("old session survived")}}
  expired:=w.Result().Cookies();if len(expired)!=1||expired[0].Path!="/"+before.BasePath+"/"||expired[0].MaxAge>=0{t.Fatal("session cookie not cleared on its original path")}
 })}
}
