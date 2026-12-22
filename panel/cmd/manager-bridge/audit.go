package main

import (
 "bufio"
 "crypto/rand"
 "encoding/hex"
 "bytes"
 "encoding/json"
 "errors"
 "fmt"
 "io"
 "log"
 "net"
 "os"
 "path/filepath"
 "strings"
 "syscall"
 "time"

 "naiveproxy-panel/internal/auditpolicy"
)

type auditEvent struct {At int64 `json:"at"`;Source string `json:"source"`;Action string `json:"action"`;Target string `json:"target"`;Status string `json:"status"`;ID string `json:"event_id,omitempty"`}
type rootAuditInfo struct {
 Policy auditpolicy.Policy `json:"policy"`
 Bytes int64 `json:"bytes"`
 Count int `json:"count"`
}
func(b bridge) auditDirectory() string {
 if b.auditDir!="" {return b.auditDir}
 if b.installRoot=="" {return ""}
 return filepath.Join(b.installRoot,"audit")
}
func auditSecure(st os.FileInfo)bool {
 if st==nil||!st.Mode().IsRegular()||st.Mode().Perm()!=0600{return false}
 u,ok:=st.Sys().(*syscall.Stat_t)
 return ok&&u.Uid==uint32(os.Geteuid())
}
func(b bridge) auditLock()(*os.File,error){
 dir:=b.auditDirectory();if dir==""{return nil,os.ErrNotExist}
 st,err:=os.Lstat(dir);if err!=nil{return nil,err}
 owner,ok:=st.Sys().(*syscall.Stat_t);if !st.IsDir()||st.Mode().Perm()&0022!=0||!ok||owner.Uid!=uint32(os.Geteuid()){return nil,os.ErrPermission}
 path:=filepath.Join(dir,"audit.lock")
 fd,err:=syscall.Open(path,syscall.O_CREAT|syscall.O_RDWR|syscall.O_NOFOLLOW|syscall.O_CLOEXEC,0600);if err!=nil{return nil,err}
 f:=os.NewFile(uintptr(fd),path);st,err=f.Stat();if err!=nil||!auditSecure(st){f.Close();return nil,os.ErrPermission}
 if err=syscall.Flock(fd,syscall.LOCK_EX);err!=nil{f.Close();return nil,err};return f,nil
}
// The root audit directory is outside all configuration/rollback targets.
func(b bridge) initializeAudit(legacyDir string)error{
 dir:=b.auditDirectory();if dir==""{return os.ErrNotExist}
 if err:=os.Mkdir(dir,0700);err!=nil&&!os.IsExist(err){return err}
 lock,err:=b.auditLock();if err!=nil{return err};defer lock.Close()
 marker:=filepath.Join(dir,".migrated")
 if st,e:=os.Lstat(marker);e==nil{if !auditSecure(st){return os.ErrPermission};return nil}else if !os.IsNotExist(e){return e}
 if legacyDir!=""&&filepath.Clean(legacyDir)!=filepath.Clean(dir){
  if _,e:=os.Lstat(legacyDir);e==nil{
   legacy:=bridge{auditDir:legacyDir};oldLock,e:=legacy.auditLock();if e!=nil{return e};defer oldLock.Close()
   for i:=1;i>=0;i--{
    src,dst:=legacy.auditPath(i),b.auditPath(i)
    f,e:=auditOpen(src);if os.IsNotExist(e){continue};if e!=nil{return e}
    raw,e:=io.ReadAll(io.LimitReader(f,64*1024*1024+1));f.Close();if e!=nil{return e};if len(raw)>64*1024*1024{return errors.New("legacy audit exceeds migration limit")}
    if st,e:=os.Lstat(dst);e==nil{
     if !auditSecure(st){return os.ErrPermission};existing,e:=os.ReadFile(dst);if e!=nil{return e};if !bytes.Equal(existing,raw){return errors.New("legacy audit migration conflict")}
    }else if !os.IsNotExist(e){return e}else if e=auditAtomic(dst,raw);e!=nil{return e}
    if e=os.Remove(src);e!=nil{return e}
   }
  }else if !os.IsNotExist(e){return e}
 }
 return auditAtomic(marker,[]byte("1\n"))
}
func(b bridge) auditPath(i int)string{
 name:="audit.jsonl";if i>0{name+=fmt.Sprintf(".%d",i)}
 return filepath.Join(b.auditDirectory(),name)
}
func auditOpen(path string)(*os.File,error){
 fd,err:=syscall.Open(path,syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC,0);if err!=nil{return nil,err}
 f:=os.NewFile(uintptr(fd),path);st,err:=f.Stat();if err!=nil||!auditSecure(st){f.Close();return nil,os.ErrPermission};return f,nil
}
func auditSize(path string)(int64,error){
 st,err:=os.Lstat(path);if os.IsNotExist(err){return 0,nil};if err!=nil{return 0,err};if !auditSecure(st){return 0,os.ErrPermission};return st.Size(),nil
}
func auditAtomic(path string, data []byte)error{
 f,err:=os.CreateTemp(filepath.Dir(path),".audit-");if err!=nil{return err};name:=f.Name();defer os.Remove(name);defer f.Close()
 if err=f.Chmod(0600);err!=nil{return err}
 if _,err=f.Write(data);err!=nil{return err}
 if err=f.Sync();err!=nil{return err}
 if err=f.Close();err!=nil{return err}
 return os.Rename(name,path)
}
func(b bridge) auditPolicyPath()string{return filepath.Join(b.auditDirectory(),"audit-policy.json")}
func(b bridge) readAuditPolicy()(auditpolicy.Policy,error){
 p:=auditpolicy.Default();f,err:=auditOpen(b.auditPolicyPath());if os.IsNotExist(err){return p,nil};if err!=nil{return p,err};defer f.Close()
 d:=json.NewDecoder(io.LimitReader(f,4096));d.DisallowUnknownFields()
 if d.Decode(&p)!=nil||d.Decode(new(any))!=io.EOF||!p.Valid(){return p,errors.New("invalid audit policy")};return p,nil
}
func(b bridge) readAuditFile(i int, visit func(auditEvent,[]byte))error{
 f,err:=auditOpen(b.auditPath(i));if os.IsNotExist(err){return nil};if err!=nil{return err};defer f.Close()
 scanner:=bufio.NewScanner(f)
 for scanner.Scan(){var v auditEvent;line:=scanner.Bytes();if json.Unmarshal(line,&v)==nil&&v.At>0&&!strings.ContainsAny(v.Action,"\n\r"){visit(v,line)}}
 return scanner.Err()
}
func(b bridge) trimAuditSize(p auditpolicy.Policy)error{
 var sizes [auditpolicy.MaxSegments+1]int64;var total int64
 for i:=range sizes{n,err:=auditSize(b.auditPath(i));if err!=nil{return err};sizes[i]=n;total+=n}
 for i:=auditpolicy.MaxSegments;i>0&&total>p.RootBudget();i--{if sizes[i]>0{if err:=os.Remove(b.auditPath(i));err!=nil{return err};total-=sizes[i]}}
 // A pre-upgrade active file may be larger than the new budget.
 if total>p.RootBudget(){var data bytes.Buffer;if err:=b.readAuditFile(0,func(_ auditEvent,line []byte){data.Write(line);data.WriteByte('\n')});err!=nil{return err}
  raw:=data.Bytes();if int64(len(raw))>p.RootBudget(){start:=int64(len(raw))-p.RootBudget();if offset:=bytes.IndexByte(raw[start:],'\n');offset>=0{raw=raw[start+int64(offset)+1:]}else{raw=nil}}
  return auditAtomic(b.auditPath(0),raw)
 }
 return nil
}
func(b bridge) maintainAuditLocked(p auditpolicy.Policy,now int64)error{
 cutoff:=now-int64(p.RetentionDays)*86400
 for i:=0;i<=auditpolicy.MaxSegments;i++{
  var data bytes.Buffer;changed:=false
  if err:=b.readAuditFile(i,func(e auditEvent,line []byte){if e.At<cutoff{changed=true;return};data.Write(line);data.WriteByte('\n')});err!=nil{return err}
  if changed{if data.Len()==0{if err:=os.Remove(b.auditPath(i));err!=nil{return err}}else if err:=auditAtomic(b.auditPath(i),data.Bytes());err!=nil{return err}}
 }
 return b.trimAuditSize(p)
}
func(b bridge) maintainAudit()error{
 lock,err:=b.auditLock();if err!=nil{return err};defer lock.Close()
 p,err:=b.readAuditPolicy();if err!=nil{return err};return b.maintainAuditLocked(p,time.Now().Unix())
}
func(b bridge) appendAuditLocked(p auditpolicy.Policy,e auditEvent)error{
 var nonce [16]byte
 if _,err:=rand.Read(nonce[:]);err!=nil{return err}
 e.ID=hex.EncodeToString(nonce[:])
 raw,err:=json.Marshal(e);if err!=nil{return err};raw=append(raw,'\n')
 if len(raw)>4096{return errors.New("audit record too large")}
 size,err:=auditSize(b.auditPath(0));if err!=nil{return err}
 if size>0&&size+int64(len(raw))>int64(p.RotationMiB)*1024*1024{
  // Check all files before renaming: no symlinks or foreign-owned files.
  for i:=1;i<=auditpolicy.MaxSegments;i++{if _,err=auditSize(b.auditPath(i));err!=nil{return err}}
  for i:=auditpolicy.MaxSegments;i>0;i--{if err=os.Rename(b.auditPath(i-1),b.auditPath(i));err!=nil&&!os.IsNotExist(err){return err}}
 }
 path:=b.auditPath(0);fd,err:=syscall.Open(path,syscall.O_WRONLY|syscall.O_APPEND|syscall.O_CREAT|syscall.O_NOFOLLOW|syscall.O_CLOEXEC,0600);if err!=nil{return err}
 f:=os.NewFile(uintptr(fd),path);st,err:=f.Stat();if err!=nil||!auditSecure(st){f.Close();return os.ErrPermission}
 _,err=f.Write(raw);closeErr:=f.Close();if err!=nil{return err};if closeErr!=nil{return closeErr}
 return b.trimAuditSize(p)
}
func(b bridge) writeAudit(source,action,target,status string)error{
 lock,err:=b.auditLock();if err!=nil{return err};defer lock.Close()
 p,err:=b.readAuditPolicy();if err!=nil{return err}
 return b.appendAuditLocked(p,auditEvent{time.Now().Unix(),source,action,target,status,""})
}
func(b bridge) appendAudit(source,action,target,status string){
 if err:=b.writeAudit(source,action,target,status);err!=nil{log.Printf("audit append: %v",err)}
}
func(b bridge) auditRequest(conn net.Conn,req request,result response){
 switch req.Operation{case "users.create","users.delete","users.rename","users.rotate","users.update","users.reset-traffic","users.subscription.rotate","routing.update","outbounds.update","decoy.update","connection.update","acl.update","backups.create","backups.delete","backups.restore":default:return}
 source:="panel"
 if c,ok:=conn.(*net.UnixConn);ok{if raw,e:=c.SyscallConn();e==nil{_=raw.Control(func(fd uintptr){if cred,e:=syscall.GetsockoptUcred(int(fd),syscall.SOL_SOCKET,syscall.SO_PEERCRED);e==nil&&cred.Uid==0{source="cli"}})}}
 target:="";var payload struct{Username string `json:"username"`};if json.Unmarshal(req.Payload,&payload)==nil&&usernamePattern.MatchString(payload.Username){target=payload.Username}
 status:="error";if result.OK{status="ok";if m,ok:=result.Data.(map[string]string);ok&&m["status"]=="accepted"{status="accepted";if id:=m["operation_id"];len(id)==64{if target!=""{target+=" / "};target+=id}}}
 b.appendAudit(source,req.Operation,target,status)
}

