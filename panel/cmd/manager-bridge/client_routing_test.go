package main

import (
 "naiveproxy-panel/internal/clientconfig"
 "encoding/json"
 "os"
 "path/filepath"
 "reflect"
 "strings"
 "testing"
)

func TestClientRoutingSettingsAndProfiles(t *testing.T) {
 b:=bridge{subscriptionFile:filepath.Join(t.TempDir(),"subscriptions.json")}
 defaults,err:=b.readClientRouting()
 if err!=nil || !defaults.Enabled || !defaults.DirectRU || !defaults.DirectBY || !defaults.DirectLAN || !defaults.BlockAds || !defaults.DirectApple || !defaults.BlockTorrent || !defaults.Sniff || !defaults.SplitDNS {t.Fatalf("routing and built-in direct rules must be enabled by default: %+v %v",defaults,err)}
 p:=defaults;p.Enabled=true;p.BlockAds=true;p.Direct=[]string{"Example.ORG","192.0.2.1"};p.Proxy=[]string{"example.com"};p.Reject=[]string{"ads.example.net"}
 payload,_:=json.Marshal(p)
 if r:=b.updateClientRouting(request{Payload:payload});!r.OK {t.Fatalf("save failed: %+v",r)}
 p,err=b.readClientRouting();if err!=nil || p.Direct[0]!="example.org" || p.Direct[1]!="192.0.2.1/32" {t.Fatalf("invalid saved settings: %+v %v",p,err)}
 {
  config,err:=singBoxSubscriptionWithRouting("naive+https://alice:dummy-password@proxy.example.com:443",p)
  if err!=nil {t.Fatal(err)}
  for _,expected:=range []string{"default_domain_resolver","bootstrap-dns","geo-ru","geo-by","category-ads-all","geosite/apple.srs","bittorrent","example.org","192.0.2.1/32","cache_file"} {
   if !strings.Contains(config,expected){t.Fatalf("missing %s",expected)}
  }
  assertRuleOnlyProfile(t,config)
  if !strings.Contains(config,"http_clients") || !strings.Contains(config,"rules-http") || strings.Contains(config,"download_detour") {t.Fatal("incorrect 1.14 HTTP client")}
  disabled:=defaults;disabled.Enabled=false
  off,err:=singBoxSubscriptionWithRouting("naive+https://alice:dummy-password@proxy.example.com:443",disabled);if err!=nil {t.Fatal(err)}
  assertRuleOnlyProfile(t,off)
  if strings.Contains(off,"rule_set") || strings.Contains(off,"http_clients") {t.Fatal("disabled routing must not download rules")}
  if dir:=os.Getenv("SING_BOX_TEST_CONFIG_DIR");dir!="" {
   if err:=os.WriteFile(filepath.Join(dir,"disabled-routing-1.14.json"),[]byte(off),0600);err!=nil {t.Fatal(err)}
   name:="routing-1.14.json"
   if err:=os.WriteFile(filepath.Join(dir,name),[]byte(config),0600);err!=nil {t.Fatal(err)}
   networkDir:=t.TempDir();if err:=os.WriteFile(filepath.Join(networkDir,"outbounds.json"),[]byte(`{"Default":"direct","SourceIPv4":"off"}`),0600);err!=nil{t.Fatal(err)}
   ipv6Policy,err:=(bridge{policyFile:filepath.Join(networkDir,"users-policy.json")}).egressDNS(defaults);if err!=nil{t.Fatal(err)}
   base,err:=compileSubscription("naive+https://alice:dummy-password@proxy.example.com:443",ipv6Policy,true,nil,&clientconfig.Options{UserAgent:"Test/1",KeepAlive:30,MTU:1400});if err!=nil {t.Fatal(err)}
   if err:=os.WriteFile(filepath.Join(dir,"base-"+name),[]byte(base),0600);err!=nil {t.Fatal(err)}
   ordered:=defaults;ordered.RoutingVersion=2;ordered.Rules=defaults.orderedRules();ordered.Rules=append(ordered.Rules,clientRouteRule{Action:"proxy",Kind:"domain",Value:"example.org"},clientRouteRule{Action:"block",Kind:"ip",Value:"192.0.2.0/24"},clientRouteRule{Action:"direct",Kind:"geo",Value:"de"},clientRouteRule{Action:"proxy",Kind:"geosite",Value:"youtube"})
   ordered.DirectDNS="8.8.8.8";ordered.ProxyDNS="9.9.9.9"
   if err:=ordered.validate();err!=nil{t.Fatal(err)}
   table,err:=compileSubscription("naive+https://alice:dummy-password@proxy.example.com:443",ordered,false,nil,&clientconfig.Options{UserAgent:"Test/2",QUIC:true,BBR:true,MTU:1280});if err!=nil{t.Fatal(err)}
   if err:=os.WriteFile(filepath.Join(dir,"table-"+name),[]byte(table),0600);err!=nil{t.Fatal(err)}
  }
 }
 p.Proxy=[]string{"example.org"};payload,_=json.Marshal(p)
 if r:=b.updateClientRouting(request{Payload:payload});r.OK {t.Fatal("duplicate rule accepted")}
 p.Proxy=[]string{"https://example.com"};payload,_=json.Marshal(p)
 if r:=b.updateClientRouting(request{Payload:payload});r.OK {t.Fatal("URL accepted as a domain")}
}

