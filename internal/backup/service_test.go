package backup

import(
 "archive/tar"\n "bytes"
 "compress/gzip"
 "context"
 "database/sql"
 "os"
 "path/filepath"
 "testing"
 "syscall"
 _ "github.com/mattn/go-sqlite3"
)
func TestCreateAndRestore(t *testing.T){
 dir:=t.TempDir();if e:=os.Chmod(dir,0700);e!=nil{t.Fatal(e)};dbPath:=filepath.Join(dir,"manager.db");db,e:=sql.Open("sqlite3",dbPath);if e!=nil{t.Fatal(e)}
 if _,e=db.Exec("CREATE TABLE sample(value TEXT); INSERT INTO sample(value) VALUES('before')");e!=nil{t.Fatal(e)}
 if e=os.WriteFile(dbPath+".key",make([]byte,32),0600);e!=nil{t.Fatal(e)}
 for _,name:=range []string{"certificates","traffic","caddy","caddy-home","caddy-data","caddy-config"}{if e=os.MkdirAll(filepath.Join(dir,name),0700);e!=nil{t.Fatal(e)}}
 for _,name:=range []string{"site-one","site-two"}{if e=os.MkdirAll(filepath.Join(dir,"sites",name),0700);e!=nil{t.Fatal(e)}}
 if e=os.WriteFile(filepath.Join(dir,"sites","site-one","index.html"),[]byte("northstar"),0600);e!=nil{t.Fatal(e)}
 if e=os.WriteFile(filepath.Join(dir,"sites","site-two","index.html"),[]byte("fieldnotes"),0600);e!=nil{t.Fatal(e)}
 if e=os.WriteFile(filepath.Join(dir,"certificates","cert.pem"),[]byte("certificate"),0600);e!=nil{t.Fatal(e)}
 if e=os.WriteFile(filepath.Join(dir,"traffic","events.jsonl"),[]byte("events"),0600);e!=nil{t.Fatal(e)}
 if e=os.WriteFile(filepath.Join(dir,"Caddyfile"),[]byte("secret config"),0600);e!=nil{t.Fatal(e)}
 if e=os.MkdirAll(filepath.Join(dir,"caddy-data","acme"),0700);e!=nil{t.Fatal(e)}
 if e=os.WriteFile(filepath.Join(dir,"caddy-data","acme","account.json"),[]byte("acme state"),0600);e!=nil{t.Fatal(e)}
 if e=os.WriteFile(filepath.Join(dir,"caddy-config","config.json"),[]byte("caddy config"),0600);e!=nil{t.Fatal(e)}
 svc,e:=New(db,dbPath,dir);if e!=nil{t.Fatal(e)}
 archive:=filepath.Join(dir,"backups","test.tar.gz");if e=svc.Create(context.Background(),archive);e!=nil{t.Fatal(e)}
 if _,e=db.Exec("UPDATE sample SET value='after'");e!=nil{t.Fatal(e)}
 if e=os.Remove(filepath.Join(dir,"certificates","cert.pem"));e!=nil{t.Fatal(e)}
 if e=db.Close();e!=nil{t.Fatal(e)}
 if e=RestoreWithKey(archive,dbPath,dir,key);e!=nil{t.Fatal(e)}
 restored,e:=sql.Open("sqlite3",dbPath);if e!=nil{t.Fatal(e)};defer restored.Close()
 var value string;if e=restored.QueryRow("SELECT value FROM sample").Scan(&value);e!=nil{t.Fatal(e)}
 if value!="before"{t.Fatalf("restored DB value=%q",value)}
 archives,e:=svc.List();if e!=nil{t.Fatal(e)};if len(archives)<2{t.Fatalf("expected original and automatic pre-restore backups, got %d",len(archives))}
 if _,e=os.Stat(filepath.Join(dir,"certificates","cert.pem"));e!=nil{t.Fatal(e)}
 if raw,e:=os.ReadFile(filepath.Join(dir,"Caddyfile"));e!=nil||string(raw)!="secret config"{t.Fatalf("restored Caddyfile=%q err=%v",raw,e)}
 if raw,e:=os.ReadFile(filepath.Join(dir,"sites","site-one","index.html"));e!=nil||string(raw)!="northstar"{t.Fatalf("restored first decoy site=%q err=%v",raw,e)}
 if raw,e:=os.ReadFile(filepath.Join(dir,"sites","site-two","index.html"));e!=nil||string(raw)!="fieldnotes"{t.Fatalf("restored second decoy site=%q err=%v",raw,e)}
 if raw,e:=os.ReadFile(filepath.Join(dir,"caddy-data","acme","account.json"));e!=nil||string(raw)!="acme state"{t.Fatalf("restored ACME state=%q err=%v",raw,e)}
 if raw,e:=os.ReadFile(filepath.Join(dir,"caddy-config","config.json"));e!=nil||string(raw)!="caddy config"{t.Fatalf("restored Caddy config=%q err=%v",raw,e)}
}
func TestRestoreRejectsTraversal(t *testing.T){
 dir:=t.TempDir();archive:=filepath.Join(dir,"bad.tar.gz")
 f,e:=os.Create(archive);if e!=nil{t.Fatal(e)}
 // Write a minimal gzip/tar archive with a path that escapes the staging directory.
 gz:=gzip.NewWriter(f);tw:=tar.NewWriter(gz)
 if e=tw.WriteHeader(&tar.Header{Name:"../escape",Mode:0600,Size:1,Typeflag:tar.TypeReg});e!=nil{t.Fatal(e)}
 _,_=tw.Write([]byte("x"));_ = tw.Close();_ = gz.Close();_ = f.Close()
 dataDir:=filepath.Join(dir,"data");if e=os.Mkdir(dataDir,0700);e!=nil{t.Fatal(e)}
 if e=RestoreWithKey(archive,filepath.Join(dataDir,"manager.db"),dataDir,nil);e==nil{t.Fatal("expected traversal rejection")}
 if _,e=os.Stat(filepath.Join(dir,"escape"));!os.IsNotExist(e){t.Fatalf("traversal created outside file: %v",e)}
}

