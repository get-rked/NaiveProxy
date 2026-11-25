package caddy
import("context";"fmt";"os";"path/filepath";"github.com/get-rked/NaiveProxy/internal/domains";"github.com/get-rked/NaiveProxy/internal/tlsmanager";"github.com/get-rked/NaiveProxy/internal/users")
type RuntimeController interface{Validate(context.Context,string)error;Reload(context.Context,string)error}
type Manager struct{Users *users.Service;Domains *domains.Service;TLS *tlsmanager.Service;Runtime RuntimeController;ConfigPath string;Port int;AdminPort int;TrafficLogPath string}
func(m *Manager)Render()(string,error){
 if m.Users==nil||m.Domains==nil{return "",fmt.Errorf("Caddy manager: users и domains обязательны")}
 creds,err:=m.Users.Credentials();if err!=nil{return "",err};if len(creds)==0{return "",fmt.Errorf("нет активных пользователей для конфигурации Caddy")}
 profiles,err:=m.Domains.List();if err!=nil{return "",err};configs:=make([]Config,0,len(profiles))
 for _,p:=range profiles{if p.Status!="ready"{continue};cfg:=Config{Domain:p.Hostname,ProbeDomain:p.ProbeDomain,Port:m.Port,AdminPort:m.AdminPort,TrafficLogPath:m.TrafficLogPath};for _,u:=range creds{cfg.Users=append(cfg.Users,Credential{Username:u.Username,Password:u.Password})};if m.TLS!=nil{cert,key,e:=m.TLS.PathsForDomain(p.ID);if e==nil{cfg.TLSCertPath=cert;cfg.TLSKeyPath=key}else if e!=tlsmanager.ErrNoAssignedCertificate{return "",e}};configs=append(configs,cfg)}
 if len(configs)==0{return "",fmt.Errorf("нет активных доменных профилей")};return RenderAll(configs)
}
func(m *Manager)Prepare(ctx context.Context)(string,error){
 if m.ConfigPath==""||!filepath.IsAbs(m.ConfigPath){return "",fmt.Errorf("путь Caddyfile должен быть абсолютным")}
 content,err:=m.Render();if err!=nil{return "",err}
 dir:=filepath.Dir(m.ConfigPath);if err:=os.MkdirAll(dir,0700);err!=nil{return "",err};if err:=os.Chmod(dir,0700);err!=nil{return "",err}
 if info,e:=os.Lstat(m.ConfigPath);e==nil&&(info.Mode()&os.ModeSymlink!=0||!info.Mode().IsRegular()){return "",fmt.Errorf("Caddyfile должен быть обычным файлом")}else if e!=nil&&!os.IsNotExist(e){return "",e}
 f,err:=os.CreateTemp(dir,".Caddyfile-*");if err!=nil{return "",err};tmp:=f.Name();defer os.Remove(tmp)
 if err:=f.Chmod(0600);err!=nil{f.Close();return "",err};if _,err:=f.WriteString(content);err!=nil{f.Close();return "",err};if err:=f.Sync();err!=nil{f.Close();return "",err};if err:=f.Close();err!=nil{return "",err}
 if err:=os.Rename(tmp,m.ConfigPath);err!=nil{return "",err}
 if m.Runtime!=nil{if err:=m.Runtime.Validate(ctx,m.ConfigPath);err!=nil{return "",err}}
 return m.ConfigPath,nil
}
func(m *Manager)Reload(ctx context.Context)error{path,err:=m.Prepare(ctx);if err!=nil{return err};if m.Runtime==nil{return fmt.Errorf("Caddy runtime не настроен")};return m.Runtime.Reload(ctx,path)}
