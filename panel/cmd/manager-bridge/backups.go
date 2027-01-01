package main

import (
 "bytes"
 "context"
 "archive/tar"
 "compress/gzip"
 "crypto/rand"
 "crypto/sha256"
 "encoding/hex"
 "encoding/json"
 "errors"
 "fmt"
 "io"
 "net/http"
 "os"
 "os/exec"
 "path/filepath"
 "regexp"
 "sort"
 "strings"
 "syscall"
 "time"
)

var backupIDPattern = regexp.MustCompile(`^[a-f0-9]{32}$`)
const backupArchiveLimit int64 = 2 << 30
func backupTargetsForRoot(root string) []string {return backupTargetsForInstallRoot(filepath.Dir(filepath.Clean(root)))}
func backupTargetsForInstallRoot(installRoot string) []string {
 return []string{
  filepath.Join(installRoot,"config"),filepath.Join(installRoot,"data"),filepath.Join(installRoot,"panel-data"),
  filepath.Join(installRoot,"bin"),filepath.Join(installRoot,"www"),filepath.Join(installRoot,"clients"),
  filepath.Join(installRoot,"logs"),
  "/etc/systemd/system/naiveproxy-caddy.service",
  "/etc/systemd/system/naiveproxy-panel.service",
  "/etc/systemd/system/naiveproxy-manager-bridge.service",
 }
}
var backupTargets = backupTargetsForRoot("/opt/NaiveProxy/backups")
type backupSummary struct { ID string `json:"id"`; CreatedAt string `json:"created_at"`; Size int64 `json:"size"` }
type backupManifest struct { Version int `json:"version"`; ID string `json:"id"`; CreatedAt time.Time `json:"created_at"`; Files map[string]string `json:"files"`; Services map[string]backupServiceState `json:"services"` }
type backupServiceState struct { Active bool `json:"active"`; Enabled bool `json:"enabled"` }
func secureBackupRoot(root string)error{
 if !filepath.IsAbs(root)||filepath.Clean(root)!=root{return errors.New("invalid backup root")}
 for current:=root;;current=filepath.Dir(current){
  info,err:=os.Lstat(current)
  if err==nil {if info.Mode()&os.ModeSymlink!=0{return errors.New("backup path contains a symlink")};if current!=root&&!info.IsDir(){return errors.New("backup parent is not a directory")};if info.Mode().Perm()&0022!=0&&info.Mode()&os.ModeSticky==0{return errors.New("backup parent is writable by other users")}}
  if err!=nil&&!os.IsNotExist(err){return err}
  if current==string(filepath.Separator){break}
 }
 if err:=os.MkdirAll(root,0700);err!=nil{return err}
 st,err:=os.Lstat(root);if err!=nil{return err}
 if !st.IsDir()||st.Mode()&os.ModeSymlink!=0||st.Mode().Perm()!=0700{return errors.New("unsafe backup root")}
 if os.Geteuid()==0{stat,ok:=st.Sys().(*syscall.Stat_t);if !ok||stat.Uid!=0{return errors.New("backup root must be owned by root")}}
 return nil
}
func (b bridge) listBackups()response{
 items,err:=listBackupFiles(b.backupRoot);if err!=nil{return response{Error:"backup inventory is unavailable"}}
 return response{OK:true,Data:map[string]any{"backups":items}}
}
func listBackupFiles(root string)([]backupSummary,error){
 if err:=secureBackupRoot(root);err!=nil{return nil,err}
 entries,err:=os.ReadDir(root);if err!=nil{return nil,err};out:=[]backupSummary{}
 for _,e:=range entries{
  if !e.IsDir()||!backupIDPattern.MatchString(e.Name()){continue}
  d:=filepath.Join(root,e.Name());ds,err:=os.Lstat(d);if err!=nil||!ds.IsDir()||ds.Mode()&os.ModeSymlink!=0||ds.Mode().Perm()!=0700{continue};if os.Geteuid()==0{st,ok:=ds.Sys().(*syscall.Stat_t);if !ok||st.Uid!=0{continue}}
  p:=filepath.Join(d,"snapshot.tar.gz");fi,err:=os.Lstat(p);if err!=nil||!fi.Mode().IsRegular()||fi.Mode()&os.ModeSymlink!=0||fi.Mode().Perm()!=0600||fi.Size()>backupArchiveLimit{continue}
  if os.Geteuid()==0{stat,ok:=fi.Sys().(*syscall.Stat_t);if !ok||stat.Uid!=0{continue}}
  metadataPath:=filepath.Join(d,"metadata.json");metadataInfo,err:=os.Lstat(metadataPath);if err!=nil||!metadataInfo.Mode().IsRegular()||metadataInfo.Mode()&os.ModeSymlink!=0||metadataInfo.Mode().Perm()!=0600||metadataInfo.Size()>4096{continue}
  if os.Geteuid()==0{stat,ok:=metadataInfo.Sys().(*syscall.Stat_t);if !ok||stat.Uid!=0{continue}}
  metadataFD,err:=syscall.Open(metadataPath,syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW,0);if err!=nil{continue}
  metadataFile:=os.NewFile(uintptr(metadataFD),metadataPath);if metadataFile==nil{_ = syscall.Close(metadataFD);continue}
  decoder:=json.NewDecoder(io.LimitReader(metadataFile,4096));decoder.DisallowUnknownFields();var summary backupSummary
  decodeErr:=decoder.Decode(&summary);if decodeErr==nil{decodeErr=decoder.Decode(new(any));if decodeErr==io.EOF{decodeErr=nil}}
  _=metadataFile.Close()
  if decodeErr!=nil||summary.ID!=e.Name()||summary.Size!=fi.Size(){continue}
  if _,err:=time.Parse(time.RFC3339,summary.CreatedAt);err!=nil{continue}
  out=append(out,summary)
 }
 sort.Slice(out,func(i,j int)bool{return out[i].CreatedAt>out[j].CreatedAt});return out,nil
}
func (b bridge) startBackup(_ request,operation,id string)response{
 if b.operations==nil||b.backupRoot==""||os.Geteuid()!=0{return response{Error:"backup service is unavailable"}}
 if (operation=="backups.restore"||operation=="backups.delete")&&!backupIDPattern.MatchString(id){return response{Error:"invalid backup identifier"}}
 var token [32]byte;if _,err:=rand.Read(token[:]);err!=nil{return response{Error:"backup service is unavailable"}}
 opID:=hex.EncodeToString(token[:]);now:=time.Now()
 b.operations.mu.Lock()
 if b.operations.active{b.operations.mu.Unlock();return response{Error:"another manager operation is running"}}
 for key,j:=range b.operations.jobs{if now.Sub(j.Created)>10*time.Minute&&j.Status!="accepted"&&j.Status!="running"{delete(b.operations.jobs,key)}}
 b.operations.makeRoom()
 if len(b.operations.jobs)>=128{b.operations.mu.Unlock();return response{Error:"operation history is full"}}
 b.operations.active=true;b.operations.jobs[opID]=operationRecord{Operation:operation,ID:opID,Status:"accepted",BackupID:id,Created:now};b.operations.mu.Unlock()
 go b.runBackup(opID,operation,id)
 return response{OK:true,Data:map[string]string{"operation_id":opID,"status":"accepted","backup_id":id}}
}
func (b bridge) runBackup(opID,operation,id string){
 b.updateOperation(opID,"running")
 release,err:=acquireManagerLock(b.lockFile)
 if err!=nil{b.updateOperationFailure(opID,err.Error());_ = b.persistBackupOperation(opID);return}
 defer release()
 if operation=="backups.create"{var created backupSummary
 created,err=createBackupArchiveAt(b.backupRoot,b.installRoot)
 if err==nil{_,err=verifyBackup(filepath.Join(b.backupRoot,created.ID,"snapshot.tar.gz"),created.ID)}
 if err==nil{ b.operations.mu.Lock();job:=b.operations.jobs[opID];job.BackupID=created.ID;b.operations.jobs[opID]=job;b.operations.mu.Unlock() }}else if operation=="backups.restore"{err=restoreBackupArchiveAt(b.backupRoot,b.installRoot,id)}else if operation=="backups.delete"{err=deleteBackupArchive(b.backupRoot,id)}else{err=errors.New("unsupported backup operation")}
 if err!=nil{b.updateOperationFailure(opID,err.Error());_ = b.persistBackupOperation(opID);return}
 b.updateOperation(opID,"succeeded")
 if err:=b.persistBackupOperation(opID);err!=nil{return}
 if operation=="backups.restore" {
  archive:=filepath.Join(b.backupRoot,id,"snapshot.tar.gz")
  manifest,verifyErr:=verifyBackup(archive,id)
  if verifyErr==nil {
   time.AfterFunc(8*time.Second,func(){
    if manifest.Services["naiveproxy-manager-bridge.service"].Active {
     _=exec.Command("systemctl","restart","naiveproxy-manager-bridge.service").Run()
    } else {
     _=exec.Command("systemctl","stop","naiveproxy-manager-bridge.service").Run()
    }
   })
  }
 }
}
func acquireManagerLock(path string)(func(),error){
 if path==""{path="/run/lock/naiveproxy-manager.lock"}
 if !filepath.IsAbs(path)||filepath.Clean(path)!=path{return nil,errors.New("invalid manager lock path")}
 if err:=os.MkdirAll(filepath.Dir(path),0755);err!=nil{return nil,err}
 if st,err:=os.Lstat(path);err==nil&&(st.Mode()&os.ModeSymlink!=0||!st.Mode().IsRegular()){return nil,errors.New("unsafe manager lock file")}else if err!=nil&&!os.IsNotExist(err){return nil,err}
 file,err:=os.OpenFile(path,os.O_CREATE|os.O_RDWR,0600);if err!=nil{return nil,err}
 if err=syscall.Flock(int(file.Fd()),syscall.LOCK_EX|syscall.LOCK_NB);err!=nil{file.Close();return nil,errors.New("another manager operation is running")}
 return func(){_ = syscall.Flock(int(file.Fd()),syscall.LOCK_UN);_ = file.Close()},nil
}
func createBackupArchive(root string)(backupSummary,error){return createBackupArchiveAt(root,filepath.Dir(filepath.Clean(root)))}
func createBackupArchiveAt(root,installRoot string)(backupSummary,error){
 if os.Geteuid()!=0{return backupSummary{},errors.New("root privileges required")}
 return createBackupArchiveForTargets(root,backupTargetsForInstallRoot(installRoot))
}
func createBackupArchiveForTargets(root string,targets []string)(backupSummary,error){
 var result backupSummary
 if err:=secureBackupRoot(root);err!=nil{return result,err}
 var raw [16]byte;if _,err:=rand.Read(raw[:]);err!=nil{return result,err}
 id:=hex.EncodeToString(raw[:]);created:=time.Now().UTC()
 temp,err:=os.MkdirTemp(root,".building-");if err!=nil{return result,err};defer os.RemoveAll(temp);_ = os.Chmod(temp,0700)
 file,err:=os.OpenFile(filepath.Join(temp,"snapshot.tar.gz"),os.O_CREATE|os.O_EXCL|os.O_WRONLY,0600);if err!=nil{return result,err}
 gz:=gzip.NewWriter(file);tw:=tar.NewWriter(gz);manifest:=backupManifest{Version:1,ID:id,CreatedAt:created,Files:map[string]string{},Services:map[string]backupServiceState{}}
 for _,svc:=range []string{"naiveproxy-caddy.service","naiveproxy-panel.service","naiveproxy-manager-bridge.service"}{manifest.Services[svc]=backupServiceState{Active:systemdState(svc)=="active",Enabled:systemdEnabled(svc)}}
 var walkTotal int64
 for _,target:=range targets{
  source,openErr:=openBackupTarget(target)
  if os.IsNotExist(openErr){continue}
  if openErr!=nil{_ = tw.Close();_ = gz.Close();_ = file.Close();return result,fmt.Errorf("unsafe backup source %s: %w",target,openErr)}
  rel:=strings.TrimPrefix(filepath.Clean(target),string(filepath.Separator))
  walkErr:=writeBackupFD(tw,source,filepath.ToSlash(rel),manifest.Files,&walkTotal)
  _=source.Close()
  if walkErr!=nil{_ = tw.Close();_ = gz.Close();_ = file.Close();return result,walkErr}
 }
 data,err:=json.Marshal(manifest);if err==nil{err=tw.WriteHeader(&tar.Header{Name:"manifest.json",Mode:0600,Size:int64(len(data)),ModTime:created})};if err==nil{_,err=tw.Write(data)}
 if e:=tw.Close();err==nil{err=e};if e:=gz.Close();err==nil{err=e};if e:=file.Close();err==nil{err=e};if err!=nil{return result,err}
 archiveInfo,err:=os.Stat(filepath.Join(temp,"snapshot.tar.gz"));if err!=nil{return result,err};if archiveInfo.Size()>backupArchiveLimit{return result,errors.New("compressed backup exceeds maximum size")}
 final:=filepath.Join(root,id);if err=os.Rename(temp,final);err!=nil{return result,err};if err=os.Chmod(final,0700);err!=nil{return result,err}
 st,err:=os.Stat(filepath.Join(final,"snapshot.tar.gz"));if err!=nil{_ = os.RemoveAll(final);return result,err}
 summary:=backupSummary{ID:id,CreatedAt:created.Format(time.RFC3339),Size:st.Size()}
 metadata,err:=json.Marshal(summary);if err!=nil{_ = os.RemoveAll(final);return result,err}
 meta,err:=os.OpenFile(filepath.Join(final,"metadata.json"),os.O_CREATE|os.O_EXCL|os.O_WRONLY,0600);if err!=nil{_ = os.RemoveAll(final);return result,err}
 if _,err=meta.Write(metadata);err==nil{err=meta.Sync()};closeErr:=meta.Close();if err==nil{err=closeErr};if err!=nil{_ = os.RemoveAll(final);return result,err}
 return summary,nil
}
func openBackupArchive(path string)(*os.File,error){
 fd,err:=syscall.Open(path,syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW,0);if err!=nil{return nil,err}
 file:=os.NewFile(uintptr(fd),path);if file==nil{_ = syscall.Close(fd);return nil,errors.New("archive could not be opened")}
 st,err:=file.Stat();if err!=nil{file.Close();return nil,err}
 if !st.Mode().IsRegular()||st.Mode().Perm()!=0600||st.Size()>backupArchiveLimit{file.Close();return nil,errors.New("unsafe archive")}
 if os.Geteuid()==0{stat,ok:=st.Sys().(*syscall.Stat_t);if !ok||stat.Uid!=0{file.Close();return nil,errors.New("archive must be root-owned")}}
 return file,nil
}
func verifyBackup(path,id string)(backupManifest,error){
 var manifest backupManifest
 f,err:=openBackupArchive(path);if err!=nil{return manifest,err};defer f.Close()
 gz,err:=gzip.NewReader(f);if err!=nil{return manifest,err};defer gz.Close();tr:=tar.NewReader(gz);seen:=map[string]bool{};seenPaths:=map[string]bool{};found:=false
 entries:=0;var expanded int64
 actualFiles:=map[string]string{}
 for{h,e:=tr.Next();if e==io.EOF{break};if e!=nil{return manifest,e};entries++;if entries>100001||h.Size<0||h.Size>backupArchiveLimit{return manifest,errors.New("archive entry limits exceeded")};expanded+=h.Size;if expanded>backupArchiveLimit{return manifest,errors.New("archive expanded size exceeds limit")}
  if h.Name=="manifest.json"{if found||h.Typeflag!=tar.TypeReg||h.Size>8<<20{return manifest,errors.New("invalid manifest entry")};data,e:=io.ReadAll(io.LimitReader(tr,8<<20+1));if e!=nil{return manifest,e}
   decoder:=json.NewDecoder(bytes.NewReader(data));decoder.DisallowUnknownFields()
   if e=decoder.Decode(&manifest);e!=nil{return manifest,e};if decoder.Decode(new(any))!=io.EOF{return manifest,errors.New("manifest contains trailing data")}
   found=true;continue}
  clean:=filepath.Clean(filepath.FromSlash(strings.TrimPrefix(h.Name,"payload/")));if !strings.HasPrefix(h.Name,"payload/")||filepath.IsAbs(clean)||clean=="."||clean==".."||strings.HasPrefix(clean,".."+string(filepath.Separator))||seen[h.Name]||seenPaths[filepath.ToSlash(clean)]{return manifest,errors.New("unsafe archive path")}
  seenPaths[filepath.ToSlash(clean)]=true
  if h.Typeflag!=tar.TypeReg&&h.Typeflag!=tar.TypeDir{return manifest,errors.New("unsupported archive entry type")}
  seen[h.Name]=true
  if h.Typeflag==tar.TypeReg {hash:=sha256.New();n,e:=io.Copy(hash,tr);if e!=nil{return manifest,e};if n!=h.Size{return manifest,errors.New("truncated archive entry")};actualFiles[filepath.ToSlash(clean)]=hex.EncodeToString(hash.Sum(nil))}
 }
 if _,err:=io.Copy(io.Discard,gz);err!=nil{return manifest,err}
 if !found||manifest.Version!=1||manifest.ID!=id||!backupIDPattern.MatchString(id)||manifest.CreatedAt.IsZero()||len(manifest.Files)>100000||len(manifest.Services)!=3||manifest.Files==nil{return manifest,errors.New("manifest mismatch")}
 for _,service:=range []string{"naiveproxy-caddy.service","naiveproxy-panel.service","naiveproxy-manager-bridge.service"}{if _,ok:=manifest.Services[service];!ok{return manifest,errors.New("manifest service state is incomplete")}}
 if len(actualFiles)!=len(manifest.Files){return manifest,errors.New("archive file inventory does not match manifest")}
 for name,sum:=range manifest.Files{if len(sum)!=64{ return manifest,errors.New("invalid file checksum")};if _,e:=hex.DecodeString(sum);e!=nil{return manifest,e};if filepath.IsAbs(name)||filepath.Clean(name)!=name||strings.HasPrefix(name,".."){return manifest,errors.New("invalid manifest path")};if actualFiles[name]!=sum{return manifest,errors.New("archive file checksum mismatch")}}
 return manifest,nil
}
func restoreBackupArchive(root,id string)error{return restoreBackupArchiveAt(root,filepath.Dir(filepath.Clean(root)),id)}
func restoreBackupArchiveAt(root,installRoot,id string)error{
 return restoreBackupSection(root,installRoot,id,"")
}
func restoreBackupSection(root,installRoot,id,section string)error{
 if section!=""&&!selectableTarget(section){return errors.New("invalid section")}
 if os.Geteuid()!=0{return errors.New("root privileges required")};if !backupIDPattern.MatchString(id){return errors.New("invalid backup identifier")};if err:=secureBackupRoot(root);err!=nil{return err}
 dir:=filepath.Join(root,id);dirInfo,dirErr:=os.Lstat(dir);if dirErr!=nil{return dirErr};if !dirInfo.IsDir()||dirInfo.Mode()&os.ModeSymlink!=0||dirInfo.Mode().Perm()!=0700{return errors.New("unsafe backup directory")};if os.Geteuid()==0{st,ok:=dirInfo.Sys().(*syscall.Stat_t);if !ok||st.Uid!=0{return errors.New("backup directory must be root-owned")}}
 archive:=filepath.Join(dir,"snapshot.tar.gz");manifest,err:=verifyBackup(archive,id);if err!=nil{return err}
 targets:=backupTargetsForInstallRoot(installRoot)
 if err:=checkInterruptedRestore(targets);err!=nil{return err}
 // Verify every archived regular file against the manifest before touching live paths.
 f,err:=openBackupArchive(archive);if err!=nil{return err};gz,err:=gzip.NewReader(f);if err!=nil{f.Close();return err};tr:=tar.NewReader(gz)
 staged,err:=os.MkdirTemp(root,".restore-");if err!=nil{gz.Close();f.Close();return err};_ = os.Chmod(staged,0700);defer os.RemoveAll(staged)
 seen:=map[string]bool{};var expanded int64;type directoryMetadata struct{path string;mode os.FileMode;uid,gid int;modTime time.Time};directories:=[]directoryMetadata{}
 for{h,e:=tr.Next();if e==io.EOF{break};if e!=nil{err=e;break};if h.Name=="manifest.json"{continue};expanded+=h.Size;if expanded>backupArchiveLimit{err=errors.New("archive expanded size exceeds limit");break}
  rel:=strings.TrimPrefix(h.Name,"payload/");clean:=filepath.Clean(filepath.FromSlash(rel));if clean=="."||filepath.IsAbs(clean)||strings.HasPrefix(clean,"..")||!allowedBackupPathForTargets("/"+clean,targets){err=errors.New("archive contains an unapproved path");break}
  dst:=filepath.Join(staged,clean);if h.Typeflag==tar.TypeDir{if err=os.MkdirAll(dst,0700);err!=nil{break};directories=append(directories,directoryMetadata{path:dst,mode:os.FileMode(h.Mode)&0777,uid:int(h.Uid),gid:int(h.Gid),modTime:h.ModTime});continue}
  if h.Typeflag!=tar.TypeReg||h.Size<0||h.Size>backupArchiveLimit{err=errors.New("archive contains an unsupported entry");break}
  if err=os.MkdirAll(filepath.Dir(dst),0700);err!=nil{break};out,e:=os.OpenFile(dst,os.O_CREATE|os.O_EXCL|os.O_WRONLY,0600);if e!=nil{err=e;break}
  hash:=sha256.New();n,e:=io.Copy(out,io.TeeReader(tr,hash));ce:=out.Close();if e==nil{e=ce};if e!=nil{err=e;break};if n!=h.Size||manifest.Files[rel]!=hex.EncodeToString(hash.Sum(nil)){err=errors.New("archive checksum mismatch");break};seen[rel]=true
  if err=os.Chmod(dst,os.FileMode(h.Mode)&0777);err!=nil{break};if err=os.Chtimes(dst,h.ModTime,h.ModTime);err!=nil{break};if err=os.Chown(dst,int(h.Uid),int(h.Gid));err!=nil{break}
 }
 _=gz.Close();_=f.Close();if err!=nil{return err}
 if len(seen)!=len(manifest.Files){return errors.New("archive is incomplete")}
 sort.Slice(directories,func(i,j int)bool{return len(directories[i].path)>len(directories[j].path)})
 for _,dir:=range directories{if err=os.Chmod(dir.path,dir.mode);err!=nil{return err};if err=os.Chtimes(dir.path,dir.modTime,dir.modTime);err!=nil{return err};if err=os.Chown(dir.path,dir.uid,dir.gid);err!=nil{return err}}
 if section!=""{
  target:=filepath.Join(installRoot,section)
  if info,e:=os.Lstat(filepath.Join(staged,strings.TrimPrefix(target,"/")));e!=nil||!info.IsDir(){return errors.New("snapshot section missing")}
  targets=[]string{target}
 }
 // Restore through a verified rollback snapshot; no service is stopped until extraction and validation finish.
 rollback,err:=createBackupArchiveAt(root,installRoot);if err!=nil{return fmt.Errorf("cannot create rollback snapshot: %w",err)}
 _=rollback
 services:=[]string{"naiveproxy-caddy.service","naiveproxy-panel.service"}
 states:=manifest.Services
 previous:=map[string]string{};previousEnabled:=map[string]bool{}
 for _,svc:=range services{previous[svc]=systemdState(svc);previousEnabled[svc]=systemdEnabled(svc)}
 previousBridgeEnabled:=systemdEnabled("naiveproxy-manager-bridge.service")
 if section!=""{
  for _,svc:=range services{
   if previous[svc]!="active"&&previous[svc]!="inactive"{return errors.New("unstable service state")}
   states[svc]=backupServiceState{Active:previous[svc]=="active",Enabled:previousEnabled[svc]}
  }
  states["naiveproxy-manager-bridge.service"]=backupServiceState{Enabled:previousBridgeEnabled}
 }
 for _,svc:=range services{if previous[svc]=="active"{if e:=exec.Command("systemctl","stop",svc).Run();e!=nil{for _,restoreSvc:=range services{if previous[restoreSvc]=="active"{_ = exec.Command("systemctl","start",restoreSvc).Run()}};return fmt.Errorf("could not stop %s before restore",svc)}}}
 applied:=[]string{}
 rollbackArchive:=filepath.Join(root,rollback.ID,"snapshot.tar.gz")
 rollbackLive:=func()error{
  failures:=[]string{}
  for _,svc:=range services{if e:=exec.Command("systemctl","stop",svc).Run();e!=nil{failures=append(failures,"stop before rollback "+svc)}}
  for i:=len(applied)-1;i>=0;i--{target:=applied[i];exists,e:=backupArchiveHasTarget(rollbackArchive,target);if e!=nil{failures=append(failures,"inspect "+target);continue};if exists{if e=restoreOneTargetFromArchive(rollbackArchive,target);e!=nil{failures=append(failures,"restore "+target)}}else if e=os.RemoveAll(target);e!=nil{failures=append(failures,"remove "+target)}}
  if e:=exec.Command("systemctl","daemon-reload").Run();e!=nil{failures=append(failures,"systemd daemon-reload")}
  if e:=validateCaddyConfigWithin(installRoot,30*time.Second);e!=nil{failures=append(failures,"validate rollback Caddy configuration")}
  for _,svc:=range services{
   if previousEnabled[svc]{if e:=exec.Command("systemctl","enable",svc).Run();e!=nil{failures=append(failures,"enable "+svc)}}else{if e:=exec.Command("systemctl","disable",svc).Run();e!=nil{failures=append(failures,"disable "+svc)}}
   if previous[svc]=="active"{if e:=exec.Command("systemctl","start",svc).Run();e!=nil{failures=append(failures,"start "+svc)}else if systemdState(svc)!="active"{failures=append(failures,"verify active "+svc)}}else{if e:=exec.Command("systemctl","stop",svc).Run();e!=nil{failures=append(failures,"stop "+svc)}}
  }
  if previous["naiveproxy-panel.service"]=="active"{if e:=waitForPanelHealth();e!=nil{failures=append(failures,"verify panel health after rollback")}}
  if previousBridgeEnabled{if e:=exec.Command("systemctl","enable","naiveproxy-manager-bridge.service").Run();e!=nil{failures=append(failures,"enable naiveproxy-manager-bridge.service")}}else{if e:=exec.Command("systemctl","disable","naiveproxy-manager-bridge.service").Run();e!=nil{failures=append(failures,"disable naiveproxy-manager-bridge.service")}}
  if len(failures)==0{for _,target:=range applied{_ = os.RemoveAll(target+".restore-old")}}
  if len(failures)>0{return fmt.Errorf("%s",strings.Join(failures,", "))};return nil
 }
 rollbackAndReport:=func(cause error)error{if rollbackErr:=rollbackLive();rollbackErr!=nil{return fmt.Errorf("%w; rollback also failed: %v",cause,rollbackErr)};return cause}
 for _,target:=range targets{
  if _,e:=os.Lstat(target);e!=nil&&!os.IsNotExist(e){err=e;break}
  stagedTarget:=filepath.Join(staged,strings.TrimPrefix(target,"/"))
  backupOld:=target+".restore-old"
  if _,oldErr:=os.Lstat(backupOld);oldErr==nil{err=errors.New("unfinished restore recovery data exists");break}else if oldErr!=nil&&!os.IsNotExist(oldErr){err=oldErr;break}
  if _,e:=os.Lstat(stagedTarget);os.IsNotExist(e){
   if _,liveErr:=os.Lstat(target);liveErr==nil{if e=os.Rename(target,backupOld);e!=nil{err=e;break};applied=append(applied,target)}else if liveErr!=nil&&!os.IsNotExist(liveErr){err=liveErr;break}
   continue
  }else if e!=nil{err=e;break}
  targetTemp,e:=os.MkdirTemp(filepath.Dir(target),".np-restore-");if e!=nil{err=e;break}
  stagedCopy:=filepath.Join(targetTemp,"payload")
  if e=copyStagedTarget(stagedTarget,stagedCopy);e!=nil{_ = os.RemoveAll(targetTemp);err=e;break}
  hadTarget:=false
  if _,e:=os.Lstat(target);e==nil{if e=os.Rename(target,backupOld);e!=nil{_ = os.RemoveAll(targetTemp);err=e;break};hadTarget=true}else if !os.IsNotExist(e){_ = os.RemoveAll(targetTemp);err=e;break}
  applied=append(applied,target)
  if e:=os.Rename(stagedCopy,target);e!=nil{if hadTarget{_ = os.Rename(backupOld,target)};_ = os.RemoveAll(targetTemp);err=e;break}
  _ = os.RemoveAll(targetTemp)
 }
 if err!=nil{return rollbackAndReport(fmt.Errorf("restore failed: %w",err))}
 if e:=exec.Command("systemctl","daemon-reload").Run();e!=nil{return rollbackAndReport(errors.New("systemd reload failed"))}
 if e:=validateCaddyConfigWithin(installRoot,30*time.Second);e!=nil{return rollbackAndReport(errors.New("restored Caddy configuration failed validation"))}
 for _,svc:=range services{if states[svc].Enabled{if e:=exec.Command("systemctl","enable",svc).Run();e!=nil{return rollbackAndReport(fmt.Errorf("could not enable %s",svc))}}else{if e:=exec.Command("systemctl","disable",svc).Run();e!=nil{return rollbackAndReport(fmt.Errorf("could not disable %s",svc))}};if states[svc].Active{if e:=exec.Command("systemctl","start",svc).Run();e!=nil{return rollbackAndReport(fmt.Errorf("service %s failed to start",svc))};if systemdState(svc)!="active"{return rollbackAndReport(fmt.Errorf("service %s did not become active",svc))}}else{_ = exec.Command("systemctl","stop",svc).Run()}}
 if states["naiveproxy-panel.service"].Active{if e:=waitForPanelHealth();e!=nil{return rollbackAndReport(e)}}
 if states["naiveproxy-manager-bridge.service"].Enabled{if e:=exec.Command("systemctl","enable","naiveproxy-manager-bridge.service").Run();e!=nil{return rollbackAndReport(errors.New("could not restore Manager Bridge enabled state"))}}else{if e:=exec.Command("systemctl","disable","naiveproxy-manager-bridge.service").Run();e!=nil{return rollbackAndReport(errors.New("could not restore Manager Bridge enabled state"))}}
 for _,target:=range applied{_ = os.RemoveAll(target+".restore-old")}
 return nil
}
func allowedBackupPath(path string)bool{return allowedBackupPathForTargets(path,backupTargets)}
func allowedBackupPathForTargets(path string,targets []string)bool{for _,root:=range targets{if path==root||strings.HasPrefix(path,root+string(filepath.Separator)){return true}};return false}
func systemdState(service string)string{out,err:=exec.Command("systemctl","is-active",service).Output();if err!=nil{return strings.TrimSpace(string(out))};return strings.TrimSpace(string(out))}
func systemdEnabled(service string)bool{out,err:=exec.Command("systemctl","is-enabled",service).Output();return err==nil&&strings.TrimSpace(string(out))=="enabled"}

