package caddy

import (
 "fmt"
 "net"
 "path/filepath"
 "regexp"
 "strconv"
 "strings"
 "github.com/get-rked/NaiveProxy/internal/legacyconfig"
)

var (
 dnsLabel=regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)
 usernamePattern=regexp.MustCompile(`^[a-zA-Z0-9_.@-]{3,64}$`)
 panelBasePathPattern=regexp.MustCompile(`^/p-[a-f0-9]{48}$`)
)
type Credential struct { ID string; Username string; Password string; TrafficLimitBytes int64; TrafficUsedBytes int64 }
type Config struct { Domain string; ProbeDomain string; CarrierMode string; PanelBasePath string; Port int; AdminPort int; Users []Credential; TLSCertPath string; TLSKeyPath string; TLSACMEEmail string; TrafficLogPath string; ProxySiteDir string; ProbeSiteDir string; LegacySettings *legacyconfig.Settings }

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
  if candidate:=strings.TrimSpace(cfg.PanelBasePath);candidate!=""&&candidate!=panelBasePath{return "",fmt.Errorf("все профили должны использовать один BasePath веб-панели") }; if cfg.LegacySettings!=configs[0].LegacySettings{return "",fmt.Errorf("все профили должны использовать одинаковые legacy settings") }
  if cfg.AdminPort!=adminPort||cfg.Port!=port{return "",fmt.Errorf("все SNI-профили должны использовать одинаковые порты")}
  domain:=strings.ToLower(strings.TrimSpace(cfg.Domain));probe:=strings.ToLower(strings.TrimSpace(cfg.ProbeDomain))
  if err:=validateDomain(domain);err!=nil{return "",fmt.Errorf("домен подключения: %w",err)}
  if err:=validateDomain(probe);err!=nil{return "",fmt.Errorf("probe-домен: %w",err)}
  if domain==probe{return "",fmt.Errorf("домен подключения и probe-домен должны различаться")}
  for _,host:=range []string{domain,probe}{if seen[host]{return "",fmt.Errorf("домен %s повторяется в SNI-профилях",host)};seen[host]=true;hosts=append(hosts,host)}

  if len(cfg.Users)==0{return "",fmt.Errorf("нельзя создавать прокси без пользователей")}
  if (cfg.TLSCertPath=="")!=(cfg.TLSKeyPath==""){return "",fmt.Errorf("нужно указать оба пути TLS certificate и key")}
  if cfg.TLSCertPath!=""&&(!filepath.IsAbs(cfg.TLSCertPath)||!filepath.IsAbs(cfg.TLSKeyPath)){return "",fmt.Errorf("пути TLS должны быть абсолютными")}; if cfg.TLSACMEEmail!="" && (strings.ContainsAny(cfg.TLSACMEEmail,"\r\n\t ") || !strings.Contains(cfg.TLSACMEEmail,"@")) { return "",fmt.Errorf("некорректный ACME email") }
  if cfg.TrafficLogPath!=""&&!filepath.IsAbs(cfg.TrafficLogPath){return "",fmt.Errorf("путь traffic log должен быть абсолютным")}
  if (cfg.ProxySiteDir=="")!=(cfg.ProbeSiteDir==""){return "",fmt.Errorf("нужно указать оба каталога сайтов-заглушек")}
  if cfg.ProxySiteDir!=""&&(!filepath.IsAbs(cfg.ProxySiteDir)||!filepath.IsAbs(cfg.ProbeSiteDir)){return "",fmt.Errorf("пути сайтов-заглушек должны быть абсолютными")}
 }
 var out strings.Builder
 legacy := configs[0].LegacySettings
 protocols := "h1 h2"
 enableHTTP3 := false
 for _, cfg := range configs {
  mode := strings.ToLower(strings.TrimSpace(cfg.CarrierMode))
  if mode != "" && mode != "https" && mode != "quic" && mode != "both" { return "", fmt.Errorf("некорректный carrier mode %q", mode) }
  if mode == "quic" || mode == "both" { enableHTTP3 = true }
 }
 if len(configs) > 0 && configs[0].CarrierMode == "" && legacy != nil && legacy.Server.HTTP3 { enableHTTP3 = true }
 if enableHTTP3 { protocols = "h1 h2 h3" }
 fmt.Fprintf(&out,"{\n\torder forward_proxy first\n\tadmin 127.0.0.1:%d\n\tservers :%d {\n\t\tprotocols %s\n\t}\n",adminPort,port,protocols)
 if legacy != nil && !legacy.Server.AutoHTTPSRedirects { out.WriteString("\tauto_https disable_redirects\n") }
 if configs[0].TrafficLogPath != "" {
  dataDir := filepath.Dir(filepath.Dir(configs[0].TrafficLogPath))
  storageDir := filepath.Join(dataDir, "caddy", "caddy")
  fmt.Fprintf(&out, "\tstorage file_system %s\n", strconv.Quote(storageDir))
 }
 if legacy != nil && legacy.Privacy.ExcludeActivityErrorLog {
  out.WriteString("\tlog {\n\t\texclude http.log.error\n\t\texclude http.handlers.forward_proxy\n\t}\n")
 }
 out.WriteString("}\n\n")
 fmt.Fprintf(&out,":%d, %s {\n\tencode zstd gzip\n",port,strings.Join(hosts,", "))
 for _,cfg:=range configs{if cfg.TLSCertPath!=""{fmt.Fprintf(&out,"\ttls %s %s\n",strconv.Quote(cfg.TLSCertPath),strconv.Quote(cfg.TLSKeyPath))}}
 for i,cfg:=range configs{
  domain:=strings.ToLower(strings.TrimSpace(cfg.Domain));probe:=strings.ToLower(strings.TrimSpace(cfg.ProbeDomain))
  out.WriteString("\troute {\n")
  if panelBasePath!="" {
   // Redirect the exact mount path to its slash-terminated form so relative
   // Vite assets and API requests stay beneath the secret BasePath.
   fmt.Fprintf(&out,"\t\t@np_panel_root_%d {\n\t\t\texpression {http.request.tls.server_name} == %s\n\t\t\tpath %s\n\t\t}\n",i,strconv.Quote(domain),panelBasePath)
   fmt.Fprintf(&out,"\t\tredir @np_panel_root_%d %s/ 308\n",i,panelBasePath)
   fmt.Fprintf(&out,"\t\t@np_panel_%d {\n\t\t\texpression {http.request.tls.server_name} == %s\n\t\t\tpath %s %s/*\n\t\t}\n",i,strconv.Quote(domain),panelBasePath,panelBasePath)
   fmt.Fprintf(&out,"\t\thandle @np_panel_%d {\n\t\t\turi strip_prefix %s\n\t\t\treverse_proxy 127.0.0.1:8787\n\t\t}\n",i,panelBasePath)
  }
  if cfg.ProxySiteDir!="" || (cfg.LegacySettings!=nil && cfg.LegacySettings.Decoy.Mode!="") {
   if cfg.LegacySettings==nil || cfg.LegacySettings.Decoy.Mode=="static" {
    root:=cfg.ProxySiteDir
    if cfg.LegacySettings!=nil && cfg.LegacySettings.Decoy.Root!="" { root=cfg.LegacySettings.Decoy.Root }
    if root!="" { proxyPageExpr:=fmt.Sprintf("{http.request.tls.server_name} == %s && {http.request.method} != \"CONNECT\"",strconv.Quote(domain)); fmt.Fprintf(&out,"\t\t@np_proxy_page_%d expression %s\n\t\thandle @np_proxy_page_%d {\n\t\t\troot * %s\n\t\t\tfile_server\n\t\t}\n",i,strconv.Quote(proxyPageExpr),i,strconv.Quote(root)) }
   } else {
    expr:=fmt.Sprintf("{http.request.tls.server_name} == %s && {http.request.method} != \"CONNECT\"",strconv.Quote(domain))
    fmt.Fprintf(&out,"\t\t@np_proxy_page_%d expression %s\n\t\thandle @np_proxy_page_%d {\n",i,strconv.Quote(expr),i)
    switch cfg.LegacySettings.Decoy.Mode {
    case "reverse_proxy": fmt.Fprintf(&out,"\t\t\treverse_proxy %s\n",strconv.Quote(cfg.LegacySettings.Decoy.Upstream))
    case "redirect": fmt.Fprintf(&out,"\t\t\tredir %s 302\n",strconv.Quote(cfg.LegacySettings.Decoy.Redirect))
    case "respond": out.WriteString("\t\t\trespond \"Not Found\" 404\n")
    default: return "",fmt.Errorf("unsupported legacy decoy mode %q",cfg.LegacySettings.Decoy.Mode)
    }
    out.WriteString("\t\t}\n")
   }
   if cfg.ProbeSiteDir!="" { probePageExpr:=fmt.Sprintf("{http.request.tls.server_name} == %s",strconv.Quote(probe));fmt.Fprintf(&out,"\t\t@np_probe_page_%d expression %s\n\t\thandle @np_probe_page_%d {\n\t\t\troot * %s\n\t\t\tfile_server\n\t\t}\n",i,strconv.Quote(probePageExpr),i,strconv.Quote(cfg.ProbeSiteDir)) }
   proxyConnectExpr:=fmt.Sprintf("{http.request.tls.server_name} == %s && {http.request.method} == \"CONNECT\"",strconv.Quote(domain))
   fmt.Fprintf(&out,"\t\t@np_profile_%d expression %s\n\t\thandle @np_profile_%d {\n\t\t\tforward_proxy {\n",i,strconv.Quote(proxyConnectExpr),i)
  } else {
   expr:=fmt.Sprintf("{http.request.tls.server_name} == %s || {http.request.tls.server_name} == %s",strconv.Quote(domain),strconv.Quote(probe))
   fmt.Fprintf(&out,"\t\t@np_profile_%d expression %s\n\t\thandle @np_profile_%d {\n\t\t\tforward_proxy {\n",i,strconv.Quote(expr),i)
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
  probeDirective := probe
  if cfg.LegacySettings != nil && cfg.LegacySettings.Privacy.ProbeSecret != "" { probeDirective = strconv.Quote(cfg.LegacySettings.Privacy.ProbeSecret) }
  fmt.Fprintf(&out,"\t\t\t\tprobe_resistance %s\n",probeDirective)
  if cfg.TrafficLogPath!=""{fmt.Fprintf(&out,"\t\t\t\ttraffic_log %s\n",strconv.Quote(cfg.TrafficLogPath))}
  if cfg.LegacySettings == nil {
   out.WriteString("\t\t\t\thide_ip\n\t\t\t\thide_via\n\t\t\t\tports 80 443\n")
  } else {
   legacy := cfg.LegacySettings
   if legacy.Privacy.HideIP { out.WriteString("\t\t\t\thide_ip\n") }
   if legacy.Privacy.HideVia { out.WriteString("\t\t\t\thide_via\n") }
   if legacy.PAC.Enabled { fmt.Fprintf(&out,"\t\t\t\tserve_pac %s\n",strconv.Quote(legacy.PAC.Path)) }
   if legacy.Egress.Upstream != "" {
    fmt.Fprintf(&out,"\t\t\t\tupstream %s\n",strconv.Quote(legacy.Egress.Upstream))
   } else {
    if legacy.Egress.TargetPortsMode != "unrestricted" {
     if len(legacy.Egress.TargetPorts)==0 { return "",fmt.Errorf("legacy target ports list is empty") }
     ports:=make([]string,0,len(legacy.Egress.TargetPorts))
     for _,v:=range legacy.Egress.TargetPorts { ports=append(ports,strconv.Itoa(v)) }
     fmt.Fprintf(&out,"\t\t\t\tports %s\n",strings.Join(ports," "))
    }
    denies:=[]string{"0.0.0.0/8","10.0.0.0/8","100.64.0.0/10","127.0.0.0/8","169.254.0.0/16","172.16.0.0/12","192.0.0.0/24","192.0.2.0/24","192.168.0.0/16","198.18.0.0/15","198.51.100.0/24","203.0.113.0/24","224.0.0.0/4","240.0.0.0/4","255.255.255.255/32","::/128","::1/128","64:ff9b:1::/48","100::/64","2001:db8::/32","fc00::/7","fe80::/10","ff00::/8"}
    out.WriteString("\t\t\t\tacl {\n")
    fmt.Fprintf(&out,"\t\t\t\t\tdeny %s\n",strings.Join(denies," "))
    if legacy.Egress.ACLMode=="custom_deny" && len(legacy.Egress.ACLCustom)>0 {
     fmt.Fprintf(&out,"\t\t\t\t\tdeny %s\n",strings.Join(legacy.Egress.ACLCustom," "))
     out.WriteString("\t\t\t\t\tallow all\n")
    } else if legacy.Egress.ACLMode=="allowlist" && len(legacy.Egress.ACLCustom)>0 {
     fmt.Fprintf(&out,"\t\t\t\t\tallow %s\n\t\t\t\t\tdeny all\n",strings.Join(legacy.Egress.ACLCustom," "))
    } else { out.WriteString("\t\t\t\t\tallow all\n") }
    out.WriteString("\t\t\t\t}\n")
   }
   fmt.Fprintf(&out,"\t\t\t\tdial_timeout %s\n\t\t\t\tmax_idle_conns %d\n\t\t\t\tmax_idle_conns_per_host %d\n",legacy.Egress.DialTimeout,legacy.Egress.MaxIdleConns,legacy.Egress.MaxIdleConnsPerHost)
  }
  out.WriteString("\t\t\t}\n\t\t}\n\t}\n")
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
