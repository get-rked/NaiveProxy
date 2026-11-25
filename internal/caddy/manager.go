package caddy

import(
 "context"
 "strconv"
 "strings"
 "fmt"
 "os"
 "path/filepath"
 "time"
 "sync"
 "github.com/get-rked/NaiveProxy/internal/domains"
 "github.com/get-rked/NaiveProxy/internal/tlsmanager"
 "github.com/get-rked/NaiveProxy/internal/users"
 "github.com/get-rked/NaiveProxy/internal/upstreams"
)

type RuntimeController interface{Validate(context.Context,string)error;Reload(context.Context,string)error}
type RuntimeHealthChecker interface{HealthCheck(context.Context)error}
type Manager struct{Users *users.Service;Domains *domains.Service;TLS *tlsmanager.Service;Runtime RuntimeController;ConfigPath string;Port int;AdminPort int;TrafficLogPath string;PanelDomain string;Upstreams *upstreams.Service;applyMu sync.Mutex}

func(m *Manager)Render()(string,error){
 if m.Users==nil||m.Domains==nil{return "",fmt.Errorf("Caddy manager: users и domains обязательны")}
 if m.Port<1||m.Port>65535||m.AdminPort<1||m.AdminPort>65535||m.Port==m.AdminPort{return "",fmt.Errorf("Caddy manager: некорректные порты")}
 profiles,err:=m.Domains.List();if err!=nil{return "",err}
 creds,err:=m.Users.Credentials();if err!=nil{return "",err}
 var content string
 if len(profiles)==0 {
  content,err=RenderAdminOnlyWithPanel(m.AdminPort,m.PanelDomain)
 } else {
  if len(creds)==0{creds=[]users.Credential{{Username:"np-disabled",Password:"disabled-proxy-account-never-valid",TrafficLimitBytes:1,TrafficUsedBytes:1}}}
  configs:=make([]Config,0,len(profiles))
  for _,p:=range profiles{
   if p.Status!="ready"{continue}
   cfg:=Config{Domain:p.Hostname,ProbeDomain:p.ProbeDomain,PanelDomain:m.PanelDomain,Port:m.Port,AdminPort:m.AdminPort,TrafficLogPath:m.TrafficLogPath}
   if m.TrafficLogPath!=""{dataDir:=filepath.Dir(filepath.Dir(m.TrafficLogPath));cfg.ProxySiteDir=filepath.Join(dataDir,"sites","site-one");cfg.ProbeSiteDir=filepath.Join(dataDir,"sites","site-two")}
   for _,u:=range creds{cfg.Users=append(cfg.Users,Credential{ID:u.ID,Username:u.Username,Password:u.Password,TrafficLimitBytes:u.TrafficLimitBytes,TrafficUsedBytes:u.TrafficUsedBytes})}
   if m.TLS!=nil{cert,key,e:=m.TLS.PathsForDomain(p.ID);if e==nil{cfg.TLSCertPath=cert;cfg.TLSKeyPath=key}else if e!=tlsmanager.ErrNoAssignedCertificate{return "",e}}
   configs=append(configs,cfg)
  }
  if len(configs)==0{content,err=RenderAdminOnlyWithPanel(m.AdminPort,m.PanelDomain)}else{content,err=RenderAll(configs)}
 }
 if err!=nil{return "",err}
 if m.Upstreams!=nil{
  items,e:=m.Upstreams.List();if e!=nil{return "",e}
  routes:=make([]PublicUpstreamRoute,0,len(items));reserved:=[]string{m.PanelDomain}
  for _,p:=range profiles{reserved=append(reserved,p.Hostname,p.ProbeDomain)}
  for _,item:=range items{routes=append(routes,PublicUpstreamRoute{Hostname:item.Hostname,Port:item.Port})}
  content,err=AppendPublicUpstreamRoutes(content,routes,reserved);if err!=nil{return "",err}
 }
 return content,nil
}
func(m *Manager)ConfigPreview()(string,error){
 content,err:=m.Render();if err!=nil{return "",err}
 if m.Users!=nil{creds,e:=m.Users.Credentials();if e!=nil{return "",e};for _,c:=range creds{content=strings.ReplaceAll(content,strconv.Quote(c.Password),strconv.Quote("********"))}}
 return content,nil
}
func(m *Manager)writeTemp(content string)(string,error){
 dir:=filepath.Dir(m.ConfigPath);if err:=os.MkdirAll(dir,0700);err!=nil{return "",err}
 if err:=os.Chmod(dir,0700);err!=nil{return "",err}
 info,err:=os.Lstat(dir);if err!=nil{return "",err};if !info.IsDir()||info.Mode()&os.ModeSymlink!=0||info.Mode().Perm()&0077!=0{return "",fmt.Errorf("каталог Caddyfile должен быть обычным каталогом с правами 0700")}
 f,err:=os.CreateTemp(dir,".Caddyfile-*");if err!=nil{return "",err};path:=f.Name()
 if err=f.Chmod(0600);err!=nil{f.Close();os.Remove(path);return "",err}
 if _,err=f.WriteString(content);err!=nil{f.Close();os.Remove(path);return "",err}
 if err=f.Sync();err!=nil{f.Close();os.Remove(path);return "",err}
 if err=f.Close();err!=nil{os.Remove(path);return "",err}
 return path,nil
}
func(m *Manager)Validate(ctx context.Context)error{
 if m.ConfigPath==""||!filepath.IsAbs(m.ConfigPath){return fmt.Errorf("путь Caddyfile должен быть абсолютным")}
 if m.Runtime==nil{return fmt.Errorf("Caddy runtime не настроен")}
 content,err:=m.Render();if err!=nil{return err}
 if existing,e:=os.ReadFile(m.ConfigPath);e==nil&&string(existing)==content{return nil}else if e!=nil&&!os.IsNotExist(e){return e}
 tmp,err:=m.writeTemp(content);if err!=nil{return err};defer os.Remove(tmp)
 return m.Runtime.Validate(ctx,tmp)
}
func(m *Manager)Prepare(ctx context.Context)(string,error){
 if m.ConfigPath==""||!filepath.IsAbs(m.ConfigPath){return "",fmt.Errorf("путь Caddyfile должен быть абсолютным")}
 if m.Runtime==nil{return "",fmt.Errorf("Caddy runtime не настроен")}
 content,err:=m.Render();if err!=nil{return "",err}
 tmp,err:=m.writeTemp(content);if err!=nil{return "",err};defer os.Remove(tmp)
 if err=m.Runtime.Validate(ctx,tmp);err!=nil{return "",fmt.Errorf("Caddyfile не прошёл проверку: %w",err)}
 if info,e:=os.Lstat(m.ConfigPath);e==nil&&(info.Mode()&os.ModeSymlink!=0||!info.Mode().IsRegular()){return "",fmt.Errorf("Caddyfile должен быть обычным файлом")}else if e!=nil&&!os.IsNotExist(e){return "",e}
 if err=os.Rename(tmp,m.ConfigPath);err!=nil{return "",err}
 if err=os.Chmod(m.ConfigPath,0600);err!=nil{return "",err}
 return m.ConfigPath,nil
}
func(m *Manager)Apply(ctx context.Context)error{
 m.applyMu.Lock()
 defer m.applyMu.Unlock()
 if m.ConfigPath==""||!filepath.IsAbs(m.ConfigPath){return fmt.Errorf("путь Caddyfile должен быть абсолютным")}
 if m.Runtime==nil{return fmt.Errorf("Caddy runtime не настроен")}
 content,err:=m.Render();if err!=nil{return err}
 if info,e:=os.Lstat(m.ConfigPath);e==nil&&(info.Mode()&os.ModeSymlink!=0||!info.Mode().IsRegular()){return fmt.Errorf("Caddyfile должен быть обычным файлом")}else if e!=nil&&!os.IsNotExist(e){return e}
 previous,readErr:=os.ReadFile(m.ConfigPath);hadPrevious:=readErr==nil
 if readErr!=nil&&!os.IsNotExist(readErr){return readErr}
 if hadPrevious&&string(previous)==content {
  if checker,ok:=m.Runtime.(RuntimeHealthChecker);ok {
   if err:=checker.HealthCheck(ctx);err==nil{return nil}
  }
 }
 tmp,err:=m.writeTemp(content);if err!=nil{return err};defer os.Remove(tmp)
 if err=m.Runtime.Validate(ctx,tmp);err!=nil {
  lockdownErr:=m.applyFailClosed(previous,hadPrevious)
  if lockdownErr!=nil{return fmt.Errorf("Caddyfile не прошёл проверку: %v; аварийное отключение proxy также не удалось: %w",err,lockdownErr)}
  return fmt.Errorf("Caddyfile не прошёл проверку; proxy переведён в fail-closed режим до успешной синхронизации: %w",err)
 }
 if err=os.Rename(tmp,m.ConfigPath);err!=nil{return fmt.Errorf("атомарная замена Caddyfile: %w",err)}
 applyCtx,cancel:=context.WithTimeout(ctx,30*time.Second)
 applyErr:=m.Runtime.Reload(applyCtx,m.ConfigPath)
 if applyErr==nil {if checker,ok:=m.Runtime.(RuntimeHealthChecker);ok{applyErr=checker.HealthCheck(applyCtx)}}
 cancel()
 if applyErr==nil{return nil}
 lockdownErr:=m.applyFailClosed(previous,hadPrevious)
 if lockdownErr!=nil{return fmt.Errorf("применение конфигурации не прошло health-check/reload: %v; аварийное отключение proxy не удалось: %w",applyErr,lockdownErr)}
 return fmt.Errorf("применение конфигурации не прошло health-check/reload; proxy переведён в fail-closed режим до успешной синхронизации: %w",applyErr)
}
func(m *Manager)applyFailClosed(previous []byte,hadPrevious bool)error{
 content,err:=RenderAdminOnlyWithPanel(m.AdminPort,m.PanelDomain);if err!=nil{return err}
 tmp,err:=m.writeTemp(content);if err!=nil{return err};defer os.Remove(tmp)
 ctx,cancel:=context.WithTimeout(context.Background(),30*time.Second)
 defer cancel()
 if err=m.Runtime.Validate(ctx,tmp);err!=nil{return fmt.Errorf("validate fail-closed config: %w",err)}
 if err=os.Rename(tmp,m.ConfigPath);err!=nil{return fmt.Errorf("install fail-closed config: %w",err)}
 err=m.Runtime.Reload(ctx,m.ConfigPath)
 if err==nil {if checker,ok:=m.Runtime.(RuntimeHealthChecker);ok{err=checker.HealthCheck(ctx)}}
 if err==nil{return nil}
 if hadPrevious {
  rollback,createErr:=os.CreateTemp(filepath.Dir(m.ConfigPath),".Caddyfile-rollback-*")
  if createErr!=nil{return fmt.Errorf("fail-closed reload failed (%v); create rollback file: %w",err,createErr)}
  rollbackPath:=rollback.Name()
  rollbackErr:=rollback.Chmod(0600)
  if rollbackErr==nil{_,rollbackErr=rollback.Write(previous)}
  if rollbackErr==nil{rollbackErr=rollback.Sync()}
  closeErr:=rollback.Close();if rollbackErr==nil{rollbackErr=closeErr}
  if rollbackErr==nil{rollbackErr=os.Rename(rollbackPath,m.ConfigPath)}
  if rollbackErr!=nil{_ = os.Remove(rollbackPath);return fmt.Errorf("fail-closed reload failed (%v); restore previous Caddyfile: %w",err,rollbackErr)}
  rollbackCtx,rollbackCancel:=context.WithTimeout(context.Background(),10*time.Second)
  rollbackErr=m.Runtime.Reload(rollbackCtx,m.ConfigPath)
  if rollbackErr==nil {if checker,ok:=m.Runtime.(RuntimeHealthChecker);ok{rollbackErr=checker.HealthCheck(rollbackCtx)}}
  rollbackCancel()
  if rollbackErr!=nil{return fmt.Errorf("fail-closed reload failed (%v); previous Caddyfile restored but runtime rollback failed: %w",err,rollbackErr)}
  return fmt.Errorf("fail-closed reload failed (%v); previous runtime config restored",err)
 }
 if removeErr:=os.Remove(m.ConfigPath);removeErr!=nil&&!os.IsNotExist(removeErr){return fmt.Errorf("fail-closed reload failed (%v); remove unusable Caddyfile: %w",err,removeErr)}
 return fmt.Errorf("fail-closed reload failed and no previous Caddyfile existed: %w",err)
}
func(m *Manager)Reload(ctx context.Context)error{return m.Apply(ctx)}

func(m *Manager)HealthCheck(ctx context.Context)error{
 if m.Runtime==nil{return fmt.Errorf("Caddy runtime не настроен")}
 checker,ok:=m.Runtime.(RuntimeHealthChecker)
 if !ok{return fmt.Errorf("Caddy runtime не поддерживает health-check")}
 return checker.HealthCheck(ctx)
}
