package main

import (
 "context"
 "crypto/rand"
 "encoding/hex"
 "errors"
 "io/fs"
 "os"
 "path/filepath"
 "regexp"
 "time"
)

var backupIDPattern = regexp.MustCompile(`^[a-f0-9]{32}$`)
func (b bridge) listBackups() response {
 items,err:=listBackupFiles(b.backupRoot)
 if err!=nil{return response{Error:"backup inventory is unavailable"}}
 return response{OK:true,Data:map[string]any{"backups":items}}
}
func listBackupFiles(root string)([]backupSummary,error){
 if !filepath.IsAbs(root)||filepath.Clean(root)!=root{return nil,errors.New("invalid backup root")}
 if err:=os.MkdirAll(root,0700);err!=nil{return nil,err}
 st,err:=os.Lstat(root);if err!=nil||!st.IsDir()||st.Mode()&os.ModeSymlink!=0||st.Mode().Perm()!=0700{return nil,errors.New("unsafe backup root")}
 entries,err:=os.ReadDir(root);if err!=nil{return nil,err}
 out:=[]backupSummary{}
 for _,e:=range entries{
  if !e.IsDir()||!backupIDPattern.MatchString(e.Name()){continue}
  d:=filepath.Join(root,e.Name());ds,err:=os.Lstat(d);if err!=nil||ds.Mode()&os.ModeSymlink!=0||ds.Mode().Perm()!=0700{continue}
  f:=filepath.Join(d,"snapshot.tar.gz");fi,err:=os.Lstat(f);if err!=nil||!fi.Mode().IsRegular()||fi.Mode()&os.ModeSymlink!=0||fi.Mode().Perm()!=0600{continue}
  out=append(out,backupSummary{ID:e.Name(),Size:fi.Size()})
 }
 return out,nil
}
func (b bridge) startBackup(req request,operation,id string) response {
 if b.operations==nil||b.backupRoot==""||os.Geteuid()!=0{return response{Error:"backup service is unavailable"}}
 var token [16]byte;if _,err:=rand.Read(token[:]);err!=nil{return response{Error:"backup service is unavailable"}}
 opID:=hex.EncodeToString(token[:])+hex.EncodeToString(token[:])
 now:=time.Now()
 b.operations.mu.Lock()
 if b.operations.active{b.operations.mu.Unlock();return response{Error:"another manager operation is running"}}
 for key,j:=range b.operations.jobs{if now.Sub(j.Created)>10*time.Minute&&j.Status!="accepted"&&j.Status!="running"{delete(b.operations.jobs,key)}}
 if len(b.operations.jobs)>=128{b.operations.mu.Unlock();return response{Error:"operation history is full"}}
 b.operations.active=true;b.operations.jobs[opID]=operationRecord{ID:opID,Status:"accepted",BackupID:id,Created:now};b.operations.mu.Unlock()
 go b.runBackup(opID,operation,id)
 return response{OK:true,Data:map[string]string{"operation_id":opID,"status":"accepted","backup_id":id}}
}
func (b bridge) runBackup(opID,operation,id string){
 b.updateOperation(opID,"running")
 var err error
 switch operation{
 case "backups.create":
  _,err=createBackupArchive(b.backupRoot)
 case "backups.restore":
  err=restoreBackupArchive(b.backupRoot,id)
 default:err=errors.New("unsupported backup operation")
 }
 if err!=nil{b.updateOperation(opID,"failed")}else{b.updateOperation(opID,"succeeded")}
}
func createBackupArchive(root string)(backupSummary,error){
 return backupSummary{},errors.New("backup archive writer is not initialized")
}
func restoreBackupArchive(root,id string)error{
 if !backupIDPattern.MatchString(id){return errors.New("invalid backup id")}
 return errors.New("restore transaction is not initialized")
}
var _ fs.FileMode
var _ = context.Background
