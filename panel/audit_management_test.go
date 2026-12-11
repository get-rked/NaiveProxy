package main

import (
 "context"
 "encoding/json"
 "net/http/httptest"
 "path/filepath"
 "strings"
 "testing"
 "time"
 "naiveproxy-panel/internal/auditpolicy"
)
func TestAuditPolicyRetentionAndPersistence(t *testing.T){
 path:=filepath.Join(t.TempDir(),"history.sqlite");h,err:=openHistory(path);if err!=nil{t.Fatal(err)}
 p,err:=h.auditPolicy(context.Background());if err!=nil||p!=auditpolicy.Default(){t.Fatal(p,err)}
 now:=time.Now().Unix()
 for _,age:=range []int64{1,15,40}{if _,err=h.db.Exec("INSERT INTO audit(at,source,action,target,status) VALUES(?,?,?,?,?)",now-age*86400,"panel","login","","ok");err!=nil{t.Fatal(err)}}
 h.notice("test","test","test","warning")
 p.RetentionDays=7
 if err=h.setAuditPolicy(context.Background(),p);err!=nil{t.Fatal(err)}
 if err=h.maintainEvents(context.Background(),now);err!=nil{t.Fatal(err)}
 var n int;if err=h.db.QueryRow("SELECT count(*) FROM audit").Scan(&n);err!=nil||n!=1{t.Fatal(n,err)}
 h.db.Close();h,err=openHistory(path);if err!=nil{t.Fatal(err)};defer h.db.Close()
 got,err:=h.auditPolicy(context.Background());if err!=nil||got!=p{t.Fatal(got,err)}
 if err=h.db.QueryRow("SELECT count(*) FROM notices").Scan(&n);err!=nil||n!=1{t.Fatal(n,err)}
}
func TestAuditManagementAuthAndClearPassword(t *testing.T){
 s,creds:=testServer(t);h,err:=openHistory(filepath.Join(t.TempDir(),"history.sqlite"));if err!=nil{t.Fatal(err)};defer h.db.Close();s.history=h
 called:=0
 s.manager=newManagerClient(startManagerTestSocket(t,func(req managerRequest)managerResponse{
  called++;if req.Operation!="audit.clear"{t.Errorf("unexpected operation: %s",req.Operation)}
  raw,_:=json.Marshal(rootAuditInfo{Policy:auditpolicy.Default()});return managerResponse{OK:true,Data:raw}
 }))
 cookie,csrf:=loginRequestWithCSRF(t,s,creds)
 for _,path:=range []string{"/api/audit/policy","/api/audit/export?format=json"}{w:=httptest.NewRecorder();s.routes().ServeHTTP(w,httptest.NewRequest("GET",path,nil));if w.Code!=401{t.Fatal(path,w.Code)}}
 call:=func(password string,token bool)int{raw,_:=json.Marshal(map[string]string{"password":password});r:=httptest.NewRequest("POST","/api/audit/clear",strings.NewReader(string(raw)));r.AddCookie(cookie);if token{r.Header.Set("X-CSRF-Token",csrf)};w:=httptest.NewRecorder();s.routes().ServeHTTP(w,r);return w.Code}
 if code:=call(creds.Password,false);code!=403{t.Fatal(code)}
 if code:=call("wrong",true);code!=400{t.Fatal(code)}
 if called!=0{t.Fatal("clear reached bridge without confirmation")}
 if code:=call(creds.Password,true);code!=200{t.Fatal(code)}
 if called!=1{t.Fatal(called)}
 var n int;if err=h.db.QueryRow("SELECT count(*) FROM audit WHERE action='/api/audit/clear' AND status='ok'").Scan(&n);err!=nil||n!=1{t.Fatal(n,err)}
}
func TestAuditCSVFormulaNeutralization(t *testing.T){
 for _,s:=range []string{"=1+1","+1","-1","@SUM(A1)","\tfoo","  =1"}{if !strings.HasPrefix(auditCSVCell(s),"'"){t.Fatal(s)}}
 if auditCSVCell("ordinary")!="ordinary"{t.Fatal("changed normal field")}
}