func restoreOneTargetFromArchive(archive,target string)error{
 manifest,err:=verifyBackup(archive,filepath.Base(filepath.Dir(archive)));if err!=nil{return err}
 f,err:=openBackupArchive(archive);if err!=nil{return err};defer f.Close()
 gz,err:=gzip.NewReader(f);if err!=nil{return err};defer gz.Close();tr:=tar.NewReader(gz)
 parent:=filepath.Dir(target);tmp,err:=os.MkdirTemp(parent,".np-rollback-");if err!=nil{return err};defer os.RemoveAll(tmp)
 rootName:=strings.TrimPrefix(target,"/");found:=false
 type rollbackDirectoryMetadata struct{path string;mode os.FileMode;uid,gid int;modTime time.Time};directories:=[]rollbackDirectoryMetadata{}
 for{h,e:=tr.Next();if e==io.EOF{break};if e!=nil{return e};if h.Name=="manifest.json"{continue}
  rel:=strings.TrimPrefix(h.Name,"payload/");if rel!=rootName&&!strings.HasPrefix(rel,rootName+"/"){continue}
  if h.Typeflag!=tar.TypeReg&&h.Typeflag!=tar.TypeDir{return errors.New("unsupported rollback archive entry")}
  suffix:=strings.TrimPrefix(rel,rootName);suffix=strings.TrimLeft(suffix,string(filepath.Separator));dst:=filepath.Join(tmp,"root",suffix)
  if h.Typeflag==tar.TypeDir{if err=os.MkdirAll(dst,0700);err!=nil{return err};directories=append(directories,rollbackDirectoryMetadata{path:dst,mode:os.FileMode(h.Mode)&0777,uid:int(h.Uid),gid:int(h.Gid),modTime:h.ModTime});found=true;continue}
  if h.Size<0||h.Size>backupArchiveLimit{return errors.New("invalid rollback file size")}
  if err=os.MkdirAll(filepath.Dir(dst),0700);err!=nil{return err}
  out,e:=os.OpenFile(dst,os.O_CREATE|os.O_EXCL|os.O_WRONLY,0600);if e!=nil{return e};hash:=sha256.New();n,e:=io.Copy(out,io.TeeReader(tr,hash));ce:=out.Close();if e==nil{e=ce};if e!=nil{return e}
  if n!=h.Size||manifest.Files[rel]!=hex.EncodeToString(hash.Sum(nil)){return errors.New("rollback checksum mismatch")}
  if err=os.Chmod(dst,os.FileMode(h.Mode)&0777);err!=nil{return err};if err=os.Chtimes(dst,h.ModTime,h.ModTime);err!=nil{return err};if err=os.Chown(dst,int(h.Uid),int(h.Gid));err!=nil{return err};found=true
 }
 if !found{return errors.New("rollback target missing from snapshot")}
 sort.Slice(directories,func(i,j int)bool{return len(directories[i].path)>len(directories[j].path)});for _,dir:=range directories{if err=os.Chmod(dir.path,dir.mode);err!=nil{return err};if err=os.Chtimes(dir.path,dir.modTime,dir.modTime);err!=nil{return err};if err=os.Chown(dir.path,dir.uid,dir.gid);err!=nil{return err}}
 staged:=filepath.Join(tmp,"root");if _,err=os.Lstat(staged);err!=nil{return err}
 old:=target+".rollback-old";_ = os.RemoveAll(old)
 if _,err=os.Lstat(target);err==nil{if err=os.Rename(target,old);err!=nil{return err}}
 if err=os.Rename(staged,target);err!=nil{_ = os.Rename(old,target);return err}
 _=os.RemoveAll(old);return nil
}

