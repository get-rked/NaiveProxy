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
 "github.com/get-rked/NaiveProxy/internal/legacyconfig"
 "github.com/get-rked/NaiveProxy/internal/tlsmanager"
 "github.com/get-rked/NaiveProxy/internal/users"
 "github.com/get-rked/NaiveProxy/internal/upstreams"
)

type RuntimeController interface{Validate(context.Context,string)error;Reload(context.Context,string)error}
type RuntimeHealthChecker interface{HealthCheck(context.Context)error}
type RuntimeStopper interface{Stop(context.Context)error}
type Manager struct{Users *users.Service;Domains *domains.Service;TLS *tlsmanager.Service;Runtime RuntimeController;ConfigPath string;Port int;AdminPort int;TrafficLogPath string;PanelBasePath string;Upstreams *upstreams.Service;LegacySettings *legacyconfig.Settings;applyMu sync.Mutex}

func(m *Manager)Render()(string,error){
 if m.Users==nil||m.Domains==nil{return "",fmt.Errorf("Caddy manager: users и domains обязательны")}
 if m.Port<1||m.Port>65535||m.AdminPort<1||m.AdminPort>65535||m.Port==m.AdminPort{return "",fmt.Errorf("Caddy manager: некорректные порты")}
 profiles,err:=m.Domains.List();if err!=nil{return "",err}
 creds,err:=m.Users.Credentials();if err!=nil{return "",err}
 var content string
 if len(profiles)==0 {
  content,err=RenderAdminOnlyWithPanel(m.AdminPort,m.PanelBasePath)
 } else {
  if len(creds)==0{creds=[]users.Credential{{Username:"np-disabled",Password:"disabled-proxy-account-never-valid",TrafficLimitBytes:1,TrafficUsedBytes:1}}}
  configs:=make([]Config,0,len(profiles))
  for _,p:=range profiles{
   if p.Status!="ready"{continue}
   cfg:=Config{Domain:p.Hostname,ProbeDomain:p.ProbeDomain,CarrierMode:p.CarrierMode,PanelBasePath:m.PanelBasePath,Port:m.Port,AdminPort:m.AdminPort,TrafficLogPath:m.TrafficLogPath,LegacySettings:m.LegacySettings}
   if m.TrafficLogPath!=""{dataDir:=filepath.Dir(filepath.Dir(m.TrafficLogPath));cfg.ProxySiteDir=filepath.Join(dataDir,"sites","site-one");cfg.ProbeSiteDir=filepath.Join(dataDir,"sites","site-two")}
   if m.LegacySettings!=nil && m.LegacySettings.Decoy.Root!="" { cfg.ProbeSiteDir=m.LegacySettings.Decoy.Root }
   for _,u:=range creds{cfg.Users=append(cfg.Users,Credential{ID:u.ID,Username:u.Username,Password:u.Password,TrafficLimitBytes:u.TrafficLimitBytes,TrafficUsedBytes:u.TrafficUsedBytes})}
   assignedTLS := false
   if m.TLS != nil {
    cert,key,e := m.TLS.PathsForDomain(p.ID)
    if e == nil { cfg.TLSCertPath=cert; cfg.TLSKeyPath=key; assignedTLS=true } else if e != tlsmanager.ErrNoAssignedCertificate { return "",e }
   }
   if !assignedTLS {
    if m.LegacySettings!=nil && m.LegacySettings.TLS.Mode=="existing" {
     cfg.TLSCertPath=m.LegacySettings.TLS.Certificate
     cfg.TLSKeyPath=m.LegacySettings.TLS.PrivateKey
    } else if m.LegacySettings!=nil && m.LegacySettings.TLS.Mode=="acme" {
     cfg.TLSACMEEmail=m.LegacySettings.TLS.ACMEEmail
    }
   }
   configs=append(configs,cfg)
  }
  if len(configs)==0{content,err=RenderAdminOnlyWithPanel(m.AdminPort,m.PanelBasePath)}else{content,err=RenderAll(configs)}
 }
 if err!=nil{return "",err}
 if m.Upstreams!=nil{
  items,e:=m.Upstreams.List();if e!=nil{return "",e}
  routes:=make([]PublicUpstreamRoute,0,len(items));reserved:=[]string{}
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
 dir:=filepath.Dir(m.ConfigPath);if err:=os.MkdirAll(dir,0750);err!=nil{return "",err}
 if err:=os.Chmod(dir,0750);err!=nil{return "",err}
 info,err:=os.Lstat(dir);if err!=nil{return "",err};if !info.IsDir()||info.Mode()&os.ModeSymlink!=0||info.Mode().Perm()&0007!=0||info.Mode().Perm()&0050!=0050{return "",fmt.Errorf("каталог Caddyfile должен быть обычным каталогом с правами 0750")}
 f,err:=os.CreateTemp(dir,".Caddyfile-*");if err!=nil{return "",err};path:=f.Name()
 if err=f.Chmod(0640);err!=nil{f.Close();os.Remove(path);return "",err}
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
 if err=os.Chmod(m.ConfigPath,0640);err!=nil{return "",err}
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
 dirty,dirtyErr:=m.runtimeDirty();if dirtyErr!=nil{return dirtyErr}
 if !dirty&&hadPrevious&&string(previous)==content {
  if checker,ok:=m.Runtime.(RuntimeHealthChecker);ok {
   if err:=checker.HealthCheck(ctx);err==nil{return nil}
  }
 }
 tmp,err:=m.writeTemp(content);if err!=nil{return err};defer os.Remove(tmp)
 if err=m.Runtime.Validate(ctx,tmp);err!=nil {
  if markErr:=m.markRuntimeDirty();markErr!=nil{return fmt.Errorf("Caddyfile validation failed: %v; mark runtime state dirty: %w",err,markErr)}
  lockdownErr:=m.applyFailClosed(previous,hadPrevious)
  if lockdownErr!=nil{return fmt.Errorf("Caddyfile не прошёл проверку: %v; аварийное отключение proxy также не удалось: %w",err,lockdownErr)}
  return fmt.Errorf("Caddyfile не прошёл проверку; proxy переведён в fail-closed режим до успешной синхронизации: %w",err)
 }
 if err=os.Rename(tmp,m.ConfigPath);err!=nil{return fmt.Errorf("атомарная замена Caddyfile: %w",err)}
 applyCtx,cancel:=context.WithTimeout(ctx,30*time.Second)
 applyErr:=m.Runtime.Reload(applyCtx,m.ConfigPath)
 if applyErr==nil {if checker,ok:=m.Runtime.(RuntimeHealthChecker);ok{applyErr=checker.HealthCheck(applyCtx)}}
 cancel()
 if applyErr==nil {if err:=m.clearRuntimeDirty();err!=nil{return fmt.Errorf("Caddy configuration applied but dirty marker could not be cleared: %w",err)};return nil}
 if markErr:=m.markRuntimeDirty();markErr!=nil{return fmt.Errorf("Caddy apply failed: %v; mark runtime state dirty: %w",applyErr,markErr)}
 lockdownErr:=m.applyFailClosed(previous,hadPrevious)
 if lockdownErr!=nil{return fmt.Errorf("применение конфигурации не прошло health-check/reload: %v; аварийное отключение proxy не удалось: %w",applyErr,lockdownErr)}
 return fmt.Errorf("применение конфигурации не прошло health-check/reload; proxy переведён в fail-closed режим до успешной синхронизации: %w",applyErr)
}
func(m *Manager)applyFailClosed(_ []byte,_ bool)error{
 persisted:=false
 stopUnsafeRuntime:=func(cause error)error{
  if !persisted { if removeErr:=os.Remove(m.ConfigPath);removeErr!=nil&&!os.IsNotExist(removeErr){cause=fmt.Errorf("%v; could not remove stale Caddyfile: %w",cause,removeErr)} }
  stopper,ok:=m.Runtime.(RuntimeStopper)
  if !ok{return fmt.Errorf("fail-closed config could not be activated (%v) and runtime has no stop capability; previous Caddy process may still be active",cause)}
  ctx,cancel:=context.WithTimeout(context.Background(),15*time.Second)
  defer cancel()
  if err:=stopper.Stop(ctx);err!=nil{return fmt.Errorf("fail-closed config could not be activated (%v); stopping Caddy also failed: %w",cause,err)}
  return fmt.Errorf("fail-closed config could not be activated (%v); Caddy was stopped to prevent stale credentials from remaining usable",cause)
 }
 content,err:=RenderAdminOnlyWithPanel(m.AdminPort,m.PanelBasePath)
 if err!=nil{return stopUnsafeRuntime(err)}
 tmp,err:=m.writeTemp(content)
 if err!=nil{return stopUnsafeRuntime(err)}
 defer os.Remove(tmp)
 ctx,cancel:=context.WithTimeout(context.Background(),30*time.Second)
 defer cancel()
 validateErr:=m.Runtime.Validate(ctx,tmp)
 // Persist the deny-all config even if Caddy validation fails. A reboot must
 // never start from the old credential-bearing Caddyfile.
 if err=os.Rename(tmp,m.ConfigPath);err!=nil{return stopUnsafeRuntime(fmt.Errorf("install fail-closed config: %w",err))}
 persisted=true
 if validateErr!=nil{return stopUnsafeRuntime(fmt.Errorf("validate fail-closed config: %w",validateErr))}
 err=m.Runtime.Reload(ctx,m.ConfigPath)
 if err==nil {if checker,ok:=m.Runtime.(RuntimeHealthChecker);ok{err=checker.HealthCheck(ctx)}}
 if err!=nil{return stopUnsafeRuntime(fmt.Errorf("reload fail-closed config: %w",err))}
 return nil
}
func(m *Manager)runtimeDirtyPath()string{return m.ConfigPath+".dirty"}
func(m *Manager)runtimeDirty()(bool,error){
 info,err:=os.Lstat(m.runtimeDirtyPath())
 if os.IsNotExist(err){return false,nil}
 if err!=nil{return false,err}
 if info.Mode()&os.ModeSymlink!=0||!info.Mode().IsRegular(){return false,fmt.Errorf("runtime dirty marker must be a regular file")}
 return true,nil
}
func(m *Manager)markRuntimeDirty()error{
 path:=m.runtimeDirtyPath()
 if info,err:=os.Lstat(path);err==nil&&(info.Mode()&os.ModeSymlink!=0||!info.Mode().IsRegular()){return fmt.Errorf("runtime dirty marker must be a regular file")}else if err!=nil&&!os.IsNotExist(err){return err}
 f,err:=os.OpenFile(path,os.O_CREATE|os.O_WRONLY|os.O_TRUNC,0600);if err!=nil{return err}
 if _,err=f.WriteString("runtime reconciliation required\n");err!=nil{_ = f.Close();return err}
 if err=f.Sync();err!=nil{_ = f.Close();return err}
 return f.Close()
}
func(m *Manager)clearRuntimeDirty()error{
 err:=os.Remove(m.runtimeDirtyPath())
 if os.IsNotExist(err){return nil}
 return err
}
func(m *Manager)Reload(ctx context.Context)error{return m.Apply(ctx)}

func(m *Manager)HealthCheck(ctx context.Context)error{
 if m.Runtime==nil{return fmt.Errorf("Caddy runtime не настроен")}
 checker,ok:=m.Runtime.(RuntimeHealthChecker)
 if !ok{return fmt.Errorf("Caddy runtime не поддерживает health-check")}
 return checker.HealthCheck(ctx)
}