func TestASNRouting(t *testing.T) {
 p:=defaultClientRouting()
 p.Direct=[]string{"Example.ORG","AS013335","192.0.2.0/24"}
 p.Proxy=[]string{"AS15169"}
 p.Reject=[]string{"AS64500"}
 if err:=p.validate();err!=nil{t.Fatal(err)}
 if p.Direct[1]!="as13335"{t.Fatal("ASN not canonicalized")}
 result,err:=singBoxSubscriptionWithRouting("naive+https://alice:dummy-password@proxy.example.com:443",p)
 if err!=nil{t.Fatal(err)}
 for _,v:=range []string{"asn-13335","asn-15169","asn-64500","resolve","geo-ru","Loyalsoldier/geoip"} {if !strings.Contains(result,v){t.Fatalf("missing %s",v)}}
 for _,m:=range routingMatches(p.Direct){if len(m)!=1{t.Fatal("different match types must be separate rules")}}
 p.Reject=[]string{"AS0"};if p.validate()==nil{t.Fatal("AS0 accepted")}
 p.Reject=[]string{"AS4294967296"};if p.validate()==nil{t.Fatal("invalid 32-bit ASN accepted")}
 p.Reject=[]string{"AS13335"};if p.validate()==nil{t.Fatal("duplicate ASN accepted")}
}

