package app

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"

	_ "github.com/mattn/go-sqlite3"
	"github.com/get-rked/NaiveProxy/internal/database"
	"github.com/get-rked/NaiveProxy/internal/domains"
	"github.com/get-rked/NaiveProxy/internal/secretstore"
	"github.com/get-rked/NaiveProxy/internal/tlsmanager"\n\t"github.com/get-rked/NaiveProxy/internal/traffic"
	"github.com/get-rked/NaiveProxy/internal/users"
)

type App struct {
	db *sql.DB
	Users *users.Service
	Domains *domains.Service
	TLS *tlsmanager.Service\n\tTraffic *traffic.Collector
}

func Open(path string) (*App,error) {
	if path=="" { return nil,fmt.Errorf("путь к базе не задан") }
	dir:=filepath.Clean(filepath.Dir(path))
	if dir=="." || dir==string(filepath.Separator) {
		return nil,fmt.Errorf("база должна находиться в отдельном приватном каталоге, например ./data/manager.db")
	}
	if err:=os.MkdirAll(dir,0700);err!=nil{return nil,fmt.Errorf("создать каталог данных: %w",err)}
	info,err:=os.Stat(dir)
	if err!=nil{return nil,fmt.Errorf("проверить каталог данных: %w",err)}
	if !info.IsDir() || info.Mode().Perm()&0077!=0 {
		return nil,fmt.Errorf("каталог данных должен быть закрытым от группы и остальных (права 0700)")
	}
	if info,err:=os.Lstat(path);err==nil && (!info.Mode().IsRegular() || info.Mode()&os.ModeSymlink!=0) {
		return nil,fmt.Errorf("файл базы должен быть обычным файлом, не ссылкой")
	} else if err!=nil && !os.IsNotExist(err) {
		return nil,fmt.Errorf("проверить файл базы: %w",err)
	}
	db,err:=sql.Open("sqlite3",path+"?_foreign_keys=on&_journal_mode=WAL&_busy_timeout=5000")
	if err!=nil{return nil,fmt.Errorf("открыть SQLite: %w",err)}
	db.SetMaxOpenConns(1)
	if err:=db.Ping();err!=nil{db.Close();return nil,fmt.Errorf("проверить SQLite: %w",err)}
	if err:=os.Chmod(path,0600);err!=nil{db.Close();return nil,fmt.Errorf("защитить файл базы: %w",err)}
	if err:=database.Migrate(db);err!=nil{db.Close();return nil,err}
	secrets,err:=secretstore.Open(path+".key");if err!=nil{db.Close();return nil,err}
	tlsSvc,err:=tlsmanager.New(db,filepath.Join(dir,"certificates"));if err!=nil{db.Close();return nil,err}
	trafficSvc,err:=traffic.New(db,filepath.Join(dir,"traffic","events.jsonl"));if err!=nil{db.Close();return nil,err}\n\treturn &App{db:db,Users:users.New(db,secrets),Domains:domains.New(db,nil),TLS:tlsSvc,Traffic:trafficSvc},nil
}

func(a *App)Close()error{return a.db.Close()}
