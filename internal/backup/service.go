package backup

import(
 "archive/tar"
 "compress/gzip"
 "context"
 "database/sql"
 "encoding/json"
 "fmt"
 "io"
 "os"
 "path"
 "path/filepath"
 "sort"
 "strings"
 "syscall"
 "time"
 _ "github.com/mattn/go-sqlite3"
)

const maxArchiveBytes int64=1<<30
const maxArchiveEntries=10000

type Manifest struct{Version int `json:"version"`;Database string `json:"database"`;CreatedAt string `json:"created_at"`}
type Archive struct{Name string `json:"name"`;Size int64 `json:"size"`;ModifiedAt time.Time `json:"modified_at"`}
type Service struct{db *sql.DB;dbPath,dataDir,backupDir string;backupKey []byte}
func New(db *sql.DB,dbPath,dataDir string)(*Service,error){
 if db==nil{return nil,fmt.Errorf("backup: database is required")}
 absDB,e:=filepath.Abs(dbPath);if e!=nil{return nil,e};absDir,e:=filepath.Abs(dataDir);if e!=nil{return nil,e}
 if filepath.Dir(absDB)!=absDir{return nil,fmt.Errorf("database must be directly inside data directory")}
 return &Service{db:db,dbPath:absDB,dataDir:absDir,backupDir:filepath.Join(absDir,"backups")},nil
}
func(s *Service)SetEncryptionKey(key []byte)error{if len(key)!=32{return fmt.Errorf("backup encryption key must contain 32 bytes")};s.backupKey=append([]byte(nil),key...);return nil}
func(s *Service)ensureBackupDir()error{
 if e:=os.MkdirAll(s.backupDir,0700);e!=nil{return e}
 info,e:=os.Lstat(s.backupDir);if e!=nil{return e}
 if !info.IsDir()||info.Mode()&os.ModeSymlink!=0||info.Mode().Perm()&0077!=0{return fmt.Errorf("backup directory must be private (0700)")}
 return nil
}
func(s *Service)CreateDefault(ctx context.Context)(string,error){
 if e:=s.ensureBackupDir();e!=nil{return "",e}
 name:="naiveproxy-"+time.Now().UTC().Format("20060102-150405.000000000")+".tar.gz.enc"
 dst:=filepath.Join(s.backupDir,name)
 if e:=s.Create(ctx,dst);e!=nil{return "",e};if e:=chownToDataDirOwner(dst,s.dataDir);e!=nil{return "",e};return dst,nil
}
func(s *Service)Create(ctx context.Context,destination string)error{
 if len(s.backupKey)!=32{return fmt.Errorf("backup encryption key is not configured; install /etc/naiveproxy/backup.key")}
 destination,e:=filepath.Abs(destination);if e!=nil{return e}
 parent:=filepath.Dir(destination);if e=os.MkdirAll(parent,0700);e!=nil{return e}
 if _,e=os.Lstat(destination);e==nil{return fmt.Errorf("backup destination already exists")}else if !os.IsNotExist(e){return e}
 info,e:=os.Lstat(parent);if e!=nil{return e};if !info.IsDir()||info.Mode()&os.ModeSymlink!=0||info.Mode().Perm()&0077!=0{return fmt.Errorf("backup destination directory must be private (0700)")}
 snapshotDir,e:=os.MkdirTemp(s.dataDir,".backup-snapshot-*");if e!=nil{return e};defer os.RemoveAll(snapshotDir)
 snapshot:=filepath.Join(snapshotDir,filepath.Base(s.dbPath))
 if _,e=s.db.ExecContext(ctx,"VACUUM INTO ?",snapshot);e!=nil{return fmt.Errorf("create consistent SQLite snapshot: %w",e)}
 if e=checkDatabase(snapshot);e!=nil{return e}
 tmpName:=filepath.Join(snapshotDir,"archive.tar.gz")
 tmp,e:=os.OpenFile(tmpName,os.O_CREATE|os.O_EXCL|os.O_WRONLY,0600);if e!=nil{return e}
 gz,gzErr:=gzip.NewWriterLevel(tmp,gzip.BestSpeed);if gzErr!=nil{_ = tmp.Close();return gzErr};tw:=tar.NewWriter(gz)
 manifest:=Manifest{Version:1,Database:filepath.Base(s.dbPath),CreatedAt:time.Now().UTC().Format(time.RFC3339Nano)}
 raw,_:=json.Marshal(manifest)
 if e=writeBytes(tw,"manifest.json",raw);e!=nil{tw.Close();gz.Close();tmp.Close();return e}
 if e=addFile(tw,snapshot,manifest.Database);e!=nil{tw.Close();gz.Close();tmp.Close();return e}
 keyPath:=s.dbPath+".key"
 if e=addFile(tw,keyPath,manifest.Database+".key");e!=nil{tw.Close();gz.Close();tmp.Close();return fmt.Errorf("include master key: %w",e)}
 for _,name:=range []string{"certificates","traffic","caddy","caddy-home","caddy-data","caddy-config","sites"}{
  source:=filepath.Join(s.dataDir,name)
  if e=addPathOrEmptyDir(tw,source,name);e!=nil{tw.Close();gz.Close();tmp.Close();return e}
 }
 caddyfile:=filepath.Join(s.dataDir,"Caddyfile")
 if _,e=os.Lstat(caddyfile);e==nil{if e=addFile(tw,caddyfile,"Caddyfile");e!=nil{tw.Close();gz.Close();tmp.Close();return e}}else if !os.IsNotExist(e){tw.Close();gz.Close();tmp.Close();return e}
 if e=tw.Close();e!=nil{gz.Close();tmp.Close();return e}
 if e=gz.Close();e!=nil{tmp.Close();return e}
 if e=tmp.Sync();e!=nil{tmp.Close();return e}
 if e=tmp.Close();e!=nil{return e}
 encryptedTmp,e:=os.CreateTemp(parent,".naiveproxy-backup-*.enc");if e!=nil{return e}
 encryptedName:=encryptedTmp.Name();defer os.Remove(encryptedName)
 if e=encryptedTmp.Chmod(0600);e!=nil{_ = encryptedTmp.Close();return e}
 plain,e:=os.Open(tmpName);if e!=nil{_ = encryptedTmp.Close();return e}
 encryptErr:=encryptArchive(encryptedTmp,plain,s.backupKey)
 closePlainErr:=plain.Close();if encryptErr==nil{encryptErr=closePlainErr}
 if encryptErr==nil{encryptErr=encryptedTmp.Sync()}
 closeEncryptedErr:=encryptedTmp.Close();if encryptErr==nil{encryptErr=closeEncryptedErr}
 if encryptErr!=nil{return encryptErr}
 if e=os.Rename(encryptedName,destination);e!=nil{return e}
 return os.Chmod(destination,0600)
}
func(s *Service)List()([]Archive,error){
 if e:=s.ensureBackupDir();e!=nil{return nil,e}
 entries,e:=os.ReadDir(s.backupDir);if e!=nil{return nil,e}
 result:=make([]Archive,0)
 for _,entry:=range entries{
  if entry.IsDir()||(!strings.HasSuffix(entry.Name(),".tar.gz")&&!strings.HasSuffix(entry.Name(),".tar.gz.enc")){continue}
  info,e:=entry.Info();if e!=nil{return nil,e};if !info.Mode().IsRegular()||info.Mode().Perm()&0077!=0{continue}
  result=append(result,Archive{Name:entry.Name(),Size:info.Size(),ModifiedAt:info.ModTime()})
 }
 sort.Slice(result,func(i,j int)bool{return result[i].ModifiedAt.After(result[j].ModifiedAt)})
 return result,nil
}
func(s *Service)Delete(name string)error{
 if e:=s.ensureBackupDir();e!=nil{return e}
 if name==""||filepath.Base(name)!=name||(!strings.HasSuffix(name,".tar.gz")&&!strings.HasSuffix(name,".tar.gz.enc")){return fmt.Errorf("invalid backup name")}
 target:=filepath.Join(s.backupDir,name);info,e:=os.Lstat(target);if os.IsNotExist(e){return fmt.Errorf("backup not found")};if e!=nil{return e}
 if !info.Mode().IsRegular()||info.Mode()&os.ModeSymlink!=0{return fmt.Errorf("backup is not a regular file")}
 return os.Remove(target)
}
func Restore(archivePath,dbPath,dataDir string)error{key,err:=LoadEncryptionKey("");if err!=nil{return err};return RestoreWithKey(archivePath,dbPath,dataDir,key)}
func RestoreWithKey(archivePath,dbPath,dataDir string,key []byte)error{
 archivePath,e:=filepath.Abs(archivePath);if e!=nil{return e};dbPath,e=filepath.Abs(dbPath);if e!=nil{return e};dataDir,e=filepath.Abs(dataDir);if e!=nil{return e}
 dbName:=filepath.Base(dbPath);if filepath.Dir(dbPath)!=dataDir||dbName=="."||dbName==string(filepath.Separator){return fmt.Errorf("database must be directly inside data directory")}
 if e=os.MkdirAll(dataDir,0700);e!=nil{return e}
 info,e:=os.Lstat(dataDir);if e!=nil{return e};if !info.IsDir()||info.Mode()&os.ModeSymlink!=0||info.Mode().Perm()&0077!=0{return fmt.Errorf("data directory must be private (0700)")};owner,ok:=info.Sys().(*syscall.Stat_t);if !ok{return fmt.Errorf("cannot determine data directory owner")};ownerUID,ownerGID:=int(owner.Uid),int(owner.Gid)
 locks:=make([]*os.File,0,2)
 defer func(){for i:=len(locks)-1;i>=0;i--{_ = syscall.Flock(int(locks[i].Fd()),syscall.LOCK_UN);_ = locks[i].Close()}}()
 for _,lockName:=range []string{".manager.lock",".caddy.lock"}{
  lockPath:=filepath.Join(dataDir,lockName)
  if li,le:=os.Lstat(lockPath);le==nil&&li.Mode()&os.ModeSymlink!=0{return fmt.Errorf("lock path %s is a symlink",lockName)}else if le!=nil&&!os.IsNotExist(le){return le}
  lockFile,le:=os.OpenFile(lockPath,os.O_CREATE|os.O_RDWR,0600);if le!=nil{return le}
  if le=syscall.Flock(int(lockFile.Fd()),syscall.LOCK_EX|syscall.LOCK_NB);le!=nil{_ = lockFile.Close();return fmt.Errorf("service is running; stop naiveproxy-manager and naiveproxy-caddy before restore")}
  locks=append(locks,lockFile)
 }
 stage,e:=os.MkdirTemp(dataDir,".restore-stage-*");if e!=nil{return e};defer os.RemoveAll(stage)
 restoreArchive:=archivePath
 encrypted,e:=isEncryptedArchive(archivePath);if e!=nil{return e}
 if encrypted {
  if len(key)!=32{return fmt.Errorf("encrypted backup requires the separate backup key at /etc/naiveproxy/backup.key")}
  encryptedSource,e:=os.Open(archivePath);if e!=nil{return e}
  plainPath:=filepath.Join(stage,"decrypted.tar.gz")
  plain,e:=os.OpenFile(plainPath,os.O_CREATE|os.O_EXCL|os.O_WRONLY,0600);if e!=nil{_ = encryptedSource.Close();return e}
  decryptErr:=decryptArchive(plain,encryptedSource,key)
  sourceCloseErr:=encryptedSource.Close();if decryptErr==nil{decryptErr=sourceCloseErr}
  if decryptErr==nil{decryptErr=plain.Sync()}
  plainCloseErr:=plain.Close();if decryptErr==nil{decryptErr=plainCloseErr}
  if decryptErr!=nil{return decryptErr}
  restoreArchive=plainPath
 }
 if e=extractSafe(restoreArchive,stage,dbName);e!=nil{return e}
 if e=chownExtracted(stage,ownerUID,ownerGID);e!=nil{return fmt.Errorf("set restored ownership: %w",e)}
 var manifest Manifest
 raw,e:=os.ReadFile(filepath.Join(stage,"manifest.json"));if e!=nil{return fmt.Errorf("backup manifest missing: %w",e)}
 if e=json.Unmarshal(raw,&manifest);e!=nil{return fmt.Errorf("invalid backup manifest: %w",e)}
 if manifest.Version!=1||manifest.Database!=dbName{return fmt.Errorf("backup version or database name mismatch")}
 stagedDB:=filepath.Join(stage,dbName);masterKey,e:=os.ReadFile(stagedDB+".key");if e!=nil{return fmt.Errorf("backup master key missing: %w",e)};if len(masterKey)!=32{return fmt.Errorf("backup master key has invalid length")}
 if e=checkDatabase(stagedDB);e!=nil{return e}
 if _,dbErr:=os.Stat(dbPath);dbErr==nil{if _,keyErr:=os.Stat(dbPath+".key");keyErr==nil&&checkDatabase(dbPath)==nil&&len(key)==32{
  current,openErr:=sql.Open("sqlite3",dbPath+"?_foreign_keys=on&_journal_mode=WAL")
  if openErr==nil{if pingErr:=current.Ping();pingErr==nil{svc,newErr:=New(current,dbPath,dataDir);if newErr==nil{newErr=svc.SetEncryptionKey(key)};if newErr==nil{_,newErr=svc.CreateDefault(context.Background())};_ = current.Close();if newErr!=nil{return fmt.Errorf("create pre-restore backup: %w",newErr)}}else{_ = current.Close()}}
 }}
 names:=[]string{dbName,dbName+".key",dbName+"-wal",dbName+"-shm","certificates","traffic","caddy","caddy-home","caddy-data","caddy-config","sites","Caddyfile"}
 rollback,e:=os.MkdirTemp(dataDir,".restore-rollback-*");if e!=nil{return e};defer os.RemoveAll(rollback)
 oldMoved:=[]string{};newMoved:=[]string{}
 rollbackAll:=func(){for i:=len(newMoved)-1;i>=0;i--{_ = os.RemoveAll(filepath.Join(dataDir,newMoved[i]))};for i:=len(oldMoved)-1;i>=0;i--{_ = os.Rename(filepath.Join(rollback,oldMoved[i]),filepath.Join(dataDir,oldMoved[i]))}}
 for _,name:=range names{
  dest:=filepath.Join(dataDir,name);info,e:=os.Lstat(dest)
  if e==nil{if info.Mode()&os.ModeSymlink!=0{rollbackAll();return fmt.Errorf("refusing to replace symlink %s",name)};if e=os.Rename(dest,filepath.Join(rollback,name));e!=nil{rollbackAll();return e};oldMoved=append(oldMoved,name)
  }else if !os.IsNotExist(e){rollbackAll();return e}
 }
 for _,name:=range names{
  if name==dbName+"-wal"||name==dbName+"-shm"{continue}
  src:=filepath.Join(stage,name);if _,e:=os.Lstat(src);os.IsNotExist(e){continue}else if e!=nil{rollbackAll();return e}
  if e=os.Rename(src,filepath.Join(dataDir,name));e!=nil{rollbackAll();return e};newMoved=append(newMoved,name)
 }
 return nil
}
func extractSafe(archivePath,stage,dbName string)error{
 f,e:=os.Open(archivePath);if e!=nil{return e};defer f.Close()
 gz,e:=gzip.NewReader(f);if e!=nil{return fmt.Errorf("invalid gzip archive: %w",e)};defer gz.Close()
 tr:=tar.NewReader(gz);seen:=map[string]bool{};var total int64;count:=0
 for{
  h,e:=tr.Next();if e==io.EOF{break};if e!=nil{return e};count++;if count>maxArchiveEntries{return fmt.Errorf("backup contains too many entries")}
  name:=path.Clean(h.Name);if name=="."||path.IsAbs(name)||name==".."||strings.HasPrefix(name,"../")||strings.Contains(name,"\\"){return fmt.Errorf("unsafe archive path %q",h.Name)}
  if seen[name]{return fmt.Errorf("duplicate archive entry %q",name)};seen[name]=true
  top:=strings.Split(name,"/")[0];allowed:=top=="manifest.json"||top==dbName||top==dbName+".key"||top=="certificates"||top=="traffic"||top=="caddy"||top=="caddy-home"||top=="caddy-data"||top=="caddy-config"||top=="sites"||top=="Caddyfile"
  if !allowed{return fmt.Errorf("unexpected archive entry %q",name)}
  target:=filepath.Join(stage,filepath.FromSlash(name));rel,e:=filepath.Rel(stage,target);if e!=nil||rel==".."||strings.HasPrefix(rel,".."+string(filepath.Separator)){return fmt.Errorf("archive path escapes staging directory")}
  switch h.Typeflag{
  case tar.TypeDir:
   if h.Size!=0{return fmt.Errorf("directory entry has non-zero size: %q",name)}
   if e=os.MkdirAll(target,0700);e!=nil{return e}
  case tar.TypeReg,tar.TypeRegA:
   if h.Size<0||h.Size>maxArchiveBytes-total{return fmt.Errorf("backup exceeds maximum uncompressed size")}
   if e=os.MkdirAll(filepath.Dir(target),0700);e!=nil{return e}
   out,e:=os.OpenFile(target,os.O_CREATE|os.O_EXCL|os.O_WRONLY,0600);if e!=nil{return e}
   n,copyErr:=io.CopyN(out,tr,h.Size);closeErr:=out.Close();if copyErr!=nil{return copyErr};if closeErr!=nil{return closeErr};if n!=h.Size{return io.ErrUnexpectedEOF};total+=n
  default:return fmt.Errorf("unsupported archive entry type for %q",name)
  }
 }
 return nil
}
func addPathOrEmptyDir(tw *tar.Writer,source,name string)error{
 if _,e:=os.Lstat(source);os.IsNotExist(e){return writeDir(tw,name)}else if e!=nil{return e}
 return addPath(tw,source,name)
}
func addPath(tw *tar.Writer,source,name string)error{
 return filepath.WalkDir(source,func(current string,d os.DirEntry,walkErr error)error{
  if walkErr!=nil{return walkErr};info,e:=os.Lstat(current);if e!=nil{return e};if info.Mode()&os.ModeSymlink!=0{return fmt.Errorf("refusing symlink in backup: %s",current)}
  rel,e:=filepath.Rel(source,current);if e!=nil{return e};archiveName:=name;if rel!="."{archiveName=path.Join(name,filepath.ToSlash(rel))}
  if info.IsDir(){return writeDir(tw,archiveName)}
  if !info.Mode().IsRegular(){return fmt.Errorf("unsupported file type in backup: %s",current)}
  return addFile(tw,current,archiveName)
 })
}
func writeDir(tw *tar.Writer,name string)error{return tw.WriteHeader(&tar.Header{Name:name+"/",Mode:0700,Typeflag:tar.TypeDir,ModTime:time.Now().UTC()})}
func addFile(tw *tar.Writer,source,name string)error{
 fInfo,e:=os.Lstat(source);if e!=nil{return e};if fInfo.Mode()&os.ModeSymlink!=0||!fInfo.Mode().IsRegular(){return fmt.Errorf("backup source is not a regular file: %s",source)}
 f,e:=os.Open(source);if e!=nil{return e};defer f.Close();info,e:=f.Stat();if e!=nil{return e};if !info.Mode().IsRegular(){return fmt.Errorf("backup source is not a regular file: %s",source)}
 if e=tw.WriteHeader(&tar.Header{Name:name,Mode:0600,Size:info.Size(),Typeflag:tar.TypeReg,ModTime:info.ModTime()});e!=nil{return e}
 _,e=io.Copy(tw,f);return e
}
func writeBytes(tw *tar.Writer,name string,data []byte)error{
 if e:=tw.WriteHeader(&tar.Header{Name:name,Mode:0600,Size:int64(len(data)),Typeflag:tar.TypeReg,ModTime:time.Now().UTC()});e!=nil{return e}
 _,e:=tw.Write(data);return e
}
func checkDatabase(path string)error{
 db,e:=sql.Open("sqlite3",path);if e!=nil{return e};defer db.Close()
 var result string;if e=db.QueryRow("PRAGMA integrity_check").Scan(&result);e!=nil{return e};if result!="ok"{return fmt.Errorf("SQLite integrity check failed: %s",result)};return nil
}

