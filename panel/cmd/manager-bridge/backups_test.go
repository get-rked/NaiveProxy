package main

import (
 "archive/tar"
 "compress/gzip"
 "crypto/sha256"
 "io"
 "encoding/hex"
 "os"
 "path/filepath"
 "testing"
 "time"
)

func TestCreateBackupArchiveWritesVerifiedSnapshot(t *testing.T){
 source:=t.TempDir()
 file:=filepath.Join(source,"settings.json")
 contents:=[]byte(`{"server":"proxy.example.com"}`)
 if err:=os.WriteFile(file,contents,0600);err!=nil{t.Fatal(err)}
 root:=filepath.Join(t.TempDir(),"backups")
 if err:=os.Mkdir(root,0700);err!=nil{t.Fatal(err)}
 summary,err:=createBackupArchiveForTargets(root,[]string{source})
 if err!=nil{t.Fatal(err)}
 if summary.ID==""||summary.Size==0||summary.CreatedAt==""{t.Fatalf("invalid backup summary: %+v",summary)}
 manifest,err:=verifyBackup(filepath.Join(root,summary.ID,"snapshot.tar.gz"),summary.ID)
 if err!=nil{t.Fatal(err)}
 rel,_:=filepath.Rel("/",file)
 digest:=sha256.Sum256(contents)
 if manifest.Files[filepath.ToSlash(rel)]!=hex.EncodeToString(digest[:]){t.Fatal("snapshot checksum does not match source file")}
 listed,err:=listBackupFiles(root)
 if err!=nil||len(listed)!=1||listed[0].ID!=summary.ID{t.Fatalf("backup inventory mismatch: %#v %v",listed,err)}
}
func TestCreateBackupArchiveRejectsSymlinkSource(t *testing.T){
 source:=t.TempDir()
 target:=filepath.Join(t.TempDir(),"secret")
 if err:=os.WriteFile(target,[]byte("secret"),0600);err!=nil{t.Fatal(err)}
 if err:=os.Symlink(target,filepath.Join(source,"linked-secret"));err!=nil{t.Fatal(err)}
 root:=filepath.Join(t.TempDir(),"backups")
 if err:=os.Mkdir(root,0700);err!=nil{t.Fatal(err)}
 if _,err:=createBackupArchiveForTargets(root,[]string{source});err==nil{t.Fatal("symlink source was accepted")}
 entries,err:=os.ReadDir(root)
 if err!=nil{t.Fatal(err)}
 if len(entries)!=0{t.Fatalf("failed backup left artifacts: %#v",entries)}
}

func TestVerifyBackupRejectsSymlinkArchive(t *testing.T) {
 source:=t.TempDir();if err:=os.WriteFile(filepath.Join(source,"x"),[]byte("x"),0600);err!=nil{t.Fatal(err)}
 root:=filepath.Join(t.TempDir(),"backups");if err:=os.Mkdir(root,0700);err!=nil{t.Fatal(err)}
 summary,err:=createBackupArchiveForTargets(root,[]string{source});if err!=nil{t.Fatal(err)}
 archive:=filepath.Join(root,summary.ID,"snapshot.tar.gz");link:=filepath.Join(root,"linked.tar.gz")
 if err:=os.Symlink(archive,link);err!=nil{t.Fatal(err)}
 if _,err:=verifyBackup(link,summary.ID);err==nil{t.Fatal("symlink archive was accepted")}
}
func TestListBackupsDefersFullIntegrityCheckUntilRestore(t *testing.T) {
 source:=t.TempDir();if err:=os.WriteFile(filepath.Join(source,"x"),[]byte("x"),0600);err!=nil{t.Fatal(err)}
 root:=filepath.Join(t.TempDir(),"backups");if err:=os.Mkdir(root,0700);err!=nil{t.Fatal(err)}
 summary,err:=createBackupArchiveForTargets(root,[]string{source});if err!=nil{t.Fatal(err)}
 archive:=filepath.Join(root,summary.ID,"snapshot.tar.gz");data,err:=os.ReadFile(archive);if err!=nil{t.Fatal(err)}
 data[len(data)-1]^=0xff;if err=os.WriteFile(archive,data,0600);err!=nil{t.Fatal(err)}
 listed,err:=listBackupFiles(root);if err!=nil{t.Fatal(err)}
 if len(listed)!=1||listed[0].ID!=summary.ID{t.Fatalf("metadata inventory was not listed: %#v",listed)}
 if _,err:=verifyBackup(archive,summary.ID);err==nil{t.Fatal("corrupt archive passed restore integrity validation")}
}
func TestManagerBackupLockIsExclusive(t *testing.T) {
 path:=filepath.Join(t.TempDir(),"manager.lock")
 release,err:=acquireManagerLock(path);if err!=nil{t.Fatal(err)}
 if _,err:=acquireManagerLock(path);err==nil{t.Fatal("second transaction lock was acquired")}
 release()
 release2,err:=acquireManagerLock(path);if err!=nil{t.Fatalf("lock was not released: %v",err)};release2()
}