func(b bridge) auditInfoLocked(p auditpolicy.Policy)(rootAuditInfo,error){
 info:=rootAuditInfo{Policy:p}
 for i:=0;i<=auditpolicy.MaxSegments;i++{n,err:=auditSize(b.auditPath(i));if err!=nil{return info,err};info.Bytes+=n
  if err=b.readAuditFile(i,func(_ auditEvent,_ []byte){info.Count++});err!=nil{return info,err}
 };return info,nil
}
func(b bridge) auditList(req request)response{
 if len(req.Payload)!=0&&string(req.Payload)!="null"{return response{Error:"unexpected payload"}}
 lock,err:=b.auditLock();if err!=nil{return response{Error:"audit unavailable"}};defer lock.Close()
 events:=[]auditEvent{}
 if req.Operation=="audit.export" {
  for i:=auditpolicy.MaxSegments;i>=0;i--{
   if err=b.readAuditFile(i,func(v auditEvent,_ []byte){events=append(events,v)});err!=nil{return response{Error:"audit unavailable"}}
  }
 }else{
  events,err=b.recentAuditLocked(300)
  if err!=nil{return response{Error:"audit unavailable"}}
 }
 return response{OK:true,Data:map[string]any{"events":events}}
}
func(b bridge) auditManage(req request)response{
 lock,err:=b.auditLock();if err!=nil{return response{Error:"audit unavailable"}};defer lock.Close()
 p,err:=b.readAuditPolicy();if err!=nil{return response{Error:"audit policy unavailable"}}
 switch req.Operation{
 case "audit.policy.get":
  if len(req.Payload)!=0&&string(req.Payload)!="null"{return response{Error:"unexpected payload"}}
 case "audit.policy.set":
  var next auditpolicy.Policy;d:=json.NewDecoder(bytes.NewReader(req.Payload));d.DisallowUnknownFields()
  if d.Decode(&next)!=nil||d.Decode(new(any))!=io.EOF||!next.Valid(){return response{Error:"invalid audit policy"}}
  raw,_:=json.Marshal(next);if err=auditAtomic(b.auditPolicyPath(),raw);err!=nil{return response{Error:"cannot save audit policy"}}
  p=next
  if err=b.maintainAuditLocked(p,time.Now().Unix());err!=nil{return response{Error:"cannot maintain audit"}}
  if err=b.appendAuditLocked(p,auditEvent{time.Now().Unix(),"bridge","audit.policy.set","","ok",""});err!=nil{return response{Error:"cannot record policy change"}}
 case "audit.clear":
  if len(req.Payload)!=0&&string(req.Payload)!="null"{return response{Error:"unexpected payload"}}
  for i:=0;i<=auditpolicy.MaxSegments;i++{if _,err=auditSize(b.auditPath(i));err!=nil{return response{Error:"unsafe audit file"}}}
  for i:=0;i<=auditpolicy.MaxSegments;i++{if err=os.Remove(b.auditPath(i));err!=nil&&!os.IsNotExist(err){return response{Error:"cannot clear audit"}}}
  if err=b.appendAuditLocked(p,auditEvent{time.Now().Unix(),"bridge","audit.clear","","ok",""});err!=nil{return response{Error:"cannot record audit clear"}}
 default:return response{Error:"unknown audit operation"}
 }
 info,err:=b.auditInfoLocked(p);if err!=nil{return response{Error:"audit unavailable"}};return response{OK:true,Data:info}
}