func TestRestoreRefusesWhileCaddyIsRunning(t *testing.T){
 dir:=t.TempDir();if e:=os.Chmod(dir,0700);e!=nil{t.Fatal(e)}
 archive:=filepath.Join(dir,"backup.tar.gz");if e:=os.WriteFile(archive,[]byte("not a valid archive"),0600);e!=nil{t.Fatal(e)}
 lock,e:=os.OpenFile(filepath.Join(dir,".caddy.lock"),os.O_CREATE|os.O_RDWR,0600);if e!=nil{t.Fatal(e)};defer lock.Close()
 if e=syscall.Flock(int(lock.Fd()),syscall.LOCK_EX|syscall.LOCK_NB);e!=nil{t.Fatal(e)};defer syscall.Flock(int(lock.Fd()),syscall.LOCK_UN)
 if e=RestoreWithKey(archive,filepath.Join(dir,"manager.db"),dir,nil);e==nil{t.Fatal("restore must refuse while Caddy lock is held")}
}

func TestEncryptedBackupRejectsWrongKeyAndTampering(t *testing.T) {
 dir:=t.TempDir();_ = os.Chmod(dir,0700)
 dbPath:=filepath.Join(dir,"manager.db");db,err:=sql.Open("sqlite3",dbPath);if err!=nil{t.Fatal(err)}
 _,err=db.Exec("CREATE TABLE sample(value TEXT); INSERT INTO sample(value) VALUES('private-data')");if err!=nil{t.Fatal(err)}
 if err=os.WriteFile(dbPath+".key",make([]byte,32),0600);err!=nil{t.Fatal(err)}
 svc,err:=New(db,dbPath,dir);if err!=nil{t.Fatal(err)}
 key:=bytes.Repeat([]byte{0x11},32);if err=svc.SetEncryptionKey(key);err!=nil{t.Fatal(err)}
 archive:=filepath.Join(dir,"backups","secure.tar.gz.enc");if err=svc.Create(context.Background(),archive);err!=nil{t.Fatal(err)}
 _=db.Close()
 wrong:=bytes.Repeat([]byte{0x22},32)
 if err=RestoreWithKey(archive,dbPath,dir,wrong);err==nil{t.Fatal("wrong backup key was accepted")}
 raw,err:=os.ReadFile(archive);if err!=nil{t.Fatal(err)}
 raw[len(raw)/2]^=0x80
 tampered:=filepath.Join(dir,"tampered.tar.gz.enc");if err=os.WriteFile(tampered,raw,0600);err!=nil{t.Fatal(err)}
 if err=RestoreWithKey(tampered,dbPath,dir,key);err==nil{t.Fatal("tampered backup was accepted")}
}
