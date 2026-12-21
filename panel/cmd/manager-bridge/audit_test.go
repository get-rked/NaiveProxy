package main

import (
 "encoding/json"
 "os"
 "strings"
 "testing"
 "time"
 "naiveproxy-panel/internal/auditpolicy"
)
func TestRootAuditPolicyRotationRetentionAndClear(t *testing.T){
 b:=bridge{auditDir:t.TempDir()}
 p:=auditpolicy.Policy{RetentionDays:7,MaxMiB:4,RotationMiB:1};raw,_:=json.Marshal(p)
 if got:=b.auditManage(request{Operation:"audit.policy.set",Payload:raw});!got.OK{t.Fatal(got)}
 lock,err:=b.auditLock();if err!=nil{t.Fatal(err)}
 if err=b.appendAuditLocked(p,auditEvent{time.Now().Add(-8*24*time.Hour).Unix(),"cli","expired","","ok",""});err!=nil{t.Fatal(err)}
 for i:=0;i<800;i++{if err=b.appendAuditLocked(p,auditEvent{time.Now().Unix(),"cli","test",strings.Repeat("x",2800),"ok",""});err!=nil{t.Fatal(err)}}
 lock.Close()
 if err=b.maintainAudit();err!=nil{t.Fatal(err)}
 got:=b.auditManage(request{Operation:"audit.policy.get"});if !got.OK{t.Fatal(got)}
 info:=got.Data.(rootAuditInfo);if info.Policy!=p||info.Bytes>p.RootBudget()||info.Count==0{t.Fatal(info)}
 if _,err=os.Stat(b.auditPath(1));err!=nil{t.Fatal("rotation missing",err)}
 exported:=b.auditList(request{Operation:"audit.export"});if !exported.OK{t.Fatal(exported)}
 events:=exported.Data.(map[string]any)["events"].([]auditEvent);if len(events)!=info.Count{t.Fatal(len(events),info.Count)}
 ids:=map[string]bool{}
 for _,e:=range events{
  if len(e.ID)!=32||ids[e.ID]{t.Fatal("missing or reused event ID")}
  ids[e.ID]=true
  if e.Action=="expired"{t.Fatal("old event retained")}}
 if got=b.auditManage(request{Operation:"audit.clear"});!got.OK{t.Fatal(got)}
 if info=got.Data.(rootAuditInfo);info.Count!=1{t.Fatal(info)}
}
func TestRootAuditRejectsSymlink(t *testing.T){
 b:=bridge{auditDir:t.TempDir()};target:=b.auditPath(2)
 if err:=os.WriteFile(target,[]byte("secret"),0600);err!=nil{t.Fatal(err)}
 if err:=os.Symlink(target,b.auditPath(0));err!=nil{t.Fatal(err)}
 if b.auditManage(request{Operation:"audit.clear"}).OK{t.Fatal("unsafe clear")}
 data,err:=os.ReadFile(target);if err!=nil||string(data)!="secret"{t.Fatal(err)}
}

func TestRootAuditLegacyMigration(t *testing.T){
 legacy:=bridge{auditDir:t.TempDir()};b:=bridge{auditDir:t.TempDir()}
 if err:=legacy.writeAudit("cli","legacy","","ok");err!=nil{t.Fatal(err)}
 if err:=b.initializeAudit(legacy.auditDir);err!=nil{t.Fatal(err)}
 if _,err:=os.Stat(legacy.auditPath(0));!os.IsNotExist(err){t.Fatal("old audit not moved",err)}
 if err:=b.initializeAudit(legacy.auditDir);err!=nil{t.Fatal(err)}
 got:=b.auditList(request{Operation:"audit.list"});if !got.OK{t.Fatal(got)}
 events:=got.Data.(map[string]any)["events"].([]auditEvent);if len(events)!=1||events[0].Action!="legacy"{t.Fatal(events)}
}

func TestRootAuditRecentAcrossSegments(t *testing.T) {
 b:=bridge{auditDir:t.TempDir()}
 for i:=0;i<2;i++{
  f,err:=os.OpenFile(b.auditPath(i),os.O_CREATE|os.O_WRONLY,0600)
  if err!=nil{t.Fatal(err)}
  for n:=1;n<=211;n++{
   if err:=json.NewEncoder(f).Encode(auditEvent{At:int64((1-i)*211+n),Action:"users.update",Target:strings.Repeat("x",597+n%73)});err!=nil{t.Fatal(err)}
  }
  if _,err:=f.WriteString("{broken record}\n");err!=nil{t.Fatal(err)}
  if err:=f.Close();err!=nil{t.Fatal(err)}
 }
 for op,count:=range map[string]int{"audit.list":300,"audit.export":422}{
  result:=b.auditList(request{Operation:op})
  if !result.OK{t.Fatal(result.Error)}
  events:=result.Data.(map[string]any)["events"].([]auditEvent)
  if len(events)!=count{t.Fatal(op,len(events))}
  for i,e:=range events{
   if e.At!=int64(423-count+i){t.Fatal(op,i,e.At)}
  }
 }
}