func TestVerifyBackupRejectsManifestWithUnknownFields(t *testing.T) {
 source:=t.TempDir();if err:=os.WriteFile(filepath.Join(source,"x"),[]byte("x"),0600);err!=nil{t.Fatal(err)}
 root:=filepath.Join(t.TempDir(),"backups");if err:=os.Mkdir(root,0700);err!=nil{t.Fatal(err)}
 summary,err:=createBackupArchiveForTargets(root,[]string{source});if err!=nil{t.Fatal(err)}
 archive:=filepath.Join(root,summary.ID,"snapshot.tar.gz")
 original,err:=os.Open(archive);if err!=nil{t.Fatal(err)};gz,err:=gzip.NewReader(original);if err!=nil{t.Fatal(err)}
 tmp:=filepath.Join(root,"rewritten.tar.gz");out,err:=os.OpenFile(tmp,os.O_CREATE|os.O_EXCL|os.O_WRONLY,0600);if err!=nil{t.Fatal(err)}
 writer:=gzip.NewWriter(out);tw:=tar.NewWriter(writer);tr:=tar.NewReader(gz)
 for {h,e:=tr.Next();if e==io.EOF{break};if e!=nil{t.Fatal(e)};data,e:=io.ReadAll(tr);if e!=nil{t.Fatal(e)}
  if h.Name=="manifest.json"{data=append(data[:len(data)-1],[]byte(`,"unexpected":true}`)...);h.Size=int64(len(data))}
  if e=tw.WriteHeader(h);e!=nil{t.Fatal(e)};if len(data)>0{if _,e=tw.Write(data);e!=nil{t.Fatal(e)}}
 }
 if err=tw.Close();err!=nil{t.Fatal(err)};if err=writer.Close();err!=nil{t.Fatal(err)};if err=out.Close();err!=nil{t.Fatal(err)};_ = gz.Close();_ = original.Close()
 if _,err=verifyBackup(tmp,summary.ID);err==nil{t.Fatal("manifest with unknown fields was accepted")}
}


func TestBackupOperationStatusPersistsAcrossBridgeRestart(t *testing.T) {
 path:=filepath.Join(t.TempDir(),"operation.json")
 registry:=newOperationRegistry()
 job:=operationRecord{ID:"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",Status:"failed",BackupID:"0123456789abcdef0123456789abcdef",Error:"permission denied",Created:time.Now().UTC()}
 registry.jobs[job.ID]=job
 b:=bridge{operations:registry,operationFile:path}
 if err:=b.persistBackupOperation(job.ID);err!=nil{t.Fatal(err)}
 restored,ok:=readLastBackupOperation(path)
 if !ok||restored.ID!=job.ID||restored.Status!="failed"||restored.BackupID!=job.BackupID||restored.Error!=job.Error{t.Fatalf("persisted status mismatch: %+v %v",restored,ok)}
 fresh:=bridge{operations:newOperationRegistry(),operationFile:path}
 got:=fresh.handle(request{Operation:"operation.status",Payload:[]byte(`{"id":"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"}`)})
 if !got.OK{t.Fatalf("status was not available after restart: %+v",got)};data,ok:=got.Data.(map[string]string);if !ok||data["error"]!="permission denied"{t.Fatalf("persisted operation error missing: %#v",got.Data)}
}

func TestCopyStagedTargetCopiesFilesAndDirectories(t *testing.T) {
 source:=t.TempDir();nested:=filepath.Join(source,"nested");if err:=os.Mkdir(nested,0750);err!=nil{t.Fatal(err)}
 file:=filepath.Join(nested,"config.json");if err:=os.WriteFile(file,[]byte("snapshot"),0640);err!=nil{t.Fatal(err)};if err:=os.Chmod(file,0640);err!=nil{t.Fatal(err)}
 target:=filepath.Join(t.TempDir(),"restored")
 if err:=copyStagedTarget(source,target);err!=nil{t.Fatal(err)}
 data,err:=os.ReadFile(filepath.Join(target,"nested","config.json"));if err!=nil{t.Fatal(err)}
 if string(data)!="snapshot"{t.Fatalf("restored content mismatch: %q",data)}
 info,err:=os.Stat(filepath.Join(target,"nested","config.json"));if err!=nil{t.Fatal(err)}
 if info.Mode().Perm()!=0640{t.Fatalf("file mode was not preserved: %o",info.Mode().Perm())}
}
func TestCopyStagedTargetRejectsSymlinks(t *testing.T) {
 source:=t.TempDir();target:=filepath.Join(t.TempDir(),"restored")
 if err:=os.Symlink("/etc/passwd",filepath.Join(source,"link"));err!=nil{t.Fatal(err)}
 if err:=copyStagedTarget(source,target);err==nil{t.Fatal("symlink was copied during restore")}
}

func TestCheckInterruptedRestoreRefusesExistingRecoveryData(t *testing.T) {
 target:=filepath.Join(t.TempDir(),"managed")
 if err:=os.WriteFile(target+".restore-old",[]byte("previous"),0600);err!=nil{t.Fatal(err)}
 if err:=checkInterruptedRestore([]string{target});err==nil{t.Fatal("restore continued with unfinished recovery data")}
}

func TestDeleteBackupArchiveRemovesOnlyValidatedBackup(t *testing.T) {
 source:=t.TempDir()
 if err:=os.WriteFile(filepath.Join(source,"config.json"),[]byte("secret"),0600);err!=nil{t.Fatal(err)}
 root:=filepath.Join(t.TempDir(),"backups")
 if err:=os.Mkdir(root,0700);err!=nil{t.Fatal(err)}
 summary,err:=createBackupArchiveForTargets(root,[]string{source});if err!=nil{t.Fatal(err)}
 // Even a damaged archive must be removable; validation is required for restore only.
 if err=os.WriteFile(filepath.Join(root,summary.ID,"snapshot.tar.gz"),[]byte("damaged archive"),0600);err!=nil{t.Fatal(err)}
 if err=deleteBackupArchive(root,summary.ID);err!=nil{t.Fatalf("delete damaged backup: %v",err)}
 if _,err=os.Lstat(filepath.Join(root,summary.ID));!os.IsNotExist(err){t.Fatalf("backup directory still exists: %v",err)}
 if err=deleteBackupArchive(root,"../outside");err==nil{t.Fatal("invalid backup identifier was accepted")}
}
