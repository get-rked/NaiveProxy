package main

import (
 "encoding/json"
 "errors"
 "fmt"
 "os"
 "os/exec"
 "path/filepath"
 "time"
)

// Local root console only. The passphrase is read by age from the TTY.
func snapshotConsole(args []string) error {
 const root="/opt/NaiveProxy/backups"
 if os.Geteuid()!=0 || len(args)!=3 || !backupIDPattern.MatchString(args[1]){
  return errors.New("root required: --snapshot export|import|restore ID FILE.age|config|clients|www|logs|panel-data")
 }
 if err:=secureBackupRoot(root);err!=nil{return err}
 action,id,file:=args[0],args[1],args[2]
 if action=="restore" && !selectableTarget(file){return errors.New("unsupported section")}
 release,err:=acquireManagerLock("")
 if err!=nil{return err}
 defer release()
 if action=="restore"{return restoreBackupSection(root,filepath.Dir(root),id,file)}
 if !filepath.IsAbs(file)||filepath.Clean(file)!=file||filepath.Ext(file)!=".age"{return errors.New("absolute .age path required")}
 dir:=filepath.Join(root,id)
 archive:=filepath.Join(dir,"snapshot.tar.gz")
 run:=func(argv ...string)error{
  cmd:=exec.Command("/usr/bin/age",argv...)
  cmd.Stdin=os.Stdin;cmd.Stderr=os.Stderr
  return cmd.Run()
 }
 switch action{
 case "export":
  inventory,err:=listBackupFiles(root);if err!=nil{return err}
  found:=false
  for _,item:=range inventory{if item.ID==id{found=true;break}}
  if !found{return errors.New("unknown snapshot")}
  if _,err=verifyBackup(archive,id);err!=nil{return err}
  temp,err:=os.MkdirTemp(filepath.Dir(file),".encrypted-")
  if err!=nil{return err};defer os.RemoveAll(temp)
  out:=filepath.Join(temp,"snapshot.age")
  if err=run("-p","-o",out,archive);err!=nil{return err}
  if err=os.Chmod(out,0600);err!=nil{return err}
  return os.Link(out,file)
 case "import":
  if _,err:=os.Lstat(dir);!os.IsNotExist(err){return errors.New("snapshot already exists or is inaccessible")}
  info,err:=os.Lstat(file)
  if err!=nil||!info.Mode().IsRegular()||info.Size()>backupArchiveLimit+8<<20{return errors.New("invalid encrypted file")}
  temp,err:=os.MkdirTemp(root,".import-")
  if err!=nil{return err};defer os.RemoveAll(temp)
  path:=filepath.Join(temp,"snapshot.tar.gz")
  if err=run("-d","-o",path,file);err!=nil{return err}
  if err=os.Chmod(path,0600);err!=nil{return err}
  return publishSnapshot(temp,root,id)
 }
 return errors.New("unsupported snapshot operation")
}

func publishSnapshot(temp,root,id string)error{
 path:=filepath.Join(temp,"snapshot.tar.gz")
 m,err:=verifyBackup(path,id);if err!=nil{return err}
 for name:=range m.Files{
  if !allowedBackupPath("/"+name){return fmt.Errorf("unapproved snapshot path")}
 }
 info,err:=os.Stat(path);if err!=nil{return err}
 summary,err:=json.Marshal(backupSummary{ID:id,CreatedAt:m.CreatedAt.UTC().Format(time.RFC3339),Size:info.Size()})
 if err!=nil{return err}
 if err=os.WriteFile(filepath.Join(temp,"metadata.json"),summary,0600);err!=nil{return err}
 dest:=filepath.Join(root,id)
 if _,err=os.Lstat(dest);!os.IsNotExist(err){return errors.New("destination occupied")}
 return os.Rename(temp,dest)
}

func selectableTarget(name string)bool{
 switch name{case "config","clients","www","logs","panel-data":return true}
 return false
}
