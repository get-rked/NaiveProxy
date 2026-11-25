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
type Credential struct{Username string;Password string}
type Config struct{Domain string;ProbeDomain string;Port int;AdminPort int;Users []Credential;TLSCertPath string;TLSKeyPath string;TrafficLogPath string}
func Render(cfg Config)(string,error){return RenderAll([]Config{cfg})}
func RenderAll(configs []Config)(string,error){
 if len(configs)==0{return "",fmt.Errorf("не заданы доменные профили")}
 adminPort:=configs[0].AdminPort;if adminPort<1||adminPort>65535{return "",fmt.Errorf("некорректный порт административного API Caddy")}
 var b strings.Builder;fmt.Fprintf(&b,"{\n\tadmin 127.0.0.1:%d\n}\n\n",adminPort)
 seen:=map[string]bool{}
 for _,cfg:=range configs{if cfg.AdminPort!=adminPort{return "",fmt.Errorf("все профили должны использовать один admin port")};site,hosts,err:=renderSite(cfg);if err!=nil{return "",err};for _,host:=range hosts{if seen[host]{return "",fmt.Errorf("домен %s повторяется в нескольких профилях",host)};seen[host]=true};b.WriteString(site)}
 return b.String(),nil
}
func renderSite(cfg Config)(string,[]string,error){
 domain:=strings.ToLower(strings.TrimSpace(cfg.Domain));if err:=validateDomain(domain);err!=nil{return "",nil,fmt.Errorf("домен подключения: %w",err)}
 probe:=strings.ToLower(strings.TrimSpace(cfg.ProbeDomain));if err:=validateDomain(probe);err!=nil{return "",nil,fmt.Errorf("домен probe resistance: %w",err)}
 if domain==probe{return "",nil,fmt.Errorf("домен подключения и probe-домен должны различаться")}
 if cfg.Port<1||cfg.Port>65535{return "",nil,fmt.Errorf("порт подключения должен быть от 1 до 65535")}
 if cfg.AdminPort<1||cfg.AdminPort>65535||cfg.AdminPort==cfg.Port{return "",nil,fmt.Errorf("некорректный порт административного API Caddy")}
 if len(cfg.Users)==0{return "",nil,fmt.Errorf("нельзя создавать прокси без пользователей")}
 if (cfg.TLSCertPath=="")!=(cfg.TLSKeyPath==""){return "",nil,fmt.Errorf("нужно указать оба пути TLS certificate и key")}
 if cfg.TLSCertPath!=""&&(!filepath.IsAbs(cfg.TLSCertPath)||!filepath.IsAbs(cfg.TLSKeyPath)){return "",nil,fmt.Errorf("пути TLS должны быть абсолютными")}
 if cfg.TrafficLogPath!=""&&!filepath.IsAbs(cfg.TrafficLogPath){return "",nil,fmt.Errorf("путь traffic log должен быть абсолютным")}
 var b strings.Builder
 if cfg.Port==443{fmt.Fprintf(&b,"%s, %s {\n",domain,probe)}else{fmt.Fprintf(&b,"%s:%d, %s:%d {\n",domain,cfg.Port,probe,cfg.Port)}
 if cfg.TLSCertPath!=""{fmt.Fprintf(&b,"\ttls %s %s\n",strconv.Quote(cfg.TLSCertPath),strconv.Quote(cfg.TLSKeyPath))}
 b.WriteString("\troute {\n\t\tforward_proxy {\n")
 seen:=map[string]bool{}
 for _,user:=range cfg.Users{if !usernamePattern.MatchString(user.Username)||strings.Contains(user.Username,":"){return "",nil,fmt.Errorf("недопустимый логин %q",user.Username)};key:=strings.ToLower(user.Username);if seen[key]{return "",nil,fmt.Errorf("повторяющийся логин %q",user.Username)};seen[key]=true;if len(user.Password)<12||len(user.Password)>1024{return "",nil,fmt.Errorf("пароль пользователя %q должен содержать от 12 до 1024 байт",user.Username)};fmt.Fprintf(&b,"\t\t\tbasic_auth %s %s\n",strconv.Quote(user.Username),strconv.Quote(user.Password))}
 fmt.Fprintf(&b,"\t\t\tprobe_resistance %s\n",probe)
 if cfg.TrafficLogPath!=""{fmt.Fprintf(&b,"\t\t\ttraffic_log %s\n",strconv.Quote(cfg.TrafficLogPath))}
 b.WriteString("\t\t\thide_ip\n\t\t\thide_via\n\t\t\tports 80 443\n\t\t}\n\t}\n}\n\n")
 return b.String(),[]string{domain,probe},nil
}
func validateDomain(domain string)error{if domain==""||len(domain)>253||net.ParseIP(domain)!=nil{return fmt.Errorf("ожидалось DNS-имя, а не IP-адрес")};for _,label:=range strings.Split(domain,"."){if !dnsLabel.MatchString(label){return fmt.Errorf("недопустимое DNS-имя")}};return nil}
