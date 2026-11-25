package app
import("database/sql";"fmt";"os";"path/filepath";_ "github.com/mattn/go-sqlite3";"github.com/get-rked/NaiveProxy/internal/database";"github.com/get-rked/NaiveProxy/internal/secretstore";"github.com/get-rked/NaiveProxy/internal/users")
type App struct{db *sql.DB;Users *users.Service}
func Open(path string)(*App,error){if path==""{return nil,fmt.Errorf("путь к базе не задан")};dir:=filepath.Dir(path);if e:=os.MkdirAll(dir,0700);e!=nil{return nil,e};if e:=os.Chmod(dir,0700);e!=nil{return nil,e};db,e:=sql.Open("sqlite3",path+"?_foreign_keys=on&_journal_mode=WAL&_busy_timeout=5000");if e!=nil{return nil,e};db.SetMaxOpenConns(1);if e:=db.Ping();e!=nil{db.Close();return nil,e};if e:=database.Migrate(db);e!=nil{db.Close();return nil,e};sec,e:=secretstore.Open(path+".key");if e!=nil{db.Close();return nil,e};return &App{db,users.New(db,sec)},nil}
func(a *App)Close()error{return a.db.Close()}
