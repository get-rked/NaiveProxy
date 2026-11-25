package manager

import(
 "context"
 "fmt"
 "os"
 "path/filepath"
 "strings"
 "time"
 "github.com/get-rked/NaiveProxy/internal/caddy"
 "github.com/get-rked/NaiveProxy/internal/domains"
 "github.com/get-rked/NaiveProxy/internal/tlsmanager"
 "github.com/get-rked/NaiveProxy/internal/users"
)
type Runner interface{Validate(context.Context,string)error;Reload(context.Context,string)error}
type Service struct{users *users.Service;domains *domains.Service;tls *tlsmanager.Service;runner Runner;configPath string;trafficPath string;port int;adminPort int}
func New(us *users.Service,ds *domains.Service,ts *tlsmanager.Service,runner Runner,configPath,trafficPath string,port,adminPort int)(*Service,error){
 if us==nil||ds==nil||ts==nil||runner==nil{return nil,fmt.Errorf("runtime manager: dependencies are required")}
 if !filepath.IsAbs(configPath)||!filepath.IsAbs(trafficPath){return nil,fmt.Errorf("runtime manager: paths must be absolute")}
 if port<1||port>65535||adminPort<1||adminPort>65535||port==adminPort{return nil,fmt.Errorf("runtime manager: invalid ports")}
 return &Service{us,ds,ts,runner,configPath,trafficPath,port,adminPort},nil
}
func(s *Service)ConfigPath()string{return s.configPath}
func(s *Service)Build()(string,error){
 profiles,e:=s.domains.List();if e!=nil{return "",e};if len(profiles)==0{return "",nil}
 credentials,e:=s.users.Credentials();if e!=nil{return "",e};if len(credentials)==0{return "",fmt.Errorf("нет активных пользователей для NaiveProxy")}
 proxyUsers:=make([]caddy.Credential,0,len(credentials));for _,u:=range credentials{proxyUsers=append(proxyUsers,caddy.Credential{Username:u.Username,Password:u.Password})}
 configs:=make([]caddy.Config,0,len(profiles))
 for _,p:=range profiles{
  certPath,keyPath:="","";cert,assigned,e:=s.tls.OptionalForDomain(p.ID);if e!=nil{return "",e};if assigned{certPath,keyPath=cert.Paths()}
  configs=append(configs,caddy.Config{Domain:p.Hostname,ProbeDomain:p.ProbeDomain,Port:s.port,AdminPort:s.adminPort,Users:proxyUsers,TLSCertPath:certPath,TLSKeyPath:keyPath,TrafficLogPath:s.trafficPath})
 }
 return caddy.RenderMany(configs)
}
func(s *Service)Validate(ctx context.Context)error{
 config,e:=s.Build();if e!=nil{return e};if config==""{return fmt.Errorf("сначала добавьте доменный профиль")}
 path,e:=s.writeTemp(config);if e!=nil{return e};defer os.Remove(path);return s.runner.Validate(ctx,path)
}
func(s *Service)Apply(ctx context.Context)error{
 config,e:=s.Build();if e!=nil{return e};if config==""{return nil}
 if err:=os.MkdirAll(filepath.Dir(s.configPath),0700);err!=nil{return err}
 info,e:=os.Stat(filepath.Dir(s.configPath));if e!=nil{return e};if !info.IsDir()||info.Mode().Perm()&0077!=0{return fmt.Errorf("каталог Caddyfile должен иметь права 0700")}
 tmp,e:=s.writeTemp(config);if e!=nil{return e};defer os.Remove(tmp)
 if e=s.runner.Validate(ctx,tmp);e!=nil{return fmt.Errorf("Caddy config validation failed: %w",e)}
 previous,readErr:=os.ReadFile(s.configPath);hadPrevious:=readErr==nil;if readErr!=nil&&!os.IsNotExist(readErr){return readErr}
 if e=os.Rename(tmp,s.configPath);e!=nil{return fmt.Errorf("atomic config replace: %w",e)}
 if e=os.Chmod(s.configPath,0600);e!=nil{return e}
 applyCtx,cancel:=context.WithTimeout(ctx,30*time.Second);defer cancel()
 if e=s.runner.Reload(applyCtx,s.configPath);e!=nil{
  if hadPrevious{rollback:=s.configPath+".rollback";_ = os.WriteFile(rollback,previous,0600);_ = os.Rename(rollback,s.configPath)}else{_ = os.Remove(s.configPath)}
  _ = s.runner.Reload(context.Background(),s.configPath)
  return fmt.Errorf("Caddy reload failed; previous config restored: %w",e)
 }
 return nil
}
func(s *Service)writeTemp(config string)(string,error){
 dir:=filepath.Dir(s.configPath);if err:=os.MkdirAll(dir,0700);err!=nil{return "",err}
 f,e:=os.CreateTemp(dir,".Caddyfile-*");if e!=nil{return "",e};path:=f.Name()
 if e=f.Chmod(0600);e!=nil{f.Close();os.Remove(path);return "",e}
 if _,e=f.WriteString(config);e!=nil{f.Close();os.Remove(path);return "",e}
 if e=f.Sync();e!=nil{f.Close();os.Remove(path);return "",e}
 if e=f.Close();e!=nil{os.Remove(path);return "",e};return path,nil
}
func(s *Service)ConfigPreview()(string,error){v,e:=s.Build();if e!=nil{return "",e};return strings.TrimSpace(v),nil}