func TestSplitDNSRouting(t *testing.T) {
 p:=defaultClientRouting()
 p.Direct=[]string{"example.org","192.0.2.0/24","as13335"}
 p.Proxy=[]string{"example.com","198.51.100.0/24","as15169"}
 p.Reject=[]string{"ads.example.net","203.0.113.0/24","as64500"}
 raw,err:=singBoxSubscriptionWithRouting("naive+https://alice:dummy-password@proxy.example.com:443",p)
 if err!=nil{t.Fatal(err)}
 var config struct {
  DNS struct {Final string;Rules []struct {Action string;Server string;DomainSuffix []string `json:"domain_suffix"`;ClashMode string `json:"clash_mode"`;MatchResponse bool `json:"match_response"`;RuleSet []string `json:"rule_set"`;IPCIDR []string `json:"ip_cidr"`}}
 }
 if err=json.Unmarshal([]byte(raw),&config);err!=nil{t.Fatal(err)}
 if config.DNS.Final!="remote-dns"{t.Fatal("default DNS must use proxy")}
 domains:=map[string]string{}
 geo:=map[string]string{}
 cidrs:=map[string]string{}
 evaluated:=false
 for _,r:=range config.DNS.Rules {
  if r.Action=="evaluate"{if r.Server!="remote-dns"{t.Fatal("unexpected preliminary DNS")};evaluated=true}
  if r.MatchResponse&&!evaluated{t.Fatal("response match precedes evaluate")}
  if r.ClashMode!=""{t.Fatal("unexpected DNS mode override")}
  for _,d:=range r.DomainSuffix {domains[d]=r.Server}
  for _,tag:=range r.RuleSet {if !strings.HasPrefix(tag,"geo-")&&!strings.HasPrefix(tag,"asn-"){if r.MatchResponse{t.Fatal("domain set must not match DNS response")};continue};if !r.MatchResponse{t.Fatal("geo DNS rule must match response")};geo[tag]=r.Action+":"+r.Server}
  for _,cidr:=range r.IPCIDR {cidrs[cidr]=r.Action+":"+r.Server}
 }
 for d,want:=range map[string]string{"ru":"direct-dns","by":"direct-dns","example.org":"direct-dns","example.com":"remote-dns","local":"bootstrap-dns"}{if domains[d]!=want{t.Fatalf("%s DNS = %s; want %s",d,domains[d],want)}}
 for tag,want:=range map[string]string{"geo-ru":"route:direct-dns","geo-by":"route:direct-dns","asn-13335":"route:direct-dns","asn-15169":"respond:","asn-64500":"reject:"}{if geo[tag]!=want{t.Fatalf("%s DNS = %s; want %s",tag,geo[tag],want)}}
 for cidr,want:=range map[string]string{"192.0.2.0/24":"route:direct-dns","198.51.100.0/24":"respond:","203.0.113.0/24":"reject:"}{if cidrs[cidr]!=want{t.Fatalf("%s DNS = %s; want %s",cidr,cidrs[cidr],want)}}
 p.SplitDNS=false
 off,err:=singBoxSubscriptionWithRouting("naive+https://alice:dummy-password@proxy.example.com:443",p);if err!=nil{t.Fatal(err)}
 if strings.Contains(off,`"action": "evaluate"`){t.Fatal("split DNS disabled but evaluation is enabled")}
}

