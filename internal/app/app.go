package app

import(
 "database/sql"
 "fmt"
 "os"
 "path/filepath"
 "syscall"
 "path/filepath"
 _ "github.com/mattn/go-sqlite3"
 "github.com/get-rked/NaiveProxy/internal/caddy"
 "github.com/get-rked/NaiveProxy/internal/backup"
 "github.com/get-rked/NaiveProxy/internal/database"
 "github.com/get-rked/NaiveProxy/internal/domains"
 "github.com/get-rked/NaiveProxy/internal/secretstore"
 "github.com/get-rked/NaiveProxy/internal/tlsmanager"
 "github.com/get-rked/NaiveProxy/internal/traffic"
 "github.com/get-rked/NaiveProxy/internal/users"
)
type App struct{
 db *sql.DB
 Users *users.Service
 Domains *domains.Service
 TLS *tlsmanager.Service
 Traffic *traffic.Collector
 Caddy *caddy.Manager
 Backups *backup.Service
}
func Open(path string)(*App,error){return open(path,false)}
func OpenLocked(path string)(*App,error){return open(path,true)}
func open(path string,exclusive bool)(*App,error){
 if path==""{return nil,fmt.Errorf("путь к базе не задан")}
 absolute,err:=filepath.Abs(path);if err!=nil{return nil,err};path=absolute
 dir:=filepath.Clean(filepath.Dir(path));if dir==string(filepath.Separator){return nil,fmt.Errorf("база должна находиться в отдельном приватном каталоге")}
 if err=os.MkdirAll(dir,0700);err!=nil{return nil,fmt.Errorf("создать каталог данных: %w",err)}
 info,err:=os.Lstat(dir);if err!=nil{return nil,fmt.Errorf("проверить каталог данных: %w",err)}
 if !info.IsDir()||info.Mode()&os.ModeSymlink!=0||info.Mode().Perm()&0077!=0{return nil,fmt.Errorf("каталог данных должен быть обычным каталогом с правами 0700")}
 if info,err:=os.Lstat(path);err==nil&&(!info.Mode().IsRegular()||info.Mode()&os.ModeSymlink!=0){return nil,fmt.Errorf("файл базы должен быть обычным файлом")}else if err!=nil&&!os.IsNotExist(err){return nil,err}
 db,err:=sql.Open("sqlite3",path+"?_foreign_keys=on&_journal_mode=WAL&_busy_timeout=5000");if err!=nil{return nil,err}
 db.SetMaxOpenConns(1);if err=db.Ping();err!=nil{db.Close();return nil,err}
 if err=os.Chmod(path,0600);err!=nil{db.Close();return nil,err}
 if err=database.Migrate(db);err!=nil{db.Close();return nil,err}
 secrets,err:=secretstore.Open(path+".key");if err!=nil{db.Close();return nil,err}
 tlsSvc,err:=tlsmanager.New(db,filepath.Join(dir,"certificates"));if err!=nil{db.Close();return nil,err}
 trafficPath:=filepath.Join(dir,"traffic","events.jsonl")
 trafficSvc,err:=traffic.New(db,trafficPath);if err!=nil{db.Close();return nil,err}
 userSvc:=users.New(db,secrets);domainSvc:=domains.New(db,nil)
 caddySvc:=&caddy.Manager{Users:userSvc,Domains:domainSvc,TLS:tlsSvc,Runtime:caddy.Runtime{Binary:"caddy"},ConfigPath:filepath.Join(dir,"Caddyfile"),Port:443,AdminPort:2019,TrafficLogPath:trafficPath}
 backupSvc,err:=backup.New(db,path,dir);if err!=nil{db.Close();if lock!=nil{_ = syscall.Flock(int(lock.Fd()),syscall.LOCK_UN);_ = lock.Close()};return nil,err}
 return &App{db:db,lock:lock,Users:userSvc,Domains:domainSvc,TLS:tlsSvc,Traffic:trafficSvc,Caddy:caddySvc,Backups:backupSvc},nil
}
func(a *App)Close()error{
 var dbErr error;if a.db!=nil{dbErr=a.db.Close()}
 if a.lock!=nil{_ = syscall.Flock(int(a.lock.Fd()),syscall.LOCK_UN);if e:=a.lock.Close();dbErr==nil{dbErr=e};a.lock=nil}
 return dbErr
}
