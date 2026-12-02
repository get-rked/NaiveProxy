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
 panelBasePathPattern=regexp.MustCompile(`^/p-[a-f0-9]{48}$`)
)
type Credential struct { ID string; Username string; Password string; TrafficLimitBytes int64; TrafficUsedBytes int64 }
type Config struct { Domain string; ProbeDomain string; PanelBasePath string; Port int; AdminPort int; Users []Credential; TLSCertPath string; TLSKeyPath string; TrafficLogPath string; ProxySiteDir string; ProbeSiteDir string }

// Render builds one Caddy site. Values are validated and quoted before entering Caddyfile.
func Render(cfg Config)(string,error){return RenderMany([]Config{cfg})}

// RenderMany renders independent SNI profiles while keeping a single loopback admin endpoint.
func RenderMany(configs []Config)(string,error){
 if len(configs)==0{return "",fmt.Errorf("не настроено ни одного доменного профиля")}
 adminPort:=configs[0].AdminPort
 if adminPort<1||adminPort>65535{return "",fmt.Errorf("некорректный порт административного API Caddy")}
 port:=configs[0].Port
 if port<1||port>65535||port==adminPort{return "",fmt.Errorf("некорректные порты Caddy")}
 var hosts []string
 seen:=map[string]bool{}
 panelBasePath:=strings.TrimSpace(configs[0].PanelBasePath)
 if panelBasePath!=""&&!panelBasePathPattern.MatchString(panelBasePath){return "",fmt.Errorf("некорректный скрытый BasePath веб-панели") }
 for _,cfg:=range configs{
  if candidate:=strings.TrimSpace(cfg.PanelBasePath);candidate!=""&&candidate!=panelBasePath{return "",fmt.Errorf("все профили должны использовать один BasePath веб-панели") }
  if cfg.AdminPort!=adminPort||cfg.Port!=port{return "",fmt.Errorf("все SNI-профили должны использовать одинаковые порты")}
  domain:=strings.ToLower(strings.TrimSpace(cfg.Domain));probe:=strings.ToLower(strings.TrimSpace(cfg.ProbeDomain))
  if err:=validateDomain(domain);err!=nil{return "",fmt.Errorf("домен подключения: %w",err)}
  if err:=validateDomain(probe);err!=nil{return "",fmt.Errorf("probe-домен: %w",err)}
  if domain==probe{return "",fmt.Errorf("домен подключения и probe-домен должны различаться")}
  for _,host:=range []string{domain,probe}{if seen[host]{return "",fmt.Errorf("домен %s повторяется в SNI-профилях",host)};seen[host]=true;hosts=append(hosts,host)}

  if (cfg.TLSCertPath=="")!=(cfg.TLSKeyPath==""){return "",fmt.Errorf("нужно указать оба пути TLS certificate и key")}
  if cfg.TLSCertPath!=""&&(!filepath.IsAbs(cfg.TLSCertPath)||!filepath.IsAbs(cfg.TLSKeyPath)){return "",fmt.Errorf("пути TLS должны быть абсолютными")}
  if cfg.TrafficLogPath!=""&&!filepath.IsAbs(cfg.TrafficLogPath){return "",fmt.Errorf("путь traffic log должен быть абсолютным")}
  if (cfg.ProxySiteDir=="")!=(cfg.ProbeSiteDir==""){return "",fmt.Errorf("нужно указать оба каталога сайтов-заглушек")}
  if cfg.ProxySiteDir!=""&&(!filepath.IsAbs(cfg.ProxySiteDir)||!filepath.IsAbs(cfg.ProbeSiteDir)){return "",fmt.Errorf("пути сайтов-заглушек должны быть абсолютными")}
 }
 var out strings.Builder
 fmt.Fprintf(&out,"{\n\tadmin 127.0.0.1:%d\n\tservers :%d {\n\t\tprotocols h1 h2 h3\n\t}\n}\n\n:%d, %s {\n",adminPort,port,port,strings.Join(hosts,", "))
 for _,cfg:=range configs{if cfg.TLSCertPath!=""{fmt.Fprintf(&out,"\ttls %s %s\n",strconv.Quote(cfg.TLSCertPath),strconv.Quote(cfg.TLSKeyPath))}}
 for i,cfg:=range configs{
  domain:=strings.ToLower(strings.TrimSpace(cfg.Domain));probe:=strings.ToLower(strings.TrimSpace(cfg.ProbeDomain))
  out.WriteString("\troute {\n")
  if panelBasePath!="" {
   fmt.Fprintf(&out,"\t\t@np_panel_%d {\n\t\t\texpression {http.request.tls.server_name} == %s\n\t\t\tpath %s %s/*\n\t\t}\n",i,strconv.Quote(domain),panelBasePath,panelBasePath)
   fmt.Fprintf(&out,"\t\thandle @np_panel_%d {\n\t\t\turi strip_prefix %s\n\t\t\treverse_proxy 127.0.0.1:8787\n\t\t}\n",i,panelBasePath)
  }
  if cfg.ProxySiteDir!="" {
   proxyPageExpr:=fmt.Sprintf("{http.request.tls.server_name} == %s && {http.request.method} != \"CONNECT\"",strconv.Quote(domain))
   fmt.Fprintf(&out,"\t\t@np_proxy_page_%d expression %s\n\t\thandle @np_proxy_page_%d {\n\t\t\troot * %s\n\t\t\tfile_server\n\t\t}\n",i,strconv.Quote(proxyPageExpr),i,strconv.Quote(cfg.ProxySiteDir))
   probePageExpr:=fmt.Sprintf("{http.request.tls.server_name} == %s",strconv.Quote(probe))
   fmt.Fprintf(&out,"\t\t@np_probe_page_%d expression %s\n\t\thandle @np_probe_page_%d {\n\t\t\troot * %s\n\t\t\tfile_server\n\t\t}\n",i,strconv.Quote(probePageExpr),i,strconv.Quote(cfg.ProbeSiteDir))
   if len(cfg.Users)>0 {
    proxyConnectExpr:=fmt.Sprintf("{http.request.tls.server_name} == %s && {http.request.method} == \"CONNECT\"",strconv.Quote(domain))
    fmt.Fprintf(&out,"\t\t@np_profile_%d expression %s\n\t\thandle @np_profile_%d {\n\t\t\tforward_proxy {\n",i,strconv.Quote(proxyConnectExpr),i)
   }
  } else if len(cfg.Users)>0 {
   expr:=fmt.Sprintf("{http.request.tls.server_name} == %s || {http.request.tls.server_name} == %s",strconv.Quote(domain),strconv.Quote(probe))
   fmt.Fprintf(&out,"\t\t@np_profile_%d expression %s\n\t\thandle @np_profile_%d {\n\t\t\tforward_proxy {\n",i,strconv.Quote(expr),i)
  } else {
   expr:=fmt.Sprintf("{http.request.tls.server_name} == %s || {http.request.tls.server_name} == %s",strconv.Quote(domain),strconv.Quote(probe))
   fmt.Fprintf(&out,"\t\t@np_empty_profile_%d expression %s\n\t\thandle @np_empty_profile_%d {\n\t\t\trespond \"\" 404\n\t\t}\n",i,strconv.Quote(expr),i)
  }
  localUsers:=map[string]bool{}
  for _,user:=range cfg.Users{
   if !usernamePattern.MatchString(user.Username)||strings.Contains(user.Username,":"){return "",fmt.Errorf("недопустимый логин %q",user.Username)}
   key:=strings.ToLower(user.Username);if localUsers[key]{return "",fmt.Errorf("повторяющийся логин %q",user.Username)};localUsers[key]=true
   if len(user.Password)<12||len(user.Password)>1024{return "",fmt.Errorf("пароль пользователя %q должен содержать от 12 до 1024 байт",user.Username)}
   fmt.Fprintf(&out,"\t\t\t\tbasic_auth %s %s\n",strconv.Quote(user.Username),strconv.Quote(user.Password))
   if user.TrafficLimitBytes<0||user.TrafficUsedBytes<0{return "",fmt.Errorf("traffic counters cannot be negative")}
   if user.ID!=""{fmt.Fprintf(&out,"\t\t\t\ttraffic_limit %s %s %d %d\n",strconv.Quote(user.Username),strconv.Quote(user.ID),user.TrafficLimitBytes,user.TrafficUsedBytes)}else{fmt.Fprintf(&out,"\t\t\t\ttraffic_limit %s %d %d\n",strconv.Quote(user.Username),user.TrafficLimitBytes,user.TrafficUsedBytes)}
  }
  if len(cfg.Users)>0 {
   fmt.Fprintf(&out,"\t\t\t\tprobe_resistance %s\n",probe)
   if cfg.TrafficLogPath!=""{fmt.Fprintf(&out,"\t\t\t\ttraffic_log %s\n",strconv.Quote(cfg.TrafficLogPath))}
   out.WriteString("\t\t\t\thide_ip\n\t\t\t\thide_via\n\t\t\t\tports 80 443\n\t\t\t}\n\t\t}\n")
  }
  out.WriteString("\t}\n")
 }
 out.WriteString("}\n")
 return out.String(),nil
}
func validateDomain(domain string)error{
 if domain==""||len(domain)>253||net.ParseIP(domain)!=nil{return fmt.Errorf("ожидалось DNS-имя, а не IP-адрес")}
 for _,label:=range strings.Split(domain,"."){if !dnsLabel.MatchString(label){return fmt.Errorf("недопустимое DNS-имя")}}
 return nil
}

func RenderAll(configs []Config)(string,error){return RenderMany(configs)}
func RenderAdminOnly(adminPort int)(string,error){ return RenderAdminOnlyWithPanel(adminPort,"") }
func RenderAdminOnlyWithPanel(adminPort int,panelBasePath string)(string,error){
 if adminPort<1||adminPort>65535{return "",fmt.Errorf("некорректный порт административного API Caddy")}
 if panelBasePath!=""&&!panelBasePathPattern.MatchString(panelBasePath){return "",fmt.Errorf("некорректный скрытый BasePath веб-панели")}
 var out strings.Builder
 fmt.Fprintf(&out,"{\n\tadmin 127.0.0.1:%d\n\tservers :443 {\n\t\tprotocols h1 h2 h3\n\t}\n}\n",adminPort)
 return out.String(),nil
}