func TestOrderedRoutingTableAndCustomDNS(t *testing.T) {
 b:=bridge{subscriptionFile:filepath.Join(t.TempDir(),"subscriptions.json")}
 // Pre-table settings retain the existing custom lists and explicit flags.
 legacy:=`{"enabled":true,"direct_ru":true,"direct_by":false,"direct_lan":true,"block_ads":false,"split_dns":true,"sniff":true,"interval":"24h","direct":["Example.ORG"],"proxy":[],"reject":[]}`
 if err:=os.WriteFile(b.clientRoutingPath(),[]byte(legacy),0600);err!=nil{t.Fatal(err)}
 p,err:=b.readClientRouting();if err!=nil{t.Fatal(err)}
 rows:=p.orderedRules()
 found:=map[string]bool{}
 for _,r:=range rows {found[r.Kind+":"+r.Value]=true}
 if !found["domain:example.org"]||!p.BlockTorrent||!found["apple:"]||found["country:by"]||found["ads:"]{t.Fatalf("incorrect legacy migration: %+v",rows)}
 p.Rules=[]clientRouteRule{
  {Action:"proxy",Kind:"domain",Value:"special.example.org"},
  {Action:"direct",Kind:"domain",Value:"example.org"},
  {Action:"block",Kind:"torrent"},
  {Action:"block",Kind:"asn",Value:"AS013335"},
  {Action:"direct",Kind:"apple"},
 }
 p.DirectDNS="8.8.4.4";p.ProxyDNS="9.9.9.9"
 payload,_:=json.Marshal(p)
 if r:=b.updateClientRouting(request{Payload:payload});!r.OK{t.Fatalf("save failed: %+v",r)}
 p,err=b.readClientRouting();if err!=nil{t.Fatal(err)}
 if len(p.Rules)!=4||!p.BlockTorrent||p.RoutingVersion!=2||p.Rules[2].Value!="as13335"||len(p.Direct)!=0{t.Fatalf("incorrect saved rules: %+v",p)}
 raw,err:=singBoxSubscriptionWithRouting("naive+https://alice:dummy-password@proxy.example.com:443",p);if err!=nil{t.Fatal(err)}
 var config struct {
  Route struct {Rules []map[string]any}
  DNS struct {Servers []map[string]any; Rules []map[string]any}
 }
 if err=json.Unmarshal([]byte(raw),&config);err!=nil{t.Fatal(err)}
 if strings.Contains(raw,"geo-ru")||strings.Contains(raw,"category-ads-all"){t.Fatal("deleted presets are still emitted")}
 if !strings.Contains(raw,"dns.quad9.net")||!strings.Contains(raw,"8.8.4.4")||!strings.Contains(raw,"9.9.9.9"){t.Fatal("custom DNS not applied")}
 special,general,torrent:=-1,-1,-1
 for i,r:=range config.Route.Rules {
  if r["protocol"]=="bittorrent"&&r["action"]=="reject"{torrent=i}
  if _,ok:=r["clash_mode"];ok{t.Fatal("unexpected route mode override")}
  if v,ok:=r["domain_suffix"].([]any);ok&&len(v)==1&&r["action"]=="route"{
   switch v[0]{case "special.example.org":special=i;case "example.org":general=i}
  }
 }
 if special<0||general<=special||torrent<0||special<=torrent{t.Fatalf("incorrect routing priority: %d %d %d",special,general,torrent)}
 assertRuleOnlyProfile(t,raw)
 p.Rules=[]clientRouteRule{};p.BlockTorrent=false
 payload,_=json.Marshal(p)
 if r:=b.updateClientRouting(request{Payload:payload});!r.OK{t.Fatal("empty table rejected")}
 p,err=b.readClientRouting();if err!=nil||p.Rules==nil||p.BlockTorrent||len(p.orderedRules())!=0{t.Fatal("deleted table resurrected")}
 p.Rules=[]clientRouteRule{{Action:"direct",Kind:"asn",Value:"AS0"}}
 if p.validate()==nil{t.Fatal("invalid ASN accepted")}
 p.Rules=[]clientRouteRule{{Action:"direct",Kind:"domain",Value:"example.org"},{Action:"proxy",Kind:"domain",Value:"Example.ORG"}}
 if p.validate()==nil{t.Fatal("duplicate accepted")}
 p.Rules=[]clientRouteRule{};p.ProxyDNS="not-an-ip"
 if p.validate()==nil{t.Fatal("invalid DNS accepted")}
}

func TestDefaultRouteAndDNSActions(t *testing.T) {
 p:=defaultClientRouting()
 raw,err:=singBoxSubscriptionWithRouting("naive+https://alice:dummy-password@proxy.example.com:443",p);if err!=nil{t.Fatal(err)}
 var cfg struct{Route struct{Rules []map[string]any;Final string};DNS struct{Rules []map[string]any;Servers []map[string]any}}
 if err=json.Unmarshal([]byte(raw),&cfg);err!=nil{t.Fatal(err)}
 if cfg.Route.Final!="naive-out"{t.Fatal("default outbound is not Proxy")}
 routeActions,dnsActions:=map[string]string{},map[string]string{}
 for _,r:=range cfg.Route.Rules{
  a,_:=r["action"].(string);o,_:=r["outbound"].(string)
  if tags,ok:=r["rule_set"].([]any);ok{for _,tag:=range tags{routeActions[tag.(string)]=a+":"+o}}
 }
 for _,r:=range cfg.DNS.Rules{
  a,_:=r["action"].(string);server,_:=r["server"].(string)
  if tags,ok:=r["rule_set"].([]any);ok{for _,tag:=range tags{dnsActions[tag.(string)]=a+":"+server}}
 }
 for _,tag:=range []string{"geo-ru","geo-by","apple"}{if routeActions[tag]!="route:direct"||dnsActions[tag]!="route:direct-dns"{t.Fatalf("incorrect direct preset %s: %v %v",tag,routeActions,dnsActions)}}
 if routeActions["ads"]!="reject:"||dnsActions["ads"]!="reject:"{t.Fatal("ad blocking changed")}
 for _,tag:=range []string{"torrent-public","torrent-private","torrent-trackers","torrent-rutracker","torrent-1337x"}{if _,ok:=routeActions[tag];ok{t.Fatalf("torrent domain route emitted: %s",tag)};if _,ok:=dnsActions[tag];ok{t.Fatalf("torrent DNS rule emitted: %s",tag)}}
 if !strings.Contains(raw,"17.0.0.0/8")||!strings.Contains(raw,"77.88.8.8")||!strings.Contains(raw,"1.1.1.1"){t.Fatal("missing Apple IP or DNS defaults")}
}

