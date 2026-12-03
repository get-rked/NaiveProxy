package app

import (
 "database/sql"
 "fmt"
 "context"
 "crypto/rand"
 "encoding/hex"
 "encoding/json"
 "net"
 "time"
 "sync"
 "strings"
 "os"
 "path/filepath"
 "syscall"

 _ "github.com/mattn/go-sqlite3"
 "github.com/get-rked/NaiveProxy/internal/backup"
 "github.com/get-rked/NaiveProxy/internal/legacyconfig"
 "github.com/get-rked/NaiveProxy/internal/caddy"
 "github.com/get-rked/NaiveProxy/internal/database"
 "github.com/get-rked/NaiveProxy/internal/domains"
 "github.com/get-rked/NaiveProxy/internal/secretstore"
 "github.com/get-rked/NaiveProxy/internal/tlsmanager"
 "github.com/get-rked/NaiveProxy/internal/traffic"
 "github.com/get-rked/NaiveProxy/internal/users"
 "github.com/get-rked/NaiveProxy/internal/upstreams"
)

type App struct {
 MutationMu sync.Mutex
 db *sql.DB
 lock *os.File
 Users *users.Service
 Domains *domains.Service
 TLS *tlsmanager.Service
 Traffic *traffic.Collector
 Caddy *caddy.Manager
 Backups *backup.Service
 Upstreams *upstreams.Service
 LegacySettings *legacyconfig.Settings
}

func Open(path string)(*App,error){return open(path,false)}
func OpenLocked(path string)(*App,error){return open(path,true)}

