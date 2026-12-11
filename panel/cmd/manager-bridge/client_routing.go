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
)

type clientRouting struct {
 Enabled bool `json:"enabled"`
 DirectRU bool `json:"direct_ru"`
 DirectBY bool `json:"direct_by"`
 DirectLAN bool `json:"direct_lan"`
 BlockAds bool `json:"block_ads"`
 SplitDNS bool `json:"split_dns"`
 Sniff bool `json:"sniff"`
 Interval string `json:"interval"`
 Direct []string `json:"direct"`
 Proxy []string `json:"proxy"`
 Reject []string `json:"reject"`
}

func defaultClientRouting() clientRouting {
 return clientRouting{Enabled:true, Interval:"24h", Direct:[]string{}, Proxy:[]string{}, Reject:[]string{}, DirectRU:true, DirectBY:true, DirectLAN:true, Sniff:true, SplitDNS:true}
}

var routingDomain = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]*[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]*[a-z0-9])?)*$`)

func (p *clientRouting) validate() error {
 switch p.Interval {case "1h","6h","12h","24h","48h": default: return errors.New("invalid rule set interval")}
 seen:=map[string]bool{}
 count:=0
 for _, list:=range []*[]string{&p.Direct,&p.Proxy,&p.Reject} {
  if *list==nil {*list=[]string{}}
  for i, raw:=range *list {
   v:=strings.ToLower(strings.TrimSpace(raw))
   if strings.HasPrefix(v,"as") && len(v)>2 && strings.IndexFunc(v[2:],func(r rune) bool { return r < '0' || r > '9' }) == -1 {
    n,err:=strconv.ParseUint(v[2:],10,32); if err!=nil || n==0 {return errors.New("invalid ASN")}; v="as"+strconv.FormatUint(n,10)
   } else if ip,err:=netip.ParseAddr(v);err==nil {
    v=netip.PrefixFrom(ip,ip.BitLen()).String()
   } else if ip,err:=netip.ParsePrefix(v);err==nil {
    v=ip.Masked().String()
   } else {
    v=strings.TrimPrefix(v,".")
    if len(v)>100 || !routingDomain.MatchString(v) {return errors.New("invalid domain or IP/CIDR")}
   }
   count++
   if count>60 || seen[v] {return errors.New("too many or duplicate routing rules")}
   seen[v]=true
   (*list)[i]=v
  }
 }
 return nil
}

func decodeClientRouting(r io.Reader) (clientRouting,error) {
 var p clientRouting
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
 return decodeClientRouting(io.LimitReader(f,16384))
}

func (b bridge) updateClientRouting(req request) response {
 p,err:=decodeClientRouting(bytes.NewReader(req.Payload))
 if err!=nil {return response{Error:"invalid client routing settings"}}
 path:=b.clientRoutingPath()
 if path=="" {return response{Error:"routing storage unavailable"}}
 dir:=filepath.Dir(path)
 info,err:=os.Lstat(dir)
 if err!=nil || !info.IsDir() || info.Mode().Perm()&0022!=0 {return response{Error:"unsafe routing storage"}}
 f,err:=os.CreateTemp(dir,".client-routing-*")
 if err!=nil {return response{Error:"routing settings could not be saved"}}
 defer os.Remove(f.Name());defer f.Close()
 if err=f.Chmod(0600);err==nil {err=json.NewEncoder(f).Encode(p)}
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

func applyClientRouting(config map[string]any,p clientRouting) {
 route:=config["route"].(map[string]any)
 route["default_domain_resolver"]="remote-dns"
 if !p.Enabled {return}
 dns:=config["dns"].(map[string]any)
 var rules []any
 var dnsRules []any
 if p.Sniff {rules=append(rules,map[string]any{"action":"sniff"})}
 rules=append(rules,map[string]any{"port":53,"action":"hijack-dns"})
 if p.Sniff {rules=append(rules,map[string]any{"protocol":"dns","action":"hijack-dns"})}
 rules=append(rules,
  map[string]any{"clash_mode":"Direct","action":"route","outbound":"direct"},
  map[string]any{"clash_mode":"Global","network":"udp","action":"reject"},
  map[string]any{"clash_mode":"Global","action":"route","outbound":"naive-out"})
 // Global always uses encrypted DNS through Naive. Direct uses Yandex,
 // except local names which can only be resolved by the local network.
 dnsRules=append(dnsRules,map[string]any{"clash_mode":"Global","action":"route","server":"remote-dns"})
 localSuffixes:=[]string{"local","localhost","home.arpa"}
 if p.DirectLAN {dnsRules=append(dnsRules,map[string]any{"clash_mode":"Direct","domain_suffix":localSuffixes,"action":"route","server":"bootstrap-dns"})}
 dnsRules=append(dnsRules,map[string]any{"clash_mode":"Direct","action":"route","server":"direct-dns"})
 var addressDNSRules []any
 var sets []any
 // Resolve domain destinations before IP/ASN matching; use the configured DNS routing.
 rules=append(rules,map[string]any{"action":"resolve"})
 addCustom:=func(list []string,out string) {
  for _,m:=range routingMatches(list) {
  if tags,ok:=m["rule_set"].([]string);ok {
   for _,tag:=range tags {
    // The public subscription handler replaces this internal placeholder with a
    // real HTTPS URL on our server, or rejects the profile if the ASN is absent.
    sets=append(sets,map[string]any{"type":"remote","tag":tag,"format":"source","url":"https://geo.invalid/"+tag+".json","http_client":"rules-http","update_interval":p.Interval})
   }
  }
  if out=="reject" {m["action"]="reject"} else {
   m["action"]="route";m["outbound"]=out
   if out=="naive-out" {reject:=map[string]any{};for k,v:=range m {if k!="action" && k!="outbound" {reject[k]=v}};reject["network"]="udp";reject["action"]="reject";rules=append(rules,reject)}
  }
  rules=append(rules,m)
  if domains,ok:=m["domain_suffix"];ok {
   if out=="reject" {dnsRules=append(dnsRules,map[string]any{"domain_suffix":domains,"action":"reject"})} else if out=="naive-out" || p.SplitDNS {
    server:="remote-dns";if out=="direct" {server="direct-dns"}
    dnsRules=append(dnsRules,map[string]any{"domain_suffix":domains,"action":"route","server":server})
   }
  } else if p.SplitDNS {
   // Address-only rules require a DNS response before they can be matched.
   match:=map[string]any{"match_response":true}
   for _,key:=range []string{"ip_cidr","rule_set"} {if value,ok:=m[key];ok {match[key]=value}}
   switch out {case "reject":match["action"]="reject";case "naive-out":match["action"]="respond";case "direct":match["action"]="route";match["server"]="direct-dns"}
   addressDNSRules=append(addressDNSRules,match)
  }
  }
 }
 addCustom(p.Reject,"reject");addCustom(p.Proxy,"naive-out");addCustom(p.Direct,"direct")
 if p.DirectLAN {
  rules=append(rules,map[string]any{"ip_is_private":true,"action":"route","outbound":"direct"},map[string]any{"domain_suffix":[]string{"local","localhost","home.arpa"},"action":"route","outbound":"direct"})
  if p.SplitDNS {dnsRules=append(dnsRules,map[string]any{"domain_suffix":[]string{"local","localhost","home.arpa"},"action":"route","server":"bootstrap-dns"})}
 }
 addSet:=func(tag,path string) {
  item:=map[string]any{"type":"remote","tag":tag,"format":"binary","url":"https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/sing/geo/"+path+".srs","update_interval":p.Interval}
  if tag=="geo-ru" || tag=="geo-by" {item["url"]="https://cdn.jsdelivr.net/gh/Loyalsoldier/geoip@release/srs/"+strings.TrimPrefix(tag,"geo-")+".srs"}
  item["http_client"]="rules-http"
  sets=append(sets,item)
 }
 if p.BlockAds {addSet("ads","geosite/category-ads-all");rules=append(rules,map[string]any{"rule_set":"ads","action":"reject"});dnsRules=append(dnsRules,map[string]any{"rule_set":"ads","action":"reject"})}
 var suffixes,tags []string
 if p.DirectRU {suffixes=append(suffixes,"ru","su","xn--p1ai");tags=append(tags,"geo-ru");addSet("geo-ru","geoip/ru")}
 if p.DirectBY {suffixes=append(suffixes,"by","xn--90ais");tags=append(tags,"geo-by");addSet("geo-by","geoip/by")}
 if len(suffixes)>0 {
  rules=append(rules,map[string]any{"domain_suffix":suffixes,"action":"route","outbound":"direct"})
  if p.SplitDNS {dnsRules=append(dnsRules,map[string]any{"domain_suffix":suffixes,"action":"route","server":"direct-dns"})}
 }
 if len(tags)>0 {
  rules=append(rules,map[string]any{"rule_set":tags,"action":"route","outbound":"direct"})
  if p.SplitDNS {addressDNSRules=append(addressDNSRules,map[string]any{"match_response":true,"rule_set":tags,"action":"route","server":"direct-dns"})}
 }
 if p.SplitDNS && len(addressDNSRules)>0 {
  // Unknown names are queried through Cloudflare first. Only addresses
  // selected for Direct are looked up again using Yandex DNS.
  dnsRules=append(dnsRules,map[string]any{"query_type":[]string{"A","AAAA"},"action":"evaluate","server":"remote-dns"})
  for _,rule:=range addressDNSRules {
   rule.(map[string]any)["query_type"]=[]string{"A","AAAA"}
   dnsRules=append(dnsRules,rule)
  }
  dnsRules=append(dnsRules,map[string]any{"query_type":[]string{"A","AAAA"},"match_response":true,"action":"respond"})
 }
 if len(sets)>0 {
  route["rule_set"]=sets
  config["http_clients"]=[]any{map[string]any{"tag":"rules-http","detour":"naive-out"}};route["default_http_client"]="rules-http"
 }
 rules=append(rules,map[string]any{"network":"udp","action":"reject"})
 route["rules"]=rules
 dns["rules"]=dnsRules
 config["experimental"]=map[string]any{"cache_file":map[string]any{"enabled":true},"clash_api":map[string]any{"default_mode":"Rule"}}
}