func chownExtracted(root string,uid,gid int)error{
 entries,e:=os.ReadDir(root);if e!=nil{return e}
 for _,entry:=range entries{
  current:=filepath.Join(root,entry.Name())
  e=filepath.WalkDir(current,func(name string,d os.DirEntry,walkErr error)error{
   if walkErr!=nil{return walkErr}
   info,e:=os.Lstat(name);if e!=nil{return e}
   if info.Mode()&os.ModeSymlink!=0{return fmt.Errorf("refusing symlink while setting restored ownership: %s",name)}
   stat,ok:=info.Sys().(*syscall.Stat_t);if !ok{return fmt.Errorf("cannot determine owner for %s",name)}
   if int(stat.Uid)==uid&&int(stat.Gid)==gid{return nil}
   return os.Chown(name,uid,gid)
  })
  if e!=nil{return e}
 }
 return nil
}

func chownToDataDirOwner(path,dataDir string)error{
 dirInfo,err:=os.Stat(dataDir);if err!=nil{return err}
 dirStat,ok:=dirInfo.Sys().(*syscall.Stat_t);if !ok{return fmt.Errorf("cannot determine data directory owner")}
 fileInfo,err:=os.Stat(path);if err!=nil{return err}
 fileStat,ok:=fileInfo.Sys().(*syscall.Stat_t);if !ok{return fmt.Errorf("cannot determine backup owner")}
 if fileStat.Uid==dirStat.Uid&&fileStat.Gid==dirStat.Gid{return nil}
 return os.Chown(path,int(dirStat.Uid),int(dirStat.Gid))
}
