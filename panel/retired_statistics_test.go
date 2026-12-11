package main

import (
 "context"
 "database/sql"
 "net/http"
 "net/http/httptest"
 "os"
 "path/filepath"
 "strings"
 "testing"
 "time"
)

func TestFreshEventStoreDoesNotCreateStatistics(t *testing.T){
 h,err:=openHistory(filepath.Join(t.TempDir(),"history.sqlite"));if err!=nil{t.Fatal(err)};defer h.db.Close()
 if err=h.maintainEvents(context.Background(),time.Now().Unix());err!=nil{t.Fatal(err)}
 var n int
 if err=h.db.QueryRow("SELECT count(*) FROM sqlite_master WHERE name IN ('metrics','traffic','baseline','statistics_settings')").Scan(&n);err!=nil||n!=0{t.Fatalf("obsolete tables: %d %v",n,err)}
 h.notice("quota:alice","Limit","80%","warning")
 if err=h.db.QueryRow("SELECT count(*) FROM notices").Scan(&n);err!=nil||n!=1{t.Fatal("notifications unavailable")}
}

func TestLegacyStatisticsRetirementPreservesEventsAndRetention(t *testing.T){
 ctx:=context.Background();now:=time.Now().Unix()
 path:=filepath.Join(t.TempDir(),"history.sqlite")
 f,err:=os.OpenFile(path,os.O_CREATE|os.O_RDWR,0600);if err!=nil{t.Fatal(err)};f.Close()
 db,err:=sql.Open("sqlite",path);if err!=nil{t.Fatal(err)}
 for _,q:=range []string{
  "CREATE TABLE statistics_settings(id INTEGER PRIMARY KEY,enabled INTEGER,retention_days INTEGER)",
  "INSERT INTO statistics_settings VALUES(1,1,14)",
  "CREATE TABLE metrics(bucket INTEGER PRIMARY KEY,n INTEGER)",
  "CREATE TABLE traffic(bucket INTEGER,username TEXT,up INTEGER,down INTEGER,peak INTEGER)",
  "CREATE TABLE baseline(username TEXT PRIMARY KEY,up INTEGER,down INTEGER)",
  "INSERT INTO baseline VALUES('alice',100,200)",
  "CREATE TABLE audit(id INTEGER PRIMARY KEY,at INTEGER NOT NULL,source TEXT NOT NULL,action TEXT NOT NULL,target TEXT NOT NULL,status TEXT NOT NULL)",
  "CREATE TABLE notices(key TEXT PRIMARY KEY,title TEXT NOT NULL,detail TEXT NOT NULL,level TEXT NOT NULL,at INTEGER NOT NULL,seen INTEGER NOT NULL DEFAULT 0,active INTEGER NOT NULL DEFAULT 1)",
 }{if _,err=db.Exec(q);err!=nil{t.Fatal(err)}}
 for _,age:=range []int64{10,15}{
  at:=now-age*86400
  if _,err=db.Exec("INSERT INTO metrics VALUES(?,1)",at);err!=nil{t.Fatal(err)}
  if _,err=db.Exec("INSERT INTO traffic VALUES(?,'alice',12,34,1)",at);err!=nil{t.Fatal(err)}
 }
 if _,err=db.Exec("INSERT INTO audit(at,source,action,target,status) VALUES(?,?,?,?,?)",now-20*86400,"panel","login","alice","ok");err!=nil{t.Fatal(err)}
 if _,err=db.Exec("INSERT INTO notices VALUES('quota:alice','Limit','80%','warning',?,1,1)",now-20*86400);err!=nil{t.Fatal(err)}
 if err=db.Close();err!=nil{t.Fatal(err)}
 h,err:=openHistory(path);if err!=nil{t.Fatal(err)};defer h.db.Close()
 check:=func(query string,want int){t.Helper();var n int;if err:=h.db.QueryRow(query).Scan(&n);err!=nil||n!=want{t.Fatalf("%s: %d, want %d (%v)",query,n,want,err)}}
 check("SELECT enabled FROM statistics_settings",0)
 check("SELECT retention_days FROM statistics_settings",14)
 check("SELECT count(*) FROM baseline",0)
 check("SELECT count(*) FROM metrics",1)
 check("SELECT count(*) FROM traffic",1)
 check("SELECT count(*) FROM audit",1)
 check("SELECT seen FROM notices",1)
 if err=h.maintainEvents(ctx,now+5*86400);err!=nil{t.Fatal(err)}
 check("SELECT count(*) FROM metrics",0)
 check("SELECT count(*) FROM traffic",0)
 check("SELECT count(*) FROM audit",1)
 check("SELECT count(*) FROM notices",1)
 if err=h.compactEvents(ctx);err!=nil{t.Fatal(err)}
 check("PRAGMA freelist_count",0)
 check("SELECT count(*) FROM audit",1)
 check("SELECT seen FROM notices",1)
}

func TestRetiredStatisticsEndpointsUnavailable(t *testing.T){
 s,credentials:=testServer(t)
 h,err:=openHistory(filepath.Join(t.TempDir(),"history.sqlite"));if err!=nil{t.Fatal(err)};defer h.db.Close();s.history=h
 cookie,csrf:=loginRequestWithCSRF(t,s,credentials)
 for _,x:=range []struct{method,path string}{
  {"GET","/api/history"},{"GET","/api/history/settings"},{"POST","/api/history/settings"},{"POST","/api/history/clear"},
 }{
  r:=httptest.NewRequest(x.method,x.path,strings.NewReader("{}"));r.AddCookie(cookie);r.Header.Set("X-CSRF-Token",csrf)
  w:=httptest.NewRecorder();s.routes().ServeHTTP(w,r)
  if w.Code!=http.StatusNotFound{t.Fatalf("%s %s: %d",x.method,x.path,w.Code)}
 }
 r:=httptest.NewRequest("GET","/api/notifications",nil);r.AddCookie(cookie)
 w:=httptest.NewRecorder();s.routes().ServeHTTP(w,r);if w.Code!=200{t.Fatalf("notifications: %d",w.Code)}
}
