package caddy

import (
 "fmt"
 "net"
 "path/filepath"
 "regexp"
 "strconv"
 "strings"
)

var (
 dnsLabel=regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)
 usernamePattern=regexp.MustCompile(`^[a-zA-Z0-9_.@-]{3,64}$`)
)
type Credential struct { Username string; Password string }
type Config struct { Domain string; ProbeDomain string; Port int; AdminPort int; Users []Credential; TLSCertPath string; TLSKeyPath string; TrafficLogPath string }

// Render builds one Caddy site. Values are validated and quoted before entering Caddyfile.
func Render(cfg Config)(string,error){return RenderMany([]Config{cfg})}

// RenderMany renders independent SNI profiles while keeping a single loopback admin endpoint.
func RenderMany(configs []Config)(string,error){
 if len(configs)==0{return "",fmt.Errorf("не настроено ни одного доменного профиля")}
 adminPort:=configs[0].AdminPort
 if adminPort<1||adminPort>65535{return "",fmt.Errorf("некорректный порт административного API Caddy")}
 var out strings.Builder
 fmt.Fprintf(&out,"{\n\tadmin 127.0.0.1:%d\n}\n",adminPort)
 seen:=map[string]bool{}
 for _,cfg:=range configs{
  if cfg.AdminPort!=adminPort{return "",fmt.Errorf("все профили должны использовать один admin port")}
  domain:=strings.ToLower(strings.TrimSpace(cfg.Domain));probe:=strings.ToLower(strings.TrimSpace(cfg.ProbeDomain))
  if err:=validateDomain(domain);err!=nil{return "",fmt.Errorf("домен подключения: %w",err)}
  if err:=validateDomain(probe);err!=nil{return "",fmt.Errorf("probe-домен: %w",err)}
  if domain==probe{return "",fmt.Errorf("домен подключения и probe-домен должны различаться")}
  if cfg.Port<1||cfg.Port>65535{return "",fmt.Errorf("порт подключения должен быть от 1 до 65535")};if cfg.AdminPort==cfg.Port{return "",fmt.Errorf("admin port не должен совпадать с портом подключения")}
  for _,host:=range []string{domain,probe}{key:=strconv.Itoa(cfg.Port)+"/"+host;if seen[key]{return "",fmt.Errorf("домен %s повторяется на порту %d",host,cfg.Port)};seen[key]=true}
  if len(cfg.Users)==0{return "",fmt.Errorf("нельзя создавать прокси без пользователей")}
  if (cfg.TLSCertPath=="")!=(cfg.TLSKeyPath==""){return "",fmt.Errorf("нужно указать оба пути TLS certificate и key")}
  if cfg.TLSCertPath!=""&&(!filepath.IsAbs(cfg.TLSCertPath)||!filepath.IsAbs(cfg.TLSKeyPath)){return "",fmt.Errorf("пути TLS должны быть абсолютными")}
  if cfg.TrafficLogPath!=""&&!filepath.IsAbs(cfg.TrafficLogPath){return "",fmt.Errorf("путь traffic log должен быть абсолютным")}
  fmt.Fprintf(&out,"\n:%d, %s, %s {\n",cfg.Port,domain,probe)
  if cfg.TLSCertPath!=""{fmt.Fprintf(&out,"\ttls %s %s\n",strconv.Quote(cfg.TLSCertPath),strconv.Quote(cfg.TLSKeyPath))}
  out.WriteString("\troute {\n\t\tforward_proxy {\n")
  localUsers:=map[string]bool{}
  for _,user:=range cfg.Users{
   if !usernamePattern.MatchString(user.Username)||strings.Contains(user.Username,":"){return "",fmt.Errorf("недопустимый логин %q",user.Username)}
   key:=strings.ToLower(user.Username);if localUsers[key]{return "",fmt.Errorf("повторяющийся логин %q",user.Username)};localUsers[key]=true
   if len(user.Password)<12||len(user.Password)>1024{return "",fmt.Errorf("пароль пользователя %q должен содержать от 12 до 1024 байт",user.Username)}
   fmt.Fprintf(&out,"\t\t\tbasic_auth %s %s\n",strconv.Quote(user.Username),strconv.Quote(user.Password))
  }
  fmt.Fprintf(&out,"\t\t\tprobe_resistance %s\n",probe)
  if cfg.TrafficLogPath!=""{fmt.Fprintf(&out,"\t\t\ttraffic_log %s\n",strconv.Quote(cfg.TrafficLogPath))}
  out.WriteString("\t\t\thide_ip\n\t\t\thide_via\n\t\t\tports 80 443\n\t\t}\n\t}\n}\n")
 }
 return out.String(),nil
}
func validateDomain(domain string)error{
 if domain==""||len(domain)>253||net.ParseIP(domain)!=nil{return fmt.Errorf("ожидалось DNS-имя, а не IP-адрес")}
 for _,label:=range strings.Split(domain,"."){if !dnsLabel.MatchString(label){return fmt.Errorf("недопустимое DNS-имя")}}
 return nil
}

func RenderAll(configs []Config)(string,error){return RenderMany(configs)}
func RenderAdminOnly(adminPort int)(string,error){
 if adminPort<1||adminPort>65535{return "",fmt.Errorf("некорректный порт административного API Caddy")}
 return fmt.Sprintf("{\n\tadmin 127.0.0.1:%d\n}\n",adminPort),nil
}