func TestTechnicalRoutingCatalogAndTorrentSwitch(t *testing.T) {
 p:=defaultClientRouting();p.RoutingVersion=2;p.Rules=[]clientRouteRule{{Action:"direct",Kind:"geo",Value:"DE"},{Action:"proxy",Kind:"geosite",Value:"YouTube"},{Action:"block",Kind:"geosite",Value:"category-ads-all"},{Action:"direct",Kind:"geo",Value:"private"},{Action:"proxy",Kind:"geo",Value:"telegram"}}
 if err:=p.validate();err!=nil{t.Fatal(err)}
 if p.Rules[0].Value!="de"||p.Rules[1].Value!="youtube"{t.Fatal("technical rules not canonicalized")}
 for _,enabled:=range []bool{true,false}{
  p.BlockTorrent=enabled
  raw,err:=singBoxSubscriptionWithRouting("naive+https://alice:dummy-password@proxy.example.com:443",p);if err!=nil{t.Fatal(err)}
  for _,value:=range []string{"geo-de","geosite-youtube","geosite-category-ads-all","geo-telegram","/srs/de.srs","geosite/youtube.srs","ip_is_private"}{if !strings.Contains(raw,value){t.Fatalf("missing %s",value)}}
  if strings.Contains(raw,`"protocol": "bittorrent"`)!=enabled||strings.Contains(raw,"torrent-public"){t.Fatal("torrent switch ignored or domain block emitted")}
 }
 p.Rules=[]clientRouteRule{{Action:"direct",Kind:"geosite",Value:"../../bad"}}
 if p.validate()==nil{t.Fatal("unknown geosite accepted")}
 p.Rules=[]clientRouteRule{{Action:"direct",Kind:"geo",Value:"../../bad"}}
 if p.validate()==nil{t.Fatal("invalid geo accepted")}
}

func TestCombinedCountryAndServiceRouting(t *testing.T) {
 p:=defaultClientRouting();p.RoutingVersion=2;p.BlockTorrent=false
 p.Rules=[]clientRouteRule{{Action:"direct",Kind:"geo",Value:"by"},{Action:"proxy",Kind:"geo",Value:"de"},{Action:"block",Kind:"geosite",Value:"apple"},{Action:"direct",Kind:"geosite",Value:"telegram"}}
 if err:=p.validate();err!=nil{t.Fatal(err)}
 raw,err:=singBoxSubscriptionWithRouting("naive+https://alice:dummy-password@proxy.example.com:443",p);if err!=nil{t.Fatal(err)}
 var cfg struct{Route struct{Rules []map[string]any};DNS struct{Rules []map[string]any}}
 if err=json.Unmarshal([]byte(raw),&cfg);err!=nil{t.Fatal(err)}
 contains:=func(r map[string]any,key,value string)bool{a,_:=r[key].([]any);for _,v:=range a{if v==value{return true}};return false}
 for _,check:=range []struct{key,value,action,outbound string}{
 {"domain_suffix","by","route","direct"},{"domain_suffix","xn--90ais","route","direct"},{"rule_set","geo-by","route","direct"},{"domain_suffix","de","route","naive-out"},{"rule_set","geo-de","route","naive-out"},{"rule_set","geosite-apple","reject",""},{"ip_cidr","17.0.0.0/8","reject",""},{"rule_set","geosite-telegram","route","direct"},{"rule_set","geo-telegram","route","direct"},
 }{
  found:=false;for _,r:=range cfg.Route.Rules{if contains(r,check.key,check.value)&&r["action"]==check.action&&(check.outbound==""||r["outbound"]==check.outbound){found=true}}
  if !found{t.Fatalf("missing route %+v",check)}
 }
 for _,check:=range []struct{key,value,action string;response bool}{{"domain_suffix","by","route",false},{"rule_set","geo-by","route",true},{"rule_set","geosite-apple","reject",false},{"ip_cidr","17.0.0.0/8","reject",true},{"rule_set","geo-telegram","route",true}}{
  found:=false;for _,r:=range cfg.DNS.Rules{response,_:=r["match_response"].(bool);if contains(r,check.key,check.value)&&r["action"]==check.action&&response==check.response{found=true}}
  if !found{t.Fatalf("missing DNS %+v",check)}
 }
}