func open(path string,exclusive bool)(result *App,retErr error){
 if path==""{return nil,fmt.Errorf("путь к базе не задан")}
 absPath,err:=filepath.Abs(path);if err!=nil{return nil,err};path=absPath
 dir:=filepath.Clean(filepath.Dir(path))
 if dir==string(filepath.Separator){return nil,fmt.Errorf("база должна находиться в отдельном приватном каталоге")}
 if err=os.MkdirAll(dir,0700);err!=nil{return nil,fmt.Errorf("создать каталог данных: %w",err)}
 info,err:=os.Lstat(dir);if err!=nil{return nil,fmt.Errorf("проверить каталог данных: %w",err)}
 perm:=info.Mode().Perm()
 groupPerm:=perm&0070
 if !info.IsDir()||info.Mode()&os.ModeSymlink!=0||perm&0007!=0||perm&0020!=0||(groupPerm!=0&&groupPerm!=0050){return nil,fmt.Errorf("каталог данных должен иметь права 0700 или 0750 без доступа для остальных")}
 if info,err:=os.Lstat(path);err==nil&&(!info.Mode().IsRegular()||info.Mode()&os.ModeSymlink!=0){return nil,fmt.Errorf("файл базы должен быть обычным файлом")}else if err!=nil&&!os.IsNotExist(err){return nil,err}

 var lock *os.File
 defer func(){if retErr!=nil&&lock!=nil{_ = syscall.Flock(int(lock.Fd()),syscall.LOCK_UN);_ = lock.Close()}}()
 if exclusive{
  lockPath:=filepath.Join(dir,".manager.lock")
  if li,e:=os.Lstat(lockPath);e==nil&&li.Mode()&os.ModeSymlink!=0{return nil,fmt.Errorf("путь блокировки является символической ссылкой")}else if e!=nil&&!os.IsNotExist(e){return nil,e}
  var lockErr error
  lock,lockErr=os.OpenFile(lockPath,os.O_CREATE|os.O_RDWR,0600);if lockErr!=nil{return nil,lockErr}
  if lockErr=syscall.Flock(int(lock.Fd()),syscall.LOCK_EX|syscall.LOCK_NB);lockErr!=nil{_ = lock.Close();lock=nil;return nil,fmt.Errorf("другой процесс менеджера уже запущен")}
 }

 db,err:=sql.Open("sqlite3",path+"?_foreign_keys=on&_journal_mode=WAL&_busy_timeout=5000")
 if err!=nil{return nil,fmt.Errorf("открыть SQLite: %w",err)}
 db.SetMaxOpenConns(1)
 if err=db.Ping();err!=nil{_ = db.Close();return nil,fmt.Errorf("проверить SQLite: %w",err)}
 if err=os.Chmod(path,0600);err!=nil{_ = db.Close();return nil,err}
 if err=database.Migrate(db);err!=nil{_ = db.Close();return nil,err}
 secrets,err:=secretstore.Open(path+".key");if err!=nil{_ = db.Close();return nil,err}
 tlsSvc,err:=tlsmanager.New(db,filepath.Join(dir,"certificates"));if err!=nil{_ = db.Close();return nil,err}
 trafficPath:=envOr("NAIVEPROXY_TRAFFIC_LOG_PATH",filepath.Join(dir,"traffic","events.jsonl"))
 trafficSvc,err:=traffic.New(db,trafficPath);if err!=nil{_ = db.Close();return nil,err}
 userSvc:=users.New(db,secrets)
 domainSvc:=domains.New(db,nil)
 upstreamSvc:=upstreams.New(db,nil)
 legacySettings,err:=legacyconfig.Load(db);if err!=nil{_ = db.Close();return nil,err}
 caddyPort:=443; if legacySettings!=nil && legacySettings.Server.ListenPort>0 { caddyPort=legacySettings.Server.ListenPort }
 caddyBin:=envOr("NAIVEPROXY_CADDY_BIN","caddy")
 caddyConfig:=envOr("NAIVEPROXY_CADDY_CONFIG",filepath.Join(dir,"Caddyfile"))
 caddyAdmin:=envOr("NAIVEPROXY_CADDY_ADMIN_ENDPOINT","http://127.0.0.1:2019/config/")
 panelBasePath:=strings.TrimSpace(os.Getenv("NAIVEPROXY_PANEL_BASE_PATH"))
 if path:=strings.TrimSpace(os.Getenv("NAIVEPROXY_PANEL_BASE_PATH_FILE"));path!="" {
  raw,readErr:=os.ReadFile(path);if readErr!=nil{_ = db.Close();return nil,fmt.Errorf("read panel BasePath file: %w",readErr)}
  panelBasePath=strings.TrimSpace(string(raw))
  if panelBasePath!=""&&!strings.HasPrefix(panelBasePath,"/"){panelBasePath="/"+panelBasePath}
 }
 caddySvc:=&caddy.Manager{Users:userSvc,Domains:domainSvc,TLS:tlsSvc,Runtime:caddy.Runtime{Binary:caddyBin,AdminEndpoint:caddyAdmin},ConfigPath:caddyConfig,Port:caddyPort,AdminPort:2019,TrafficLogPath:trafficPath,PanelBasePath:panelBasePath,Upstreams:upstreamSvc,LegacySettings:legacySettings}
 backupSvc,err:=backup.New(db,path,dir);if err!=nil{_ = db.Close();return nil,err}
 backupKey,err:=backup.LoadEncryptionKey(os.Getenv("NAIVEPROXY_BACKUP_KEY_FILE"));if err!=nil{_ = db.Close();return nil,fmt.Errorf("load backup encryption key: %w",err)}
 if len(backupKey)==32{if err=backupSvc.SetEncryptionKey(backupKey);err!=nil{_ = db.Close();return nil,err}}
 result=&App{db:db,lock:lock,Users:userSvc,Domains:domainSvc,TLS:tlsSvc,Traffic:trafficSvc,Caddy:caddySvc,Backups:backupSvc,Upstreams:upstreamSvc,LegacySettings:legacySettings}
 lock=nil
 return result,nil
}

func(a *App)Close()error{
 var result error
 if a.db!=nil{result=a.db.Close();a.db=nil}
 if a.lock!=nil{_ = syscall.Flock(int(a.lock.Fd()),syscall.LOCK_UN);if err:=a.lock.Close();result==nil{result=err};a.lock=nil}
 return result
}