func backupArchiveHasTarget(archive,target string)(bool,error){
 f,err:=openBackupArchive(archive);if err!=nil{return false,err};defer f.Close()
 gz,err:=gzip.NewReader(f);if err!=nil{return false,err};defer gz.Close();tr:=tar.NewReader(gz)
 name:=strings.TrimPrefix(target,"/")
 for{h,e:=tr.Next();if e==io.EOF{return false,nil};if e!=nil{return false,e};if h.Name=="manifest.json"{continue};rel:=strings.TrimPrefix(h.Name,"payload/");if rel==name||strings.HasPrefix(rel,name+"/"){return true,nil}}
}

func openBackupTarget(path string)(*os.File,error){
 if !filepath.IsAbs(path)||filepath.Clean(path)!=path{return nil,errors.New("backup target must be a clean absolute path")}
 fd,err:=syscall.Open("/",syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_CLOEXEC,0);if err!=nil{return nil,err}
 parts:=strings.Split(strings.TrimPrefix(path,"/"),string(filepath.Separator))
 for i,part:=range parts{
  if part==""||part=="."||part==".."{_ = syscall.Close(fd);return nil,errors.New("invalid backup target component")}
  flags:=syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW|syscall.O_NONBLOCK
  if i<len(parts)-1{flags|=syscall.O_DIRECTORY}
  next,e:=syscall.Openat(fd,part,flags,0);_ = syscall.Close(fd);if e!=nil{return nil,e};fd=next
 }
 f:=os.NewFile(uintptr(fd),path);if f==nil{_ = syscall.Close(fd);return nil,errors.New("backup target could not be opened")};return f,nil
}
func writeBackupFD(tw *tar.Writer,source *os.File,archiveName string,checksums map[string]string,total *int64)error{
 info,err:=source.Stat();if err!=nil{return err}
 if info.Mode()&os.ModeSymlink!=0{return errors.New("symlink encountered in backup source")}
 header,err:=tar.FileInfoHeader(info,"");if err!=nil{return err};header.Name="payload/"+archiveName
 if info.IsDir(){
  header.Name+="/";header.Typeflag=tar.TypeDir;header.Size=0;if err=tw.WriteHeader(header);err!=nil{return err}
  children,err:=source.ReadDir(-1);if err!=nil{return err}
  for _,child:=range children{flags:=syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW|syscall.O_NONBLOCK;childFD,e:=syscall.Openat(int(source.Fd()),child.Name(),flags,0);if e!=nil{return fmt.Errorf("cannot safely open backup entry %s: %w",child.Name(),e)}
   childFile:=os.NewFile(uintptr(childFD),child.Name());if childFile==nil{_ = syscall.Close(childFD);return errors.New("backup entry could not be opened")}
   e=writeBackupFD(tw,childFile,archiveName+"/"+child.Name(),checksums,total);_ = childFile.Close();if e!=nil{return e}
  };return nil
 }
 if !info.Mode().IsRegular(){return fmt.Errorf("unsupported file type in backup source: %s",archiveName)}
 if info.Size()<0||*total+info.Size()>backupArchiveLimit{return errors.New("backup exceeds maximum size")}
 hash:=sha256.New();header.Size=info.Size();if err=tw.WriteHeader(header);err!=nil{return err}
 n,err:=io.Copy(tw,io.TeeReader(source,hash));if err!=nil{return err};after,statErr:=source.Stat();if statErr!=nil{return statErr}
 if n!=info.Size()||after.Size()!=info.Size()||!after.ModTime().Equal(info.ModTime()){return errors.New("source file changed during backup")}
 checksums[archiveName]=hex.EncodeToString(hash.Sum(nil));*total+=n;return nil
}