func TestRoutingReadAfterBridgeRestartPreservesSavedConfiguration(t *testing.T) {
 dir:=t.TempDir()
 b:=bridge{subscriptionFile:filepath.Join(dir,"subscriptions.json")}
 for _,raw:=range []string{
  `{"enabled":false,"routing_version":2,"rules":[],"block_torrent":false,"sniff":false,"split_dns":false,"interval":"6h","direct_dns":"8.8.8.8","proxy_dns":"9.9.9.9"}`,
  `{"enabled":true,"routing_version":2,"rules":[{"action":"proxy","kind":"domain","value":"example.org"},{"action":"block","kind":"geo","value":"by"}],"block_torrent":false,"sniff":false,"split_dns":true,"interval":"6h","direct_dns":"8.8.8.8","proxy_dns":"9.9.9.9"}`,
 } {
  if err:=os.WriteFile(b.clientRoutingPath(),[]byte(raw),0600);err!=nil{t.Fatal(err)}
  restarted:=bridge{subscriptionFile:b.subscriptionFile}
  p,err:=restarted.readClientRouting();if err!=nil{t.Fatal(err)}
  if p.Rules==nil||p.BlockTorrent||p.Sniff||p.DirectDNS!="8.8.8.8"||p.ProxyDNS!="9.9.9.9"||p.Interval!="6h"{t.Fatalf("saved configuration reset: %+v",p)}
  if p.Enabled {
   if len(p.Rules)!=2||p.Rules[0]!=(clientRouteRule{Action:"proxy",Kind:"domain",Value:"example.org"})||p.Rules[1]!=(clientRouteRule{Action:"block",Kind:"geo",Value:"by"}){t.Fatalf("custom rules changed: %+v",p.Rules)}
  }else if len(p.Rules)!=0{t.Fatal("empty table was restored to defaults")}
  if _,err:=singBoxSubscriptionWithRouting("naive+https://alice:dummy-password@proxy.example.com:443",p);err!=nil{t.Fatal(err)}
  saved,err:=os.ReadFile(b.clientRoutingPath());if err!=nil||string(saved)!=raw{t.Fatal("reading or exporting rewrote saved routing",err)}
 }
}

func assertRuleOnlyProfile(t *testing.T, raw string) {
 t.Helper()
 var cfg map[string]any
 if err:=json.Unmarshal([]byte(raw),&cfg);err!=nil{t.Fatal(err)}
 var check func(any)
 check=func(v any){
  switch x:=v.(type){
  case map[string]any:
   for key,item:=range x{
    if key=="clash_mode"||key=="clash_api"{t.Fatalf("unexpected client mode configuration: %s",key)}
    check(item)
   }
  case []any:
   for _,item:=range x{check(item)}
  }
 }
 check(cfg)
}

