package main

import (
 "context"
 "encoding/json"
 "net/http"
 "net/http/httptest"
 "path/filepath"
 "strings"
 "testing"
 "time"
)

func TestClearNotificationsRemovesRowsWithoutDeletingAudit(t *testing.T){
 path:=filepath.Join(t.TempDir(),"history.sqlite")
 h,err:=openHistory(path);if err!=nil{t.Fatal(err)}
 for _,key:=range []string{"quota:alice","expiry:alice","disk:high","login:127.0.0.1","operation:old"}{if err=h.recordNotice(key,"title","detail","warning");err!=nil{t.Fatal(err)}}
 h.resolve("disk:high")
 if _,err=h.db.Exec("INSERT INTO audit(at,source,action,target,status) VALUES(?,?,?,?,?)",time.Now().Unix(),"panel","login","alice","ok");err!=nil{t.Fatal(err)}
 if err=h.clearNotices(context.Background());err!=nil{t.Fatal(err)}
 check:=func(query string,want int){t.Helper();var n int;if err:=h.db.QueryRow(query).Scan(&n);err!=nil||n!=want{t.Fatalf("%s: %d want %d (%v)",query,n,want,err)}}
 check("SELECT count(*) FROM notices",0)
 check("SELECT count(*) FROM audit",1)
 check("SELECT count(*) FROM notice_dismissals",3)
 if err=h.db.Close();err!=nil{t.Fatal(err)}
 h,err=openHistory(path);if err!=nil{t.Fatal(err)};defer h.db.Close()
 for _,key:=range []string{"quota:alice","expiry:alice","operation:old"}{if err=h.recordNotice(key,"title","updated detail","warning");err!=nil{t.Fatal(err)}}
 check("SELECT count(*) FROM notices",0)
 h.resolve("quota:alice")
 for _,entry:=range []struct{key,level string}{{"quota:alice","warning"},{"expiry:alice","error"},{"login:127.0.0.1","warning"},{"operation:new","error"},{"disk:high","warning"}}{
  if err=h.recordNotice(entry.key,"new","detail",entry.level);err!=nil{t.Fatal(err)}
 }
 check("SELECT count(*) FROM notices WHERE seen=0 AND active=1",5)
 check("SELECT count(*) FROM audit",1)
}

func TestClearNotificationsRequiresAuthenticationAndCSRF(t *testing.T){
 s,credentials:=testServer(t)
 h,err:=openHistory(filepath.Join(t.TempDir(),"history.sqlite"));if err!=nil{t.Fatal(err)};defer h.db.Close();s.history=h
 if err=h.recordNotice("quota:alice","title","detail","warning");err!=nil{t.Fatal(err)}
 handler:=s.routes()
 send:=func(method,path,body string,cookie *http.Cookie,csrf string)*httptest.ResponseRecorder{
  req:=httptest.NewRequest(method,path,strings.NewReader(body));if cookie!=nil{req.AddCookie(cookie)};if csrf!=""{req.Header.Set("X-CSRF-Token",csrf)}
  w:=httptest.NewRecorder();handler.ServeHTTP(w,req);return w
 }
 if w:=send("POST","/api/notifications/clear","{}",nil,"");w.Code!=401{t.Fatal(w.Code)}
 cookie,csrf:=loginRequestWithCSRF(t,s,credentials)
 if w:=send("POST","/api/notifications/clear","{}",cookie,"");w.Code!=403{t.Fatal(w.Code)}
 for _,body:=range []string{`{"key":"all"}`,`null`,`{} {}`}{
  if w:=send("POST","/api/notifications/clear",body,cookie,csrf);w.Code!=400{t.Fatalf("%s: %d",body,w.Code)}
 }
 var n int
 if err=h.db.QueryRow("SELECT count(*) FROM notices").Scan(&n);err!=nil||n!=1{t.Fatalf("unexpected notice count: %d %v",n,err)}
 if w:=send("POST","/api/notifications/clear","{}",cookie,csrf);w.Code!=200{t.Fatalf("%d: %s",w.Code,w.Body.String())}
 w:=send("GET","/api/notifications","",cookie,"")
 var result struct{Items []json.RawMessage `json:"items"`}
 if w.Code!=200||json.Unmarshal(w.Body.Bytes(),&result)!=nil||result.Items==nil||len(result.Items)!=0{t.Fatalf("%d: %s",w.Code,w.Body.String())}
}

func TestActionsAfterClearAndRestart(t *testing.T){
 path:=filepath.Join(t.TempDir(),"history.sqlite")
 h,err:=openHistory(path);if err!=nil{t.Fatal(err)}
 now:=time.Now().Unix()
 events:=[]actionEvent{{auditEntry{now,"panel","users.update","alice","ok"},"one"}}
 poll:=func(want int){
  t.Helper()
  if err:=h.importActions(context.Background(),events,now);err!=nil{t.Fatal(err)}
  var n int
  if err:=h.db.QueryRow("SELECT count(*) FROM notices WHERE seen=0").Scan(&n);err!=nil||n!=want{t.Fatalf("unread %d, want %d: %v",n,want,err)}
 }
 poll(1)
 if _,err=h.db.Exec("UPDATE notices SET seen=1");err!=nil{t.Fatal(err)}
 poll(0)
 if err=h.clearNotices(context.Background());err!=nil{t.Fatal(err)}
 if err=h.db.Close();err!=nil{t.Fatal(err)}
 h,err=openHistory(path);if err!=nil{t.Fatal(err)};defer h.db.Close()
 poll(0)
 events=append(events,actionEvent{events[0].auditEntry,"two"})
 poll(1);poll(1)
 events=append(events,actionEvent{auditEntry{now,"cli","users.rename","alice / job","accepted"},"three"},actionEvent{auditEntry{now,"bridge","operation.finish","job","failed"},"four"})
 poll(2)
 if err=h.clearNotices(context.Background());err!=nil{t.Fatal(err)}
 poll(0)
 events=append(events,actionEvent{auditEntry{now,"bridge","operation.finish","another","failed"},"five"})
 poll(1)
 events=append(events,actionEvent{auditEntry{now,"cli","cli.change_panel_basepath_flow","","started"},"six"})
 poll(1)
 events=append(events,actionEvent{auditEntry{now,"cli","cli.change_panel_basepath_flow","","completed"},"seven"})
 poll(2)
 if err=h.clearNotices(context.Background());err!=nil{t.Fatal(err)}
 poll(0)
 events=append(events,actionEvent{auditEntry{now,"cli","cli.change_panel_basepath_flow","","completed"},"eight"})
 poll(1)
}