type persistedBackupOperation struct {
 ID string `json:"id"`
 Status string `json:"status"`
 BackupID string `json:"backup_id"`
 Created time.Time `json:"created_at"`
 Error string `json:"error,omitempty"`
}
func (b bridge) persistBackupOperation(id string)error{
 if b.operationFile==""{return errors.New("operation file is not configured")}
 b.operations.mu.Lock();job,ok:=b.operations.jobs[id];b.operations.mu.Unlock()
 if !ok{return errors.New("operation is missing")}
 record:=persistedBackupOperation{ID:job.ID,Status:job.Status,BackupID:job.BackupID,Created:job.Created,Error:job.Error}
 data,err:=json.Marshal(record);if err!=nil{return err}
 path:=b.operationFile;if !filepath.IsAbs(path)||filepath.Clean(path)!=path{return errors.New("invalid operation file path")}
 parent:=filepath.Dir(path);if err=os.MkdirAll(parent,0755);err!=nil{return err}
 tmp,err:=os.CreateTemp(parent,".backup-operation-*");if err!=nil{return err};name:=tmp.Name();defer os.Remove(name)
 if err=tmp.Chmod(0600);err==nil{_,err=tmp.Write(data)};if err==nil{err=tmp.Sync()};closeErr:=tmp.Close();if err==nil{err=closeErr};if err!=nil{return err}
 return os.Rename(name,path)
}
func readLastBackupOperation(path string)(persistedBackupOperation,bool){
 var result persistedBackupOperation
 if path==""||!filepath.IsAbs(path)||filepath.Clean(path)!=path{return result,false}
 fd,err:=syscall.Open(path,syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW,0);if err!=nil{return result,false}
 file:=os.NewFile(uintptr(fd),path);if file==nil{_ = syscall.Close(fd);return result,false};defer file.Close()
 info,err:=file.Stat();if err!=nil||!info.Mode().IsRegular()||info.Mode().Perm()!=0600{return result,false}
 if os.Geteuid()==0{st,ok:=info.Sys().(*syscall.Stat_t);if !ok||st.Uid!=0{return result,false}}
 decoder:=json.NewDecoder(io.LimitReader(file,4096));decoder.DisallowUnknownFields()
 if decoder.Decode(&result)!=nil||decoder.Decode(new(any))!=io.EOF{return persistedBackupOperation{},false}
 if !regexp.MustCompile("^[a-f0-9]{64}$").MatchString(result.ID)||result.Created.IsZero()||time.Since(result.Created)>24*time.Hour||time.Now().Before(result.Created)||(result.Status!="succeeded"&&result.Status!="failed")||!backupIDPattern.MatchString(result.BackupID)&&result.BackupID!=""{return persistedBackupOperation{},false}
 return result,true
}