func TestRuleOnlyProfilesWithEmptyAndCustomTable(t *testing.T) {
 for _,enabled:=range []bool{true,false}{
  for _,rows:=range [][]clientRouteRule{
   {},
   {{Action:"direct",Kind:"domain",Value:"example.org"},{Action:"proxy",Kind:"domain",Value:"example.com"},{Action:"block",Kind:"domain",Value:"ads.example.net"}},
  }{
   p:=defaultClientRouting()
   p.Enabled=enabled;p.RoutingVersion=2;p.Rules=rows;p.BlockTorrent=false
   if err:=p.validate();err!=nil{t.Fatal(err)}
   raw,err:=singBoxSubscriptionWithRouting("naive+https://alice:dummy-password@proxy.example.com:443",p)
   if err!=nil{t.Fatal(err)}
   assertRuleOnlyProfile(t,raw)
   if enabled{
    if !strings.Contains(raw,`"cache_file"`){t.Fatal("rule-set cache removed")}
    for _,r:=range rows{if !strings.Contains(raw,r.Value){t.Fatalf("missing saved rule: %+v",r)}}
   }
  }
 }
}

func TestTorrentSwitchOnlyRejectsSniffedProtocol(t *testing.T) {
 // Both legacy defaults and administrator-edited tables must preserve website
 // routing and DNS byte-for-byte, apart from the protocol reject itself.
 for _,rows:=range [][]clientRouteRule{
  nil,
  {},
  {{Action:"direct",Kind:"domain",Value:"rutracker.org"},
   {Action:"proxy",Kind:"geosite",Value:"tracker"},
   {Action:"block",Kind:"domain",Value:"example.org"}},
 }{
  p:=defaultClientRouting();p.RoutingVersion=2;p.Rules=rows;p.BlockTorrent=false
  if err:=p.validate();err!=nil{t.Fatal(err)}
  profile:=func()map[string]any{
   t.Helper()
   raw,err:=singBoxSubscriptionWithRouting("naive+https://alice:dummy-password@proxy.example.com:443",p);if err!=nil{t.Fatal(err)}
   var cfg map[string]any
   if err=json.Unmarshal([]byte(raw),&cfg);err!=nil{t.Fatal(err)}
   return cfg
  }
  off:=profile();p.BlockTorrent=true;on:=profile()
  route:=on["route"].(map[string]any);rules:=route["rules"].([]any)
  filtered:=make([]any,0,len(rules));count:=0;sniff:=-1;reject:=-1;resolve:=-1
  for i,item:=range rules{
   rule:=item.(map[string]any)
   if rule["action"]=="sniff"{sniff=i}
   if rule["action"]=="resolve"{resolve=i}
   if rule["protocol"]=="bittorrent"{
    count++;reject=i
    if len(rule)!=2||rule["action"]!="reject"{t.Fatalf("unexpected torrent rule: %+v",rule)}
    continue
   }
   filtered=append(filtered,item)
  }
  if count!=1||sniff<0||reject<=sniff||resolve<=reject{t.Fatalf("incorrect torrent rule priority: %+v",rules)}
  route["rules"]=filtered
  if !reflect.DeepEqual(on,off){t.Fatal("BitTorrent switch changed unrelated DNS, domain, rule-set or routing configuration")}
 }
}

func TestTorrentSwitchForcesSniffEvenWhenDisabledInSettings(t *testing.T){
 p:=defaultClientRouting();p.Sniff=false;p.BlockTorrent=true;p.Rules=[]clientRouteRule{};p.RoutingVersion=2
 if err:=p.validate();err!=nil{t.Fatal(err)}
 if !p.Sniff{t.Fatal("torrent detection requires sniffing")}
 raw,err:=singBoxSubscriptionWithRouting("naive+https://alice:dummy-password@proxy.example.com:443",p);if err!=nil{t.Fatal(err)}
 if !strings.Contains(raw,`"action": "sniff"`)||!strings.Contains(raw,`"protocol": "bittorrent"`){t.Fatal("missing torrent detection")}
}

