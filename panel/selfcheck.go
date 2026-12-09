package main

import (
 "context"
 "encoding/json"
 "net"
 "net/http"
 "os"
 "strings"
 "time"
)

type selfCheckItem struct {
 Key string `json:"key"`
 Label string `json:"label"`
 Status string `json:"status"`
 Detail string `json:"detail"`
 CheckedAt string `json:"checked_at"`
}

func (s *server) selfCheck(w http.ResponseWriter,r *http.Request) {
 ctx,cancel:=context.WithTimeout(r.Context(),30*time.Second);defer cancel()
 now:=time.Now().UTC().Format(time.RFC3339)
 checks:=make([]selfCheckItem,0,9)
 add:=func(key,label,status,detail string){checks=append(checks,selfCheckItem{Key:key,Label:label,Status:status,Detail:detail,CheckedAt:now})}

 if err:=(panelServices{manager:s.manager}).Health(ctx);err!=nil { add("manager","Manager Bridge","error","Нет связи с Manager Bridge") } else { add("manager","Manager Bridge","ok","Соединение с Manager Bridge установлено") }
 data,err:=os.ReadFile(s.statusFile)
 var cfg settings
 configOK:=err==nil && json.Unmarshal(data,&cfg)==nil && validDNSName(cfg.Server.Domain) && cfg.Server.ListenPort>0 && cfg.Server.ListenPort<=65535
 if !configOK { add("config","Конфигурация прокси","error","Файл настроек отсутствует, повреждён или содержит некорректные параметры") } else { add("config","Конфигурация прокси","ok","Настройки прочитаны и базовые параметры прошли проверку") }
 service:="unknown";if s.serviceCheck!=nil{service=s.serviceCheck(ctx)}
 if service=="active" { add("caddy","Служба Caddy","ok","naiveproxy-caddy.service активна") } else { add("caddy","Служба Caddy","error","Состояние службы: "+service) }
 if !configOK { add("domain","DNS домена подключения","skipped","Проверка пропущена: конфигурация недоступна");add("probe","DNS Self-SNI","skipped","Проверка пропущена: конфигурация недоступна");add("tls","TLS сертификаты","skipped","Проверка пропущена: конфигурация недоступна");writeJSON(w,http.StatusOK,map[string]any{"checked_at":now,"checks":checks});return }
 lookupCtx,lookupCancel:=context.WithTimeout(ctx,5*time.Second);defer lookupCancel()
 ips,dnsErr:=net.DefaultResolver.LookupIPAddr(lookupCtx,cfg.Server.Domain)
 if dnsErr!=nil||len(ips)==0 { add("domain","DNS домена подключения","error","Домен не разрешается в IP") } else { add("domain","DNS домена подключения","ok",strings.Join(ipStrings(ips),", ")) }
 probe:=strings.TrimSpace(cfg.Privacy.ProbeSecret)
 if configured,listErr:=(panelServices{manager:s.manager}).ListConnections(ctx);listErr==nil&&len(configured)>0&&configured[0].ProbeDomain!=""{probe=configured[0].ProbeDomain}
 if !validDNSName(probe)||strings.EqualFold(probe,cfg.Server.Domain) { add("probe","DNS Self-SNI","error","Домен Probe Resistance не задан или некорректен") } else {
  probeIPs,probeErr:=net.DefaultResolver.LookupIPAddr(lookupCtx,probe)
  if probeErr!=nil||len(probeIPs)==0 { add("probe","DNS Self-SNI","error","Домен Self-SNI не разрешается в IP") } else { add("probe","DNS Self-SNI","ok",strings.Join(ipStrings(probeIPs),", ")) }
 }
 tlsCtx,tlsCancel:=context.WithTimeout(ctx,12*time.Second);defer tlsCancel()
 primary:=inspectConnectionTLS(tlsCtx,cfg.Server.Domain,cfg.Server.ListenPort)
 probeTLS:=connectionDiagnostics{Status:"invalid_target",Domain:probe,Error:"Домен Probe Resistance не задан или некорректен"}
 if validDNSName(probe)&&!strings.EqualFold(probe,cfg.Server.Domain){probeTLS=inspectConnectionTLS(tlsCtx,probe,cfg.Server.ListenPort)}
 if primary.TLSValid&&probeTLS.TLSValid { add("tls","TLS сертификаты","ok","Сертификаты обоих доменов действительны") } else { detail:="Домен подключения: "+primary.Status+"; Self-SNI: "+probeTLS.Status;add("tls","TLS сертификаты","error",detail) }
 writeJSON(w,http.StatusOK,map[string]any{"checked_at":now,"checks":checks,"tls":map[string]any{"connection":primary,"probe":probeTLS}})
}

func ipStrings(addresses []net.IPAddr)[]string{out:=make([]string,0,len(addresses));for _,a:=range addresses{out=append(out,a.IP.String())};return out}