func waitForPanelHealth()error{
 deadline:=time.Now().Add(20*time.Second)
 client:=&http.Client{Timeout:1500*time.Millisecond}
 for time.Now().Before(deadline){
  ctx,cancel:=context.WithTimeout(context.Background(),1500*time.Millisecond)
  request,err:=http.NewRequestWithContext(ctx,http.MethodGet,"http://127.0.0.1:8787/api/health",nil)
  if err==nil{response,requestErr:=client.Do(request);if requestErr==nil{_ = response.Body.Close();if response.StatusCode==http.StatusOK{cancel();return nil}}}
  cancel();time.Sleep(500*time.Millisecond)
 }
 return errors.New("restored panel did not pass its health check")
}

func copyStagedTarget(source,target string)error{
 info,err:=os.Lstat(source);if err!=nil{return err}
 if info.Mode()&os.ModeSymlink!=0{return errors.New("staged restore contains a symlink")}
 if info.IsDir(){
  if err=os.Mkdir(target,0700);err!=nil{return err}
  entries,err:=os.ReadDir(source);if err!=nil{return err}
  for _,entry:=range entries{if err=copyStagedTarget(filepath.Join(source,entry.Name()),filepath.Join(target,entry.Name()));err!=nil{return err}}
  stat,ok:=info.Sys().(*syscall.Stat_t);if !ok{return errors.New("staged directory metadata is unavailable")}
  if err=os.Chmod(target,info.Mode().Perm());err!=nil{return err}
  if err=os.Chtimes(target,info.ModTime(),info.ModTime());err!=nil{return err}
  return os.Chown(target,int(stat.Uid),int(stat.Gid))
 }
 if !info.Mode().IsRegular(){return errors.New("staged restore contains an unsupported file type")}
 fd,err:=syscall.Open(source,syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW,0);if err!=nil{return err}
 input:=os.NewFile(uintptr(fd),source);if input==nil{_ = syscall.Close(fd);return errors.New("staged file could not be opened")}
 defer input.Close()
 opened,err:=input.Stat();if err!=nil{return err};if !opened.Mode().IsRegular()||opened.Size()!=info.Size()||!opened.ModTime().Equal(info.ModTime()){return errors.New("staged file changed during restore")}
 output,err:=os.OpenFile(target,os.O_CREATE|os.O_EXCL|os.O_WRONLY,0600);if err!=nil{return err}
 copied,copyErr:=io.Copy(output,input);if copyErr==nil&&copied!=info.Size(){copyErr=errors.New("staged file copy was incomplete")}
 if copyErr==nil{copyErr=output.Sync()};closeErr:=output.Close();if copyErr==nil{copyErr=closeErr};if copyErr!=nil{return copyErr}
 stat,ok:=info.Sys().(*syscall.Stat_t);if !ok{return errors.New("staged file metadata is unavailable")}
 if err=os.Chmod(target,info.Mode().Perm());err!=nil{return err};if err=os.Chtimes(target,info.ModTime(),info.ModTime());err!=nil{return err}
 return os.Chown(target,int(stat.Uid),int(stat.Gid))
}