func TestSubscriptionRefreshBypassesOwnServerACL(t *testing.T) {
 for _,enabled:=range []bool{false,true}{
  for _,sniff:=range []bool{false,true}{
   for _,split:=range []bool{false,true}{
    p:=defaultClientRouting();p.Enabled=enabled;p.Sniff=sniff;p.BlockTorrent=false;p.SplitDNS=split
    p.RoutingVersion=2;p.Rules=[]clientRouteRule{{Action:"block",Kind:"domain",Value:"example.com"}}
    if err:=p.validate();err!=nil{t.Fatal(err)}
    raw,err:=singBoxSubscriptionWithRouting("naive+https://alice:dummy-password@proxy.example.com:8443",p);if err!=nil{t.Fatal(err)}
    var cfg struct{Route struct{Rules []map[string]any;Final string};DNS struct{Rules []map[string]any;Final string};Outbounds []map[string]any}
    if err=json.Unmarshal([]byte(raw),&cfg);err!=nil{t.Fatal(err)}
    if cfg.Route.Final!="naive-out"||cfg.DNS.Final!="remote-dns"{t.Fatal("default route or DNS changed")}
    if len(cfg.DNS.Rules)==0||!reflect.DeepEqual(cfg.DNS.Rules[0],map[string]any{"domain":[]any{"proxy.example.com"},"action":"route","server":"bootstrap-dns"}){t.Fatal("subscription DNS must be direct and take priority")}
    found:=false;seenSniff:=false
    for _,r:=range cfg.Route.Rules{
     if r["action"]=="sniff"{seenSniff=true}
     if r["outbound"]=="subscription-direct"{
      want:=map[string]any{"domain":[]any{"proxy.example.com"},"network":"tcp","port":float64(8443),"action":"route","outbound":"subscription-direct"}
      if found||!seenSniff||!reflect.DeepEqual(r,want){t.Fatalf("incorrect direct exception: %+v",r)}
      found=true
     }
     if r["action"]=="resolve"||r["action"]=="reject"&&r["network"]=="udp"||r["domain_suffix"]!=nil{if !found{t.Fatal("subscription route must precede generic rules")}}
    }
    if !found{t.Fatal("missing subscription route")}
    if len(cfg.Outbounds)!=3||!reflect.DeepEqual(cfg.Outbounds[2],map[string]any{"type":"direct","tag":"subscription-direct","domain_resolver":"bootstrap-dns"}){t.Fatal("missing direct bootstrap outbound")}
   }
  }
 }
}

func TestColdStartGeoSiteDownloads(t *testing.T) {
	const prefix = "https://cdn.jsdelivr.net/gh/MetaCubeX/meta-rules-dat@sing/geo/geosite/"
	for _, explicit := range []bool{false, true} {
		p := defaultClientRouting()
		ads, apple := "ads", "apple"
		if explicit {
			p.RoutingVersion = 2
			p.Rules = []clientRouteRule{
				{Action: "block", Kind: "geosite", Value: "category-ads-all"},
				{Action: "direct", Kind: "geosite", Value: "apple"},
			}
			ads, apple = "geosite-category-ads-all", "geosite-apple"
		}
		raw, err := singBoxSubscriptionWithRouting("naive+https://alice:dummy-password@proxy.example.com:443", p)
		if err != nil {
			t.Fatal(err)
		}
		var cfg struct {
			Clients []map[string]any `json:"http_clients"`
			Route struct {
				Final string
				Sets []map[string]any `json:"rule_set"`
			}
		}
		if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
			t.Fatal(err)
		}
		if cfg.Route.Final != "naive-out" || len(cfg.Clients) != 1 || cfg.Clients[0]["tag"] != "rules-http" ||
			cfg.Clients[0]["domain_resolver"] != "bootstrap-dns" || cfg.Clients[0]["detour"] != nil {
			t.Fatal("unexpected startup dialer or traffic route")
		}
		want := map[string]string{ads: prefix+"category-ads-all.srs", apple: prefix+"apple.srs"}
		for _, set := range cfg.Route.Sets {
			tag, _ := set["tag"].(string)
			if url, ok := want[tag]; ok {
				if set["url"] != url || set["http_client"] != "rules-http" || set["format"] != "binary" {
					t.Fatalf("unexpected download configuration for %s", tag)
				}
				delete(want, tag)
			}
		}
		if len(want) != 0 {
			t.Fatal("missing rule sets", want)
		}
	}
}
