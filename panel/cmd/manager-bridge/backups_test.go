package main

import (
 "crypto/sha256"
 "encoding/hex"
 "os"
 "path/filepath"
 "testing"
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
