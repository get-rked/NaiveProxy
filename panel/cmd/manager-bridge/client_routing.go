package main

import (
 "bytes"
 "encoding/json"
 "errors"
 "io"
 "net/netip"
 "os"
 "path/filepath"
 "regexp"
 "strconv"
 "strings"
 "syscall"

 "naiveproxy-panel/internal/routingcatalog"
)

type clientRouteRule struct {
 Action string `json:"action"`
 Kind string `json:"kind"`
 Value string `json:"value"`
 Disabled bool `json:"disabled,omitempty"`
 Comment string `json:"comment,omitempty"`
}

type clientRouting struct {
 preferIPv6, dnsFamilyMismatch bool
 Enabled bool `json:"enabled"`
 DirectRU bool `json:"direct_ru"`
 DirectBY bool `json:"direct_by"`
 DirectLAN bool `json:"direct_lan"`
 BlockAds bool `json:"block_ads"`
 DirectApple bool `json:"direct_apple"`
 BlockTorrent bool `json:"block_torrent"`
 DirectDNS6 string `json:"direct_dns_ipv6"`
 ProxyDNS6 string `json:"proxy_dns_ipv6"`
 ProxyDNS6TLSName string `json:"proxy_dns_ipv6_tls_name"`
 UseDirect6 bool `json:"use_direct_ipv6"`
 PreferProxy6 bool `json:"prefer_proxy_ipv6"`
 DirectDNS string `json:"direct_dns"`
 ProxyDNS string `json:"proxy_dns"`
 ProxyDNSTLSName string `json:"proxy_dns_tls_name"`
 Rules []clientRouteRule `json:"rules"`
 RoutingVersion int `json:"routing_version"`
 SplitDNS bool `json:"split_dns"`
 Sniff bool `json:"sniff"`
 Interval string `json:"interval"`
 Direct []string `json:"direct"`
 Proxy []string `json:"proxy"`
 Reject []string `json:"reject"`
}

func defaultClientRouting() clientRouting {
 return clientRouting{Enabled:true, Interval:"24h", Direct:[]string{}, Proxy:[]string{}, Reject:[]string{}, DirectRU:true, DirectBY:true, DirectLAN:true, BlockAds:true, DirectApple:true, BlockTorrent:true, Sniff:true, SplitDNS:true, DirectDNS:"77.88.8.8", ProxyDNS:"1.1.1.1"}
}

