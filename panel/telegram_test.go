package main

import (
 "context"
 "encoding/json"
 "net/http/httptest"
 "os"
 "path/filepath"
 "strings"
 "testing"
 "time"
)

func TestTelegramControlAuthorization(t *testing.T){
 c:=automationConfig{Hours:12,Keep:7,Telegram:true,Control:true,Chat:"-1234",Owner:"18",Token:"1234567:"+strings.Repeat("x",30)}
 if !c.valid(){t.Fatal("valid owner rejected")}
 var u botUpdate
 if json.Unmarshal([]byte(`{"update_id":4,"message":{"date":100,"text":"/help","chat":{"id":18,"type":"private"},"from":{"id":18}}}`),&u)!=nil||!u.Message.authorized(c,110){t.Fatal(u)}
 if u.Message.authorized(c,201){t.Fatal("old command")}
 for _,edit:=range []func(*botMessage){
  func(m *botMessage){m.Chat.Type="group"},func(m *botMessage){m.From.ID=15},func(m *botMessage){m.Chat.ID=17},
  func(m *botMessage){m.From.Bot=true},func(m *botMessage){m.Forward=json.RawMessage("{}")},
 }{m:=u.Message;edit(&m);if m.authorized(c,110){t.Fatal("invalid source")}}
 c.Owner="-123";if c.valid(){t.Fatal("negative owner id")}
 c.Control=false;c.Owner="18";if u.Message.authorized(c,110){t.Fatal("notification chat became privileged")}
 for _,bad:=range []string{"/restart ssh","/restart panel extra","/create alice 0 -1","/create a/b 30 100","/create alice 30 1 pass","/exec id","/create bob 3651 0"}{
  if _,ok:=parseBotAction(strings.Fields(bad));ok{t.Fatal(bad)}
 }
}

func TestBotClaimAndOneTimeConfirmation(t *testing.T){
 h,err:=openHistory(filepath.Join(t.TempDir(),"history.sqlite"));if err!=nil{t.Fatal(err)}
 defer h.db.Close()
 s:=&server{history:h,auth:&authManager{}}
 if !s.prepareAutomation(){t.Fatal("schema")}
 if !s.claimBot("token",42,100)||s.claimBot("token",42,101)||s.claimBot("token",41,101)||!s.claimBot("token",43,103){t.Fatal("replayed update")}
 b:=botSession{}
 c:=automationConfig{Revision:2}
 text:=s.botCommand(context.Background(),c,&b,"/create alice 30 5")
 nonce:=b.nonce
 if nonce==""||!strings.Contains(text,"/confirm "+nonce){t.Fatal("no confirmation")}
 a,ok:=b.consume(nonce,time.Now())
 if !ok||a.Target!="alice"||a.GiB!=5||a.Days!=30{t.Fatal("wrong request")}
 if _,ok:=b.consume(nonce,time.Now());ok{t.Fatal("replayed confirmation")}
 s.botCommand(context.Background(),c,&b,"/restart caddy")
 if _,ok:=b.consume(b.nonce,time.Now().Add(61*time.Second));ok{t.Fatal("late confirmation")}
}

func TestPanelInstallerRequiresFreshAuthenticatedSelection(t *testing.T){
 s,credentials:=testServer(t)
 handler:=s.routes()
 cookie,csrf:=loginRequestWithCSRF(t,s,credentials)
 for i,want:=range []int{401,403,409,400}{
  body:="{}";if i==3{body=`{"branch":"main"}`}
  r:=httptest.NewRequest("POST","/api/updates/install",strings.NewReader(body))
  if i>0{r.AddCookie(cookie)}
  if i>1{r.Header.Set("X-CSRF-Token",csrf)}
  w:=httptest.NewRecorder()
  handler.ServeHTTP(w,r)
  if w.Code!=want{t.Fatal(w.Code,w.Body.String())}
 }
}

func TestTrafficSeriesScope(t *testing.T){
 h,err:=openHistory(filepath.Join(t.TempDir(),"sample.sqlite"));if err!=nil{t.Fatal(err)}
 defer h.db.Close()
 s:=&server{history:h,auth:&authManager{}}
 if !s.prepareAutomation(){t.Fatal("schema")}
 s.saveSeries(3601,[]panelUser{{Username:"direct",UploadedBytes:45}},map[string]exitSample{"direct":{Sent:95}})
 for kind,want:=range map[string]string{"user":"[[3600,45,0]]","exit":"[[3600,95,0]]"}{
  w:=httptest.NewRecorder()
  s.seriesAPI(w,httptest.NewRequest("GET","/api/automation/series?kind="+kind+"&name=direct",nil))
  if strings.TrimSpace(w.Body.String())!=want{t.Fatal(w.Body.String())}
 }
}

