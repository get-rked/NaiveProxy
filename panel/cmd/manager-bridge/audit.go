package main

import (
 "bufio"
 "encoding/json"
 "io"
 "net"
 "os"
 "path/filepath"
 "strings"
 "syscall"
 "time"
)
type auditEvent struct {At int64 `json:"at"`;Source string `json:"source"`;Action string `json:"action"`;Target string `json:"target"`;Status string `json:"status"`}
func(b bridge) auditLock()(f *os.File,err error){
 if b.installRoot==""{return nil,os.ErrNotExist}
 path:=filepath.Join(b.installRoot,"config","audit.lock")
 fd,err:=syscall.Open(path,syscall.O_CREAT|syscall.O_RDWR|syscall.O_NOFOLLOW|syscall.O_CLOEXEC,0600);if err!=nil{return nil,err}
 f=os.NewFile(uintptr(fd),path);st,err:=f.Stat();if err!=nil||!st.Mode().IsRegular()||st.Mode().Perm()!=0600{f.Close();return nil,os.ErrPermission}
 if err=syscall.Flock(fd,syscall.LOCK_EX);err!=nil{f.Close();return nil,err};return f,nil
}
func(b bridge) appendAudit(source,action,target,status string){
 lock,err:=b.auditLock();if err!=nil{return};defer lock.Close()
 path:=filepath.Join(b.installRoot,"config","audit.jsonl")
 if st,e:=os.Lstat(path);e==nil{if !st.Mode().IsRegular()||st.Mode().Perm()!=0600{return};if st.Size()>=2<<20{if os.Rename(path,path+".1")!=nil{return}}}
 fd,err:=syscall.Open(path,syscall.O_WRONLY|syscall.O_APPEND|syscall.O_CREAT|syscall.O_NOFOLLOW|syscall.O_CLOEXEC,0600);if err!=nil{return};f:=os.NewFile(uintptr(fd),path);defer f.Close()
 _=json.NewEncoder(f).Encode(auditEvent{time.Now().Unix(),source,action,target,status})
}
func(b bridge) auditRequest(conn net.Conn,req request,result response){
 switch req.Operation{case "users.create","users.delete","users.rename","users.rotate","users.update","users.reset-traffic","users.subscription.rotate","routing.update","decoy.update","connection.update","backups.create","backups.delete","backups.restore","updates.apply":default:return}
 source:="panel"
 if c,ok:=conn.(*net.UnixConn);ok{if raw,e:=c.SyscallConn();e==nil{_=raw.Control(func(fd uintptr){if cred,e:=syscall.GetsockoptUcred(int(fd),syscall.SOL_SOCKET,syscall.SO_PEERCRED);e==nil&&cred.Uid==0{source="cli"}})}}
 target:="";var payload struct{Username string `json:"username"`};if json.Unmarshal(req.Payload,&payload)==nil&&usernamePattern.MatchString(payload.Username){target=payload.Username}
 status:="error";if result.OK{status="ok";if m,ok:=result.Data.(map[string]string);ok&&m["status"]=="accepted"{status="accepted";if id:=m["operation_id"];len(id)==64{if target!=""{target+=" / "};target+=id}}}
 b.appendAudit(source,req.Operation,target,status)
}
func(b bridge) auditList(req request)response{
 if len(req.Payload)!=0&&string(req.Payload)!="null"{return response{Error:"unexpected payload"}}
 lock,err:=b.auditLock();if err!=nil{return response{Error:"audit unavailable"}};defer lock.Close()
 events:=[]auditEvent{}
 for _,name:=range []string{"audit.jsonl.1","audit.jsonl"}{
  path:=filepath.Join(b.installRoot,"config",name);fd,e:=syscall.Open(path,syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC,0);if e!=nil{continue}
  f:=os.NewFile(uintptr(fd),path);st,e:=f.Stat();if e!=nil||!st.Mode().IsRegular()||st.Mode().Perm()!=0600{f.Close();continue}
  scanner:=bufio.NewScanner(io.LimitReader(f,3<<20));for scanner.Scan(){var v auditEvent;if json.Unmarshal(scanner.Bytes(),&v)==nil&&v.At>0&&!strings.ContainsAny(v.Action,"\n\r"){events=append(events,v);if len(events)>300{events=events[1:]}}};f.Close()
 }
 return response{OK:true,Data:map[string]any{"events":events}}
}
