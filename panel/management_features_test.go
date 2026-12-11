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
