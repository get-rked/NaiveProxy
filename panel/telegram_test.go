package main

import (
 "context"
 "encoding/json"
 "net/http/httptest"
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
