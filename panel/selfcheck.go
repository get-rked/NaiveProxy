package main

import (
 "context"
 "crypto/tls"
 "encoding/json"
 "fmt"
 "net"
 "net/http"
 "net/url"
 "os/exec"
 "os"
 "strconv"
 "strings"
 "time"
)

type selfCheckItem struct { Key string `json:"key"`; Label string `json:"label"`; Status string `json:"status"`; Detail string `json:"detail"`; CheckedAt string `json:"checked_at"` }

func (s *server) selfCheck(w http.ResponseWriter,r *http.Request){
 ctx,cancel:=context.WithTimeout(r.Context(),45*time.Second);defer cancel()
 now:=time.Now().UTC().Format(time.RFC3339);checks:=make([]selfCheckItem,0,14)
 add:=func(key,label,status,detail string){checks=append(checks,selfCheckItem{Key:key,Label:label,Status:status,Detail:detail,CheckedAt:now})}
 if err:=(panelServices{manager:s.manager}).Health(ctx);err!=nil{add("manager","Manager Bridge","error","Нет связи с Manager Bridge")}else{add("manager","Manager Bridge","ok","Соединение с Manager Bridge установлено")}
 addUnit:=func(key,label,unit string){state:=systemdUnitState(ctx,unit);if state=="active"{add(key,label,"ok",unit+" активна")}else{add(key,label,"error","Состояние службы: "+state)}}
 addUnit("panel","Панель управления","naiveproxy-panel.service")
 addUnit("bridge","Служба Manager Bridge","naiveproxy-manager-bridge.service")
 addUnit("caddy","Служба Caddy","naiveproxy-caddy.service")
 data,err:=os.ReadFile(s.statusFile);var cfg settings
 configOK:=err==nil&&json.Unmarshal(data,&cfg)==nil&&validDNSName(cfg.Server.Domain)&&cfg.Server.ListenPort>0&&cfg.Server.ListenPort<=65535
 if !configOK{add("config","Конфигурация прокси","error","Файл настроек отсутствует, повреждён или содержит некорректные параметры");add("caddy_config","Проверка Caddyfile","skipped","Проверка пропущена: настройки прокси недоступны");add("domain","DNS домена подключения","skipped","Проверка пропущена: настройки прокси недоступны");add("probe","DNS Self-SNI","skipped","Проверка пропущена: настройки прокси недоступны");add("tls","TLS сертификаты","skipped","Проверка пропущена: настройки прокси недоступны");add("h2","HTTP/2 ALPN","skipped","Проверка пропущена: настройки прокси недоступны");add("h3","HTTP/3 UDP","skipped","Проверка пропущена: настройки прокси недоступны");writeJSON(w,http.StatusOK,map[string]any{"checked_at":now,"checks":checks});return}
 add("config","Конфигурация прокси","ok","Основные параметры прокси корректны")
 upstream:=strings.TrimSpace(cfg.Egress.Upstream)
 if upstream=="" { add("upstream","Upstream","skipped","Прямое подключение без дополнительного upstream") } else if err:=checkUpstreamReachable(ctx,upstream);err!=nil { add("upstream","Upstream","error","Не удалось подключиться к настроенному upstream") } else { add("upstream","Upstream","ok","TCP-соединение с upstream установлено") }
 if err:=(panelServices{manager:s.manager}).ValidateCaddyConfig(ctx);err!=nil{add("caddy_config","Проверка Caddyfile","error","Caddy не принял текущую конфигурацию")}else{add("caddy_config","Проверка Caddyfile","ok","Caddyfile прошёл проверку конфигурации")}
 lookupCtx,lookupCancel:=context.WithTimeout(ctx,5*time.Second);defer lookupCancel()
 ips,dnsErr:=net.DefaultResolver.LookupIPAddr(lookupCtx,cfg.Server.Domain)
 if dnsErr!=nil||len(ips)==0{add("domain","DNS домена подключения","error","Домен не разрешается в IP")}else{add("domain","DNS домена подключения","ok",strings.Join(ipStrings(ips),", "))}
 probe:=strings.TrimSpace(cfg.Privacy.ProbeSecret)
 if configured,listErr:=(panelServices{manager:s.manager}).ListConnections(ctx);listErr==nil&&len(configured)>0&&strings.TrimSpace(configured[0].ProbeDomain)!=""{probe=strings.TrimSpace(configured[0].ProbeDomain)}
 if !validDNSName(probe)||strings.EqualFold(probe,cfg.Server.Domain){add("probe","DNS Self-SNI","error","Домен Probe Resistance не задан или некорректен")}else{probeIPs,probeErr:=net.DefaultResolver.LookupIPAddr(lookupCtx,probe);if probeErr!=nil||len(probeIPs)==0{add("probe","DNS Self-SNI","error","Домен Self-SNI не разрешается в IP")}else{add("probe","DNS Self-SNI","ok",strings.Join(ipStrings(probeIPs),", "))}}
 tlsCtx,tlsCancel:=context.WithTimeout(ctx,12*time.Second);defer tlsCancel()
 primary:=inspectConnectionTLS(tlsCtx,cfg.Server.Domain,cfg.Server.ListenPort)
 probeTLS:=connectionDiagnostics{Status:"invalid_target",Domain:probe,Error:"Домен Probe Resistance не задан или некорректен"}
 if validDNSName(probe)&&!strings.EqualFold(probe,cfg.Server.Domain){probeTLS=inspectConnectionTLS(tlsCtx,probe,cfg.Server.ListenPort)}
 if primary.TLSValid&&probeTLS.TLSValid{add("tls","TLS сертификаты","ok","Сертификаты обоих доменов действительны")}else{add("tls","TLS сертификаты","error","Домен подключения: "+primary.Status+"; Self-SNI: "+probeTLS.Status)}
 h2Ctx,h2Cancel:=context.WithTimeout(ctx,5*time.Second);defer h2Cancel()
 if err:=checkHTTP2ALPN(h2Ctx,cfg.Server.Domain,cfg.Server.ListenPort);err!=nil{add("h2","HTTP/2 ALPN","error","Сервер не подтвердил протокол h2")}else{add("h2","HTTP/2 ALPN","ok","TLS согласовал протокол h2")}
 if cfg.Server.HTTP3{if udpPortListening(ctx,cfg.Server.ListenPort){add("h3","HTTP/3 UDP","ok","Обнаружен UDP listener на порту "+strconv.Itoa(cfg.Server.ListenPort))}else{add("h3","HTTP/3 UDP","warning","UDP listener не обнаружен на порту "+strconv.Itoa(cfg.Server.ListenPort))}}else{add("h3","HTTP/3 UDP","skipped","HTTP/3 отключён в настройках")}
 writeJSON(w,http.StatusOK,map[string]any{"checked_at":now,"checks":checks,"tls":map[string]any{"connection":primary,"probe":probeTLS}})
}
func systemdUnitState(parent context.Context,unit string)string{ctx,cancel:=context.WithTimeout(parent,3*time.Second);defer cancel();out,err:=exec.CommandContext(ctx,"systemctl","is-active",unit).Output();if err!=nil{v:=strings.TrimSpace(string(out));if v!=""{return v};if ctx.Err()!=nil{return "unknown"};return "inactive"};return strings.TrimSpace(string(out))}
func checkHTTP2ALPN(parent context.Context,domain string,port int)error{ctx,cancel:=context.WithTimeout(parent,5*time.Second);defer cancel();d:=net.Dialer{Timeout:4*time.Second};conn,err:=d.DialContext(ctx,"tcp",net.JoinHostPort(domain,strconv.Itoa(port)));if err!=nil{return err};defer conn.Close();tc:=tls.Client(conn,&tls.Config{ServerName:domain,MinVersion:tls.VersionTLS12,NextProtos:[]string{"h2"}});if err=tc.HandshakeContext(ctx);err!=nil{return err};if tc.ConnectionState().NegotiatedProtocol!="h2"{return fmt.Errorf("HTTP/2 ALPN was not negotiated")};return nil}
func udpPortListening(parent context.Context,port int)bool{ctx,cancel:=context.WithTimeout(parent,3*time.Second);defer cancel();out,err:=exec.CommandContext(ctx,"ss","-H","-lun").Output();if err!=nil{return false};needle:=":"+strconv.Itoa(port);for _,line:=range strings.Split(string(out),"\n"){fields:=strings.Fields(line);if len(fields)>=5&&strings.HasSuffix(fields[len(fields)-2],needle){return true}};return false}
func ipStrings(addresses []net.IPAddr)[]string{out:=make([]string,0,len(addresses));for _,a:=range addresses{out=append(out,a.IP.String())};return out}

func checkUpstreamReachable(parent context.Context,raw string)error{
 u,err:=url.Parse(raw);if err!=nil||u.Hostname()==""{return fmt.Errorf("invalid upstream URL")}
 scheme:=strings.ToLower(u.Scheme);port:=u.Port()
 switch scheme {
 case "https": if port==""{port="443"}
 case "http": if u.Hostname()!="127.0.0.1"{return fmt.Errorf("plain HTTP upstream must use loopback")};if port==""{port="80"}
 case "socks5": if u.Hostname()!="127.0.0.1"{return fmt.Errorf("SOCKS5 upstream must use loopback")};if port==""{port="1080"}
 default:return fmt.Errorf("unsupported upstream scheme")
 }
 portNumber,err:=strconv.Atoi(port);if err!=nil||portNumber<1||portNumber>65535{return fmt.Errorf("invalid upstream port")}
 ctx,cancel:=context.WithTimeout(parent,4*time.Second);defer cancel()
 conn,err:=(&net.Dialer{Timeout:3*time.Second}).DialContext(ctx,"tcp",net.JoinHostPort(u.Hostname(),strconv.Itoa(portNumber)))
 if err!=nil{return err};return conn.Close()
}