func checkInterruptedRestore(targets []string)error{
 for _,target:=range targets{
  old:=target+".restore-old"
  if _,err:=os.Lstat(old);err==nil{return fmt.Errorf("unfinished restore recovery data exists for %s; do not start another restore",filepath.Base(target))}else if !os.IsNotExist(err){return err}
 }
 return nil
}

func deleteBackupArchive(root,id string)error{
 if !backupIDPattern.MatchString(id){return errors.New("invalid backup identifier")}
 if err:=secureBackupRoot(root);err!=nil{return err}
 dir:=filepath.Join(root,id)
 info,err:=os.Lstat(dir);if err!=nil{return err}
 if !info.IsDir()||info.Mode()&os.ModeSymlink!=0||info.Mode().Perm()!=0700{return errors.New("unsafe backup directory")}
 if os.Geteuid()==0{if st,ok:=info.Sys().(*syscall.Stat_t);!ok||st.Uid!=0{return errors.New("backup directory must be root-owned")}}
 // Integrity checks belong to restore, not cleanup: damaged archives must remain deletable.
 if err:=os.RemoveAll(dir);err!=nil{return fmt.Errorf("remove backup directory: %w",err)}
 if _,err:=os.Lstat(dir);!os.IsNotExist(err){if err==nil{return errors.New("backup directory still exists after deletion")};return err}
 return nil
}
