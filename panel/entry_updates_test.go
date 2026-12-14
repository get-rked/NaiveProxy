package main

import (
 "context"
 "encoding/json"
 "net/http"
 "net/http/httptest"
 "os"
 "path/filepath"
 "strings"
 "sync/atomic"
 "testing"
 "time"
)

func TestEntryUpdateChecksRequireAuthenticationAndCoalesce(t *testing.T){
 s,credentials:=testServer(t)
 installed:=strings.Repeat("a",40)
 latest:=strings.Repeat("b",40)
 record,_:=json.Marshal(releaseInfo{Commit:installed,Branch:"refs/heads/main"})
 if err:=os.WriteFile(filepath.Join(filepath.Dir(s.statusFile),"release.json"),record,0600);err!=nil{t.Fatal(err)}
 var calls atomic.Int32
 started:=make(chan struct{},1)
 release:=make(chan struct{})
 defer func(){select{case <-release:default:close(release)}}()
 s.updates.fetch=func(ctx context.Context,path string,out any)error{
  calls.Add(1)
  if path=="commits/main"{
   started<-struct{}{}
   select{case <-ctx.Done():return ctx.Err();case <-release:}
   return json.Unmarshal([]byte(`{"sha":"`+latest+`"}`),out)
  }
  if path=="compare/"+installed+"..."+latest{return json.Unmarshal([]byte(`{"status":"ahead"}`),out)}
  t.Errorf("unexpected GitHub request %s",path)
  return context.Canceled
 }
 s.auth.onLogin=s.requestEntryUpdateCheck
 for _,path:=range []string{"/","/login","/api/updates"}{
  w:=httptest.NewRecorder();s.routes().ServeHTTP(w,httptest.NewRequest("GET",path,nil))
 }
 bad:=httptest.NewRecorder()
 s.routes().ServeHTTP(bad,httptest.NewRequest("POST","/api/login",strings.NewReader(`{"username":"bad","password":"bad"}`)))
 if bad.Code!=401||calls.Load()!=0{t.Fatal("unauthenticated update check")}
 cookie,csrf:=loginRequestWithCSRF(t,s,credentials)
 select{case <-started:case <-time.After(5*time.Second):t.Fatal("successful login did not start check")}
 for i:=0;i<3;i++{
  req:=httptest.NewRequest("GET","/",nil);req.AddCookie(cookie)
  w:=httptest.NewRecorder();s.routes().ServeHTTP(w,req);if w.Code!=200{t.Fatal(w.Code)}
 }
 req:=httptest.NewRequest(http.MethodPost,"/api/updates/check",strings.NewReader("{}"));req.AddCookie(cookie);req.Header.Set("X-CSRF-Token",csrf)
 w:=httptest.NewRecorder();s.routes().ServeHTTP(w,req)
 if w.Code!=200||calls.Load()!=1{t.Fatal("concurrent checks were not coalesced")}
 close(release)
 deadline:=time.Now().Add(5*time.Second)
 for {
  s.updates.mu.Lock();checking,v:=s.updates.checking,s.updates.value;s.updates.mu.Unlock()
  if !checking{if !v.Available||v.Latest!=latest||v.CheckedAt.IsZero(){t.Fatalf("invalid result %+v",v)};break}
  if time.Now().After(deadline){t.Fatal("check did not finish")}
  time.Sleep(10*time.Millisecond)
 }
 s.requestEntryUpdateCheck()
 if calls.Load()!=2{t.Fatal("cooldown did not prevent duplicate check")}
}

func TestUpdateCheckCooldownAllowsLaterEntry(t *testing.T){
 s:=&server{}
 now:=time.Now()
 if _,ok:=s.beginUpdateCheck(now);!ok{t.Fatal("initial check blocked")}
 if _,ok:=s.beginUpdateCheck(now.Add(2*time.Minute));ok{t.Fatal("parallel check admitted")}
 s.updates.mu.Lock();s.updates.checking=false;s.updates.mu.Unlock()
 if _,ok:=s.beginUpdateCheck(now.Add(59*time.Second));ok{t.Fatal("cooldown ignored")}
 if _,ok:=s.beginUpdateCheck(now.Add(61*time.Second));!ok{t.Fatal("later entry blocked")}
}

func TestUpdateSourceSelectionSeparateFromInstalledRelease(t *testing.T){
 s, _:=testServer(t)
 installed:=releaseInfo{Commit:strings.Repeat("a",40),Branch:"refs/heads/main"}
 path:=filepath.Join(filepath.Dir(s.statusFile),"update-source")
 if branch,err:=s.targetUpdateBranch(installed);err!=nil||branch!="main"{t.Fatalf("default source: %q %v",branch,err)}
 if err:=os.WriteFile(path,[]byte("refs/heads/feature/test\n"),0644);err!=nil{t.Fatal(err)}
 // The installer uses umask 077; mirror its explicit atomic install mode.
 if err:=os.Chmod(path,0644);err!=nil{t.Fatal(err)}
 if branch,err:=s.targetUpdateBranch(installed);err!=nil||branch!="feature/test"{t.Fatalf("selected source: %q %v",branch,err)}
 if installed.Branch!="refs/heads/main"{t.Fatal("installed branch changed")}
 if err:=os.Chmod(path,0600);err!=nil{t.Fatal(err)}
 if _,err:=s.targetUpdateBranch(installed);err==nil{t.Fatal("incorrect source permissions accepted")}
 if err:=os.Chmod(path,0644);err!=nil{t.Fatal(err)}
 for _,bad:=range []string{"refs/tags/main","refs/heads/../main","refs/heads/a//b","https://example.com"}{
  if err:=os.WriteFile(path,[]byte(bad),0644);err!=nil{t.Fatal(err)}
  if _,err:=s.targetUpdateBranch(installed);err==nil{t.Fatalf("invalid source accepted: %s",bad)}
 }
}