var routingDomain = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]*[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]*[a-z0-9])?)*$`)

// Match values are normalized once, whether read from the legacy lists or
// from the ordered editor. Only validated kinds are emitted into a profile.
func normalizeRoutingValue(raw string) (string,string,error) {
 v:=strings.ToLower(strings.TrimSpace(raw))
 if strings.HasPrefix(v,"as") && len(v)>2 && strings.IndexFunc(v[2:],func(r rune) bool { return r < '0' || r > '9' }) == -1 {
  n,err:=strconv.ParseUint(v[2:],10,32); if err!=nil || n==0 {return "","",errors.New("invalid ASN")}
  return "asn","as"+strconv.FormatUint(n,10),nil
 }
 if ip,err:=netip.ParseAddr(v);err==nil {
  if ip.Zone()!="" {return "","",errors.New("invalid IP zone")}
  return "ip",netip.PrefixFrom(ip,ip.BitLen()).String(),nil
 }
 if ip,err:=netip.ParsePrefix(v);err==nil {return "ip",ip.Masked().String(),nil}
 v=strings.TrimPrefix(v,".")
 if len(v)>100 || !routingDomain.MatchString(v) {return "","",errors.New("invalid domain or IP/CIDR")}
 return "domain",v,nil
}

func (p *clientRouting) validateDNS() error {
 if err:=p.validateIPv6DNS();err!=nil{return err}
 if p.DirectDNS=="" {p.DirectDNS="77.88.8.8"}
 if p.ProxyDNS=="" {p.ProxyDNS="1.1.1.1"}
 for _,value:=range []*string{&p.DirectDNS,&p.ProxyDNS} {
  ip,err:=netip.ParseAddr(strings.TrimSpace(*value))
  if err!=nil || ip.Zone()!="" || ip.IsUnspecified() || ip.IsMulticast() {return errors.New("invalid DNS IP address")}
  *value=ip.Unmap().String()
 }
 // The remote DNS is reached through the server's web-only, public egress.
 proxy,_:=netip.ParseAddr(p.ProxyDNS)
 if proxy.IsPrivate() || proxy.IsLoopback() || proxy.IsLinkLocalUnicast() {return errors.New("proxy DNS must be public")}
 p.ProxyDNSTLSName=strings.ToLower(strings.TrimSpace(p.ProxyDNSTLSName))
 if p.ProxyDNSTLSName!="" && (len(p.ProxyDNSTLSName)>253 || !routingDomain.MatchString(p.ProxyDNSTLSName)) {return errors.New("invalid DNS TLS server name")}
 return nil
}

func (p clientRouting) proxyDNSTLSName() string {
 if p.ProxyDNSTLSName!="" {return p.ProxyDNSTLSName}
 switch p.ProxyDNS {
 case "","1.1.1.1","1.0.0.1","2606:4700:4700::1111","2606:4700:4700::1001":return "cloudflare-dns.com"
 case "8.8.8.8","8.8.4.4","2001:4860:4860::8888","2001:4860:4860::8844":return "dns.google"
 case "9.9.9.9","149.112.112.112","2620:fe::fe","2620:fe::9":return "dns.quad9.net"
 }
 return p.ProxyDNS
}

func (p *clientRouting) validate() error {
 switch p.Interval {case "1h","6h","12h","24h","48h": default: return errors.New("invalid rule set interval")}
 if err:=p.validateDNS();err!=nil{return err}
 seen:=map[string]bool{}
 if p.Rules!=nil {
  if p.RoutingVersion<0||p.RoutingVersion>2{return errors.New("invalid routing version")}
  if len(p.Rules)>100{return errors.New("too many routing rules")}
  if p.RoutingVersion<2 {
   // Previously BlockTorrent was cleared on every table save. Recover the
   // actual choice from the old pinned row, including deliberate deletion.
   p.BlockTorrent=false
   filtered:=make([]clientRouteRule,0,len(p.Rules))
   for _,r:=range p.Rules{if r.Kind=="torrent"&&r.Action=="block"{p.BlockTorrent=true;continue};filtered=append(filtered,r)}
   p.Rules=filtered;p.RoutingVersion=2
  }
  if p.BlockTorrent{p.Sniff=true}
  for i:=range p.Rules {
   r:=&p.Rules[i]
   r.Comment=strings.TrimSpace(r.Comment)
   if len([]rune(r.Comment))>120 || strings.ContainsAny(r.Comment,"\r\n\x00"){return errors.New("invalid comment")}
   switch r.Action {case "direct","proxy","block":default:return errors.New("invalid routing action")}
   switch r.Kind {
   case "domain","ip","asn":
    kind,value,err:=normalizeRoutingValue(r.Value)
    if err!=nil||kind!=r.Kind{return errors.New("invalid rule value")}
    r.Value=value
   case "country":
    r.Value=strings.ToLower(strings.TrimSpace(r.Value))
    if r.Value!="ru"&&r.Value!="by"{return errors.New("unsupported legacy country")}
   case "geo":
    r.Value=strings.ToLower(strings.TrimSpace(r.Value))
    if !routingcatalog.HasGeoIPSet(r.Value)&&(len(r.Value)!=2||r.Value[0]<'a'||r.Value[0]>'z'||r.Value[1]<'a'||r.Value[1]>'z'){return errors.New("invalid GeoIP code")}
   case "geosite":
    r.Value=strings.ToLower(strings.TrimSpace(r.Value))
    if !routingcatalog.HasGeoSite(r.Value){return errors.New("unknown geosite rule set")}
   case "lan","ads","apple","torrent":
    if r.Value!=""{return errors.New("unexpected preset value")}
    if r.Kind=="torrent"{if r.Action=="block"{return errors.New("use BitTorrent switch")};if !r.Disabled {p.Sniff=true}}
   default:return errors.New("invalid routing rule type")
   }
   key:=r.Kind+":"+r.Value
   if seen[key]{return errors.New("duplicate routing rule")};seen[key]=true
  }
  // Old fields are retained for reading existing installations; once the
  // ordered table is saved only its rows are authoritative.
  p.Direct=[]string{};p.Proxy=[]string{};p.Reject=[]string{}
  p.DirectRU=false;p.DirectBY=false;p.DirectLAN=false;p.BlockAds=false;p.DirectApple=false
  return nil
 }
 count:=0
 for _, list:=range []*[]string{&p.Direct,&p.Proxy,&p.Reject} {
  if *list==nil {*list=[]string{}}
  for i,raw:=range *list {
   _,v,err:=normalizeRoutingValue(raw);if err!=nil{return err}
   count++
   if count>60 || seen[v] {return errors.New("too many or duplicate routing rules")}
   seen[v]=true;(*list)[i]=v
  }
 }
 if p.BlockTorrent {p.Sniff=true}
 return nil
}

// A nil Rules field denotes a pre-table configuration; an empty table is a
// deliberate choice and must never silently re-enable deleted presets.
func (p clientRouting) orderedRules() []clientRouteRule {
 if p.Rules!=nil{return p.Rules}
 var result []clientRouteRule
 add:=func(action,kind,value string){result=append(result,clientRouteRule{Action:action,Kind:kind,Value:value})}
 for _,group:=range []struct{action string;values []string}{{"block",p.Reject},{"proxy",p.Proxy},{"direct",p.Direct}}{
  for _,v:=range group.values {kind,value,err:=normalizeRoutingValue(v);if err==nil{add(group.action,kind,value)}}
 }
 if p.BlockAds{add("block","ads","")}
 if p.DirectLAN{add("direct","lan","")}
 if p.DirectApple{add("direct","apple","")}
 if p.DirectRU{add("direct","country","ru")}
 if p.DirectBY{add("direct","country","by")}
 return result
}

func decodeClientRouting(r io.Reader) (clientRouting,error) {
 p:=defaultClientRouting()
 d:=json.NewDecoder(r);d.DisallowUnknownFields()
 if err:=d.Decode(&p);err!=nil {return p,err}
 if d.Decode(new(any))!=io.EOF {return p,errors.New("trailing routing data")}
 return p,p.validate()
}

func (b bridge) clientRoutingPath() string {
 if b.subscriptionFile=="" {return ""}
 return filepath.Join(filepath.Dir(b.subscriptionFile),"client-routing.json")
}

func (b bridge) readClientRouting() (clientRouting,error) {
 path:=b.clientRoutingPath()
 if path=="" {return defaultClientRouting(),nil}
 fd,err:=syscall.Open(path,syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW|syscall.O_NONBLOCK,0)
 if errors.Is(err,os.ErrNotExist) {return defaultClientRouting(),nil}
 if err!=nil {return clientRouting{},err}
 f:=os.NewFile(uintptr(fd),path);defer f.Close()
 info,err:=f.Stat()
 if err!=nil || !info.Mode().IsRegular() || info.Mode().Perm()!=0600 {return clientRouting{},errors.New("unsafe routing file")}
 stat,ok:=info.Sys().(*syscall.Stat_t)
 if !ok || (os.Geteuid()==0 && stat.Uid!=0) {return clientRouting{},errors.New("unsafe routing owner")}
 if info.Size()>96<<10 {return clientRouting{},errors.New("routing file too large")}
 return decodeClientRouting(f)
}

func (b bridge) updateClientRouting(req request) response {
 p,err:=decodeClientRouting(bytes.NewReader(req.Payload))
 if err!=nil {return response{Error:"invalid client routing settings"}}
 path:=b.clientRoutingPath()
 if path=="" {return response{Error:"routing storage unavailable"}}
 encoded,err:=json.Marshal(p)
 if err!=nil || len(encoded)+1>96<<10 {return response{Error:"routing settings too large"}}
 dir:=filepath.Dir(path)
 info,err:=os.Lstat(dir)
 if err!=nil || !info.IsDir() || info.Mode().Perm()&0022!=0 {return response{Error:"unsafe routing storage"}}
 f,err:=os.CreateTemp(dir,".client-routing-*")
 if err!=nil {return response{Error:"routing settings could not be saved"}}
 defer os.Remove(f.Name());defer f.Close()
 if err=f.Chmod(0600);err==nil {_,err=f.Write(append(encoded,10))}
 if err==nil {err=f.Sync()}
 if err==nil {err=f.Close()}
 if err==nil {err=os.Rename(f.Name(),path)}
 if err!=nil {return response{Error:"routing settings could not be saved"}}
 return response{OK:true,Data:p}
}

func routingMatches(list []string) []map[string]any {
 var domains,ips,asns []string
 for _,v:=range list {
  if strings.Contains(v,"/") {ips=append(ips,v)} else if strings.HasPrefix(v,"as") {
   if n,err:=strconv.ParseUint(v[2:],10,32);err==nil && n>0 {asns=append(asns,"asn-"+strconv.FormatUint(n,10));continue}
   domains=append(domains,v)
  } else {domains=append(domains,v)}
 }
 var matches []map[string]any
 if len(domains)>0 {matches=append(matches,map[string]any{"domain_suffix":domains})}
 if len(ips)>0 {matches=append(matches,map[string]any{"ip_cidr":ips})}
 if len(asns)>0 {matches=append(matches,map[string]any{"rule_set":asns})}
 return matches
}

// Country codes use their country-code domain suffix as well as GeoIP.
// The existing Russian/Belarusian IDN aliases and UK ccTLD are preserved.
func countryDomainSuffixes(code string) []string {
 switch code {
 case "ru": return []string{"ru","su","xn--p1ai"}
 case "by": return []string{"by","xn--90ais"}
 case "gb": return []string{"uk","gb"}
 }
 if len(code)==2 && code[0]>='a' && code[0]<='z' && code[1]>='a' && code[1]<='z' {return []string{code}}
 return nil
}

func applyClientRouting(config map[string]any,p clientRouting,uot bool) {
 route:=config["route"].(map[string]any)
 route["default_domain_resolver"]="remote-dns"
 if p.preferIPv6 {config["dns"].(map[string]any)["strategy"]="prefer_ipv6"}
 if !p.Enabled {return}
 dns:=config["dns"].(map[string]any)
 var rules,dnsRules,addressDNSRules,sets []any
 var rows []clientRouteRule
 for _,row:=range p.orderedRules() {
  if !row.Disabled {rows=append(rows,row)}
 }
 hasTorrent:=p.BlockTorrent
 for _,r:=range rows {
  if r.Kind=="torrent"{hasTorrent=true}
 }
 if p.Sniff||hasTorrent {rules=append(rules,map[string]any{"action":"sniff"})}
 rules=append(rules,map[string]any{"port":53,"action":"hijack-dns"})
 if p.Sniff||hasTorrent {rules=append(rules,map[string]any{"protocol":"dns","action":"hijack-dns"})}
 localSuffixes:=[]string{"local","localhost","home.arpa"}
 setTags:=map[string]bool{}
 addSet:=func(tag,path string) {
  if setTags[tag]{return};setTags[tag]=true
  item:=map[string]any{"type":"remote","tag":tag,"format":"binary","url":"https://cdn.jsdelivr.net/gh/MetaCubeX/meta-rules-dat@sing/geo/"+path+".srs","http_client":"rules-http","update_interval":p.Interval}
  if strings.HasPrefix(tag,"geo-") {code:=strings.TrimPrefix(tag,"geo-");if routingcatalog.HasGeoIPSet(code){item["url"]="https://cdn.jsdelivr.net/gh/Loyalsoldier/geoip@release/srs/"+code+".srs"}else{item["format"]="source";item["url"]="https://geo.invalid/"+tag+".json"}}
  if strings.HasPrefix(tag,"asn-"){item["format"]="source";item["url"]="https://geo.invalid/"+tag+".json"}
  sets=append(sets,item)
 }
 clone:=func(m map[string]any)map[string]any{n:=map[string]any{};for k,v:=range m{n[k]=v};return n}
 addRoute:=func(m map[string]any,action string){
  if action=="block"{m["action"]="reject"}else{
   m["action"]="route";m["outbound"]="direct"
   if action=="proxy"{m["outbound"]="naive-out";if !uot{reject:=clone(m);delete(reject,"outbound");reject["network"]="udp";reject["action"]="reject";rules=append(rules,reject)}}
  }
  rules=append(rules,m)
 }
 addDNS:=func(m map[string]any,action,server string,address bool){
  if address {
   // DNS can only match address-based rules after obtaining a response.
   // Preserve the order of the address rules within that evaluation phase.
   if !p.SplitDNS{return}
   m["match_response"]=true
   m["query_type"]=[]string{"A","AAAA"}
   switch action {case "block":m["action"]="reject";case "proxy":m["action"]="respond";case "direct":m["action"]="route";m["server"]="direct-dns"}
   addressDNSRules=append(addressDNSRules,m)
   return
  }
  if action=="block"{m["action"]="reject"}else{
   m["action"]="route";m["server"]="remote-dns"
   if action=="direct"&&p.SplitDNS{m["server"]="direct-dns";if server!=""{m["server"]=server}}
  }
  dnsRules=append(dnsRules,m)
 }
 emit:=func(r clientRouteRule){
  // Separate domain and address predicates: sing-box otherwise ANDs fields.
  match:=func(m map[string]any,address bool,server string){addDNS(clone(m),r.Action,server,address);addRoute(m,r.Action)}
  geoIP:=func(code string){tag:="geo-"+code;addSet(tag,"geoip/"+code);match(map[string]any{"rule_set":[]string{tag}},true,"")}
  geoSite:=func(code string){tag:="geosite-"+code;addSet(tag,"geosite/"+code);match(map[string]any{"rule_set":[]string{tag}},false,"")}
  appleIP:=func(){match(map[string]any{"ip_cidr":[]string{"17.0.0.0/8","2403:300::/32","2620:149::/32","2a01:b740::/32"}},true,"")}
  switch r.Kind {
  case "domain":match(map[string]any{"domain_suffix":[]string{r.Value}},false,"")
  case "ip":match(map[string]any{"ip_cidr":[]string{r.Value}},true,"")
  case "asn":
   tag:="asn-"+strings.TrimPrefix(r.Value,"as");addSet(tag,"")
   match(map[string]any{"rule_set":[]string{tag}},true,"")
  case "country":
   match(map[string]any{"domain_suffix":countryDomainSuffixes(r.Value)},false,"")
   geoIP(r.Value)
  case "geo":
   if r.Value=="private"{match(map[string]any{"domain_suffix":localSuffixes},false,"bootstrap-dns");addRoute(map[string]any{"ip_is_private":true},r.Action);break}
   if suffixes:=countryDomainSuffixes(r.Value);len(suffixes)>0 {match(map[string]any{"domain_suffix":suffixes},false,"")} else if routingcatalog.HasGeoSite(r.Value){geoSite(r.Value)}
   geoIP(r.Value)
  case "geosite":
   geoSite(r.Value)
   if r.Value=="apple"{appleIP()}else if r.Value!="private"&&routingcatalog.HasGeoIPSet(r.Value){geoIP(r.Value)}
  case "lan":
   match(map[string]any{"domain_suffix":localSuffixes},false,"bootstrap-dns")
   addRoute(map[string]any{"ip_is_private":true},r.Action)
  case "ads":
   addSet("ads","geosite/category-ads-all")
   match(map[string]any{"rule_set":[]string{"ads"}},false,"")
  case "apple":
   addSet("apple","geosite/apple")
   match(map[string]any{"rule_set":[]string{"apple"}},false,"")
   // Apple publishes these owned network ranges for services and APNs:
   // https://support.apple.com/en-us/101555 (Firewalls).
   appleIP()
  case "torrent":
   // Match the sniffed peer protocol, not HTTP(S) sites or tracker DNS.
   // Explicit administrator domain/geosite rules remain independent.
   addRoute(map[string]any{"protocol":"bittorrent"},r.Action)
  }
 }
 // Apply the selected torrent block before the ordered administrator rules.
 // Do not emit Clash mode conditions: every connection must follow the
 // configured table regardless of any previously cached client mode.
 if p.BlockTorrent{emit(clientRouteRule{Action:"block",Kind:"torrent"})}
 rules=append(rules,map[string]any{"action":"resolve"})
 // Group only consecutive, identical predicates and actions. Changing the
 // order or joining different fields would change first-match semantics.
 for i:=0;i<len(rows); {
  r:=rows[i]
  i++
  if r.Kind!="domain" && r.Kind!="ip" {emit(r);continue}
  values:=[]string{r.Value}
  for i<len(rows) && rows[i].Kind==r.Kind && rows[i].Action==r.Action {
   values=append(values,rows[i].Value)
   i++
  }
  key:="domain_suffix"
  if r.Kind=="ip" {key="ip_cidr"}
  m:=map[string]any{key:values}
  addDNS(clone(m),r.Action,"",r.Kind=="ip")
  addRoute(m,r.Action)
 }
 if len(addressDNSRules)>0 {
  dnsRules=append(dnsRules,map[string]any{"query_type":[]string{"A","AAAA"},"action":"evaluate","server":"remote-dns"})
  dnsRules=append(dnsRules,addressDNSRules...)
  dnsRules=append(dnsRules,map[string]any{"query_type":[]string{"A","AAAA"},"match_response":true,"action":"respond"})
 }
 if len(sets)>0 {
  route["rule_set"]=sets
  // A fresh tunnel has no cached sets. Bootstrap only rule downloads
  // with the native dialer and local DNS, independently of naive-out.
  config["http_clients"]=[]any{map[string]any{"tag":"rules-http","domain_resolver":"bootstrap-dns"}}
  route["default_http_client"]="rules-http"
 }
 if !uot {rules=append(rules,map[string]any{"network":"udp","action":"reject"})}
 route["rules"]=rules
 dns["rules"]=dnsRules
 config["experimental"]=map[string]any{"cache_file":map[string]any{"enabled":true}}
}

// Compile the draft with synthetic credentials. Never open a user's exports
// or subscription tokens for a preview, and never write the draft to disk.
func (b bridge) previewRouting(req request) response {
 p,err:=decodeClientRouting(bytes.NewReader(req.Payload))
 if err!=nil {return response{Error:"invalid routing draft"}}
 p,err=b.egressDNS(p);if err!=nil{return response{Error:"cannot read egress DNS settings"}}
 snapshot,_:=b.readSnapshot()
 profile,err:=compileSubscription("naive+https://preview:example@proxy.invalid:443",p,snapshot.Server.UOT,snapshot.Server.TFO,snapshot.Server.Client)
 if err!=nil {return response{Error:"cannot compile routing draft"}}
 var result struct{
  Route json.RawMessage `json:"route"`
  DNS json.RawMessage `json:"dns"`
 }
 if json.Unmarshal([]byte(profile),&result)!=nil {return response{Error:"invalid preview"}}
 return response{OK:true,Data:result}
}
