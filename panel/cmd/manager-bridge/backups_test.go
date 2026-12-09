package main

import (
 "archive/tar"
 "compress/gzip"
 "encoding/json"
 "os"
 "path/filepath"
 "testing"
 "time"
)

func TestSecureBackupRootRequiresPrivateRealDirectory(t *testing.T){
 root:=filepath.Join(t.TempDir(),"backups")
 if err:=secureBackupRoot(root);err!=nil{t.Fatal(err)}
 st,err:=os.Stat(root);if err!=nil{t.Fatal(err)}
 if st.Mode().Perm()!=0700{t.Fatalf("permissions=%o",st.Mode().Perm())}
 link:=filepath.Join(t.TempDir(),"linked")
 if err:=os.Symlink(root,link);err!=nil{t.Fatal(err)}
 if err:=secureBackupRoot(link);err==nil{t.Fatal("symlink backup root was accepted")}
}
func TestVerifyBackupRejectsTraversalAndWrongID(t *testing.T){
 root:=t.TempDir();path:=filepath.Join(root,"snapshot.tar.gz")
 f,err:=os.OpenFile(path,os.O_CREATE|os.O_WRONLY,0600);if err!=nil{t.Fatal(err)}
 gz:=gzip.NewWriter(f);tw:=tar.NewWriter(gz)
 manifest:=backupManifest{Version:1,ID:"0123456789abcdef0123456789abcdef",CreatedAt:time.Now(),Files:map[string]string{},Services:map[string]backupServiceState{"naiveproxy-caddy.service":{},"naiveproxy-panel.service":{},"naiveproxy-manager-bridge.service":{}}}
 raw,_:=json.Marshal(manifest)
 _=tw.WriteHeader(&tar.Header{Name:"payload/../../etc/passwd",Mode:0600,Size:1,Typeflag:tar.TypeReg})
 _,_=tw.Write([]byte("x"))
 _=tw.WriteHeader(&tar.Header{Name:"manifest.json",Mode:0600,Size:int64(len(raw)),Typeflag:tar.TypeReg})
 _,_=tw.Write(raw);if err:=tw.Close();err!=nil{t.Fatal(err)};if err:=gz.Close();err!=nil{t.Fatal(err)};if err:=f.Close();err!=nil{t.Fatal(err)}
 if _,err:=verifyBackup(path,manifest.ID);err==nil{t.Fatal("archive path traversal was accepted")}
 if _,err:=verifyBackup(path,"ffffffffffffffffffffffffffffffff");err==nil{t.Fatal("archive with mismatched id was accepted")}
}
func TestVerifyBackupRejectsSymlinkTarEntry(t *testing.T){
 root:=t.TempDir();path:=filepath.Join(root,"snapshot.tar.gz")
 f,err:=os.OpenFile(path,os.O_CREATE|os.O_WRONLY,0600);if err!=nil{t.Fatal(err)}
 gz:=gzip.NewWriter(f);tw:=tar.NewWriter(gz)
 manifest:=backupManifest{Version:1,ID:"0123456789abcdef0123456789abcdef",CreatedAt:time.Now(),Files:map[string]string{},Services:map[string]backupServiceState{"naiveproxy-caddy.service":{},"naiveproxy-panel.service":{},"naiveproxy-manager-bridge.service":{}}}
 raw,_:=json.Marshal(manifest)
 _=tw.WriteHeader(&tar.Header{Name:"payload/opt/NaiveProxy/config/link",Typeflag:tar.TypeSymlink,Linkname:"/etc/passwd"})
 _=tw.WriteHeader(&tar.Header{Name:"manifest.json",Mode:0600,Size:int64(len(raw)),Typeflag:tar.TypeReg});_,_=tw.Write(raw)
 _=tw.Close();_ =gz.Close();_ =f.Close()
 if _,err:=verifyBackup(path,manifest.ID);err==nil{t.Fatal("symlink tar entry was accepted")}
}