// ImportLegacy migrates installer settings, the primary domain and proxy credentials atomically.
func (a *App) ImportLegacy(settings legacyconfig.Settings, legacyUsers []legacyconfig.User) error {
 if a == nil || a.db == nil || a.Users == nil || a.Domains == nil {
  return fmt.Errorf("application database is unavailable")
 }
 if err := settings.Validate(); err != nil { return err }
 if len(legacyUsers) == 0 { return fmt.Errorf("legacy users file is empty; refusing to import an installation without proxy users") }

 var existingUsers int
 if err := a.db.QueryRow("SELECT COUNT(*) FROM users").Scan(&existingUsers); err != nil { return err }
 if existingUsers > 0 {
  if a.LegacySettings != nil && existingUsers == len(legacyUsers) {
   rows, err := a.db.Query("SELECT username FROM users")
   if err != nil { return err }
   found := map[string]bool{}
   for rows.Next() {
    var name string
    if err := rows.Scan(&name); err != nil { rows.Close(); return err }
    found[strings.ToLower(name)] = true
   }
   if err := rows.Err(); err != nil { rows.Close(); return err }
   rows.Close()
   same := true
   for _, user := range legacyUsers {
    if !found[strings.ToLower(user.Username)] { same = false; break }
   }
   if same {
    var domainCount int
    if err := a.db.QueryRow("SELECT COUNT(*) FROM domain_profiles WHERE hostname=? COLLATE NOCASE", settings.Server.Domain).Scan(&domainCount); err != nil { return err }
    if domainCount == 1 { return nil }
   }
  }
  return fmt.Errorf("legacy import requires an empty users table unless this exact migration is already complete")
 }

 ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
 defer cancel()
 resolved, err := net.DefaultResolver.LookupIP(ctx, "ip", settings.Server.Domain)
 if err != nil { return fmt.Errorf("resolve legacy proxy domain: %w", err) }
 expected := make([]string, 0, len(resolved))
 seen := map[string]bool{}
 for _, ip := range resolved {
  if ip == nil { continue }
  value := ip.String()
  if !seen[value] { seen[value] = true; expected = append(expected, value) }
 }
 if len(expected) == 0 { return fmt.Errorf("legacy proxy domain has no usable A/AAAA records") }
 carrier := "https"
 if settings.Server.HTTP3 { carrier = "both" }
 profile, err := a.Domains.ValidateWithCarrier(ctx, settings.Server.Domain, settings.Privacy.ProbeSecret, expected, carrier)
 if err != nil { return fmt.Errorf("validate legacy domain profile: %w", err) }
 idBytes := make([]byte, 16)
 if _, err := rand.Read(idBytes); err != nil { return err }
 profile.ID = hex.EncodeToString(idBytes)
 now := time.Now().UTC().Format(time.RFC3339Nano)
 profile.CreatedAt, profile.UpdatedAt = now, now
 expectedJSON, _ := json.Marshal(profile.ExpectedIPs)
 resolvedJSON, _ := json.Marshal(profile.ResolvedIPs)
 probeJSON, _ := json.Marshal(profile.ProbeResolvedIPs)

 tx, err := a.db.Begin()
 if err != nil { return err }
 defer tx.Rollback()
 if err = legacyconfig.SaveTx(tx, settings); err != nil { return err }
 if err = a.Users.ImportLegacyTx(tx, legacyUsers); err != nil { return err }
 if _, err = tx.Exec(`INSERT INTO domain_profiles
  (id,hostname,probe_domain,carrier_mode,expected_ips,resolved_ips,probe_resolved_ips,status,created_at,updated_at)
  VALUES(?,?,?,?,?,?,?,'ready',?,?)`, profile.ID, profile.Hostname, profile.ProbeDomain,
  profile.CarrierMode, string(expectedJSON), string(resolvedJSON), string(probeJSON), now, now); err != nil {
  return fmt.Errorf("import legacy domain profile: %w", err)
 }
 for _, name := range []string{profile.Hostname, profile.ProbeDomain} {
  if _, err = tx.Exec("INSERT INTO domain_names(name,profile_id) VALUES(?,?)", name, profile.ID); err != nil {
   return fmt.Errorf("import legacy domain name %q: %w", name, err)
  }
 }
 if err = tx.Commit(); err != nil { return err }
 a.LegacySettings = &settings
 if a.Caddy != nil {
  a.Caddy.LegacySettings = &settings
  a.Caddy.Port = settings.Server.ListenPort
 }
 return nil
}

func envOr(name, fallback string) string {
 if value := strings.TrimSpace(os.Getenv(name)); value != "" { return value }
 return fallback
}