func TestTelegramCreateViaManagerSocket(t *testing.T){
 h,err:=openHistory(filepath.Join(t.TempDir(),"history.sqlite"));if err!=nil{t.Fatal(err)}
 defer h.db.Close()
 s:=&server{history:h,auth:&authManager{}}
 if !s.prepareAutomation(){t.Fatal("schema")}
 cfg:=automationConfig{Telegram:true,Control:true,Revision:3,Hours:12,Keep:7,Chat:"123",Owner:"123",Token:"1234567:"+strings.Repeat("x",30)}
 data,_:=json.Marshal(cfg)
 if _,err=h.db.Exec("UPDATE automation SET data=?,rev=3 WHERE id=1",string(data));err!=nil{t.Fatal(err)}
 id:=strings.Repeat("a",64)
 passwords:=make(chan string,2)
 s.manager=newManagerClient(startManagerTestSocket(t,func(q managerRequest)managerResponse{
  switch q.Operation{
  case "users.create":
   var u struct{Username,Password string;Disabled bool;Bytes int64 `json:"traffic_limit_bytes"`;Expiry string `json:"expires_at"`}
   if json.Unmarshal(q.Payload,&u)!=nil||u.Username!="alice"||!panelPasswordPattern.MatchString(u.Password)||u.Disabled||u.Bytes!=10<<30||u.Expiry==""{t.Error("wrong account payload")}
   passwords<-u.Password
   return managerResponse{OK:true,Data:json.RawMessage(`{"operation_id":"`+id+`","username":"alice","status":"accepted"}`)}
  case "operation.status":
   return managerResponse{OK:true,Data:json.RawMessage(`{"operation_id":"`+id+`","status":"succeeded"}`)}
  }
  t.Error(q.Operation)
  return managerResponse{}
 }))
 b:=botSession{}
 prompt:=s.botCommand(t.Context(),cfg,&b,"/create alice 30 10")
 confirm:="/confirm "+b.nonce
 if b.nonce==""||len(passwords)>0||!strings.Contains(botKeyboard(prompt),confirm){t.Fatal("confirmation not enforced")}
 answer:=s.botCommand(t.Context(),cfg,&b,confirm)
 if len(passwords)!=1||!strings.Contains(answer,"Создан пользователь")||strings.Contains(answer,<-passwords){t.Fatal("wrong creation result")}
 s.botCommand(t.Context(),cfg,&b,confirm)
 if len(passwords)!=0{t.Fatal("replayed create")}
}

func TestOwnerUpdateThroughManager(t *testing.T){
 s,creds:=testServer(t)
 cookie,csrf:=loginRequestWithCSRF(t,s,creds)
 current,next:=strings.Repeat("a",40),strings.Repeat("b",40)
 s.statusFile=filepath.Join(t.TempDir(),"status.json")
 installed:=releaseInfo{Commit:current,Branch:"refs/heads/main"}
 data,_:=json.Marshal(installed)
 if err:=os.WriteFile(filepath.Join(filepath.Dir(s.statusFile),"release.json"),data,0600);err!=nil{t.Fatal(err)}
 s.updates.value=updateInfo{CheckedAt:time.Now(),TargetBranch:"main",Installed:installed,Available:true,Latest:next,Relation:"ahead"}
 s.manager=newManagerClient(startManagerTestSocket(t,func(q managerRequest)managerResponse{
  var v map[string]string
  if q.Operation!="maintenance.install"||json.Unmarshal(q.Payload,&v)!=nil||len(v)!=2||v["current"]!=current||v["commit"]!=next{t.Error("unexpected installer request")}
  return managerResponse{OK:true,Data:json.RawMessage("true")}
 }))
 handler:=s.routes()
 for _,want:=range []int{202,409}{
  body,_:=json.Marshal(map[string]string{"password":creds.Password,"commit":next})
  r:=httptest.NewRequest("POST","/api/updates/install",strings.NewReader(string(body)))
  r.AddCookie(cookie);r.Header.Set("X-CSRF-Token",csrf)
  w:=httptest.NewRecorder()
  handler.ServeHTTP(w,r)
  if w.Code!=want{t.Fatal(w.Code,w.Body.String())}
 }
}
