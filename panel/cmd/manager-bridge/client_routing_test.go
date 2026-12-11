package main

import (
 "encoding/json"
 "os"
 "path/filepath"
 "strings"
 "testing"
)

func TestClientRoutingSettingsAndProfiles(t *testing.T) {
 b:=bridge{subscriptionFile:filepath.Join(t.TempDir(),"subscriptions.json")}
 defaults,err:=b.readClientRouting()
 if err!=nil || !defaults.Enabled || !defaults.DirectRU || !defaults.DirectBY || !defaults.DirectLAN {t.Fatalf("routing and built-in direct rules must be enabled by default: %+v %v",defaults,err)}
 p:=defaults;p.Enabled=true;p.BlockAds=true;p.Direct=[]string{"Example.ORG","192.0.2.1"};p.Proxy=[]string{"example.com"};p.Reject=[]string{"ads.example.net"}
 payload,_:=json.Marshal(p)
 if r:=b.updateClientRouting(request{Payload:payload});!r.OK {t.Fatalf("save failed: %+v",r)}
 p,err=b.readClientRouting();if err!=nil || p.Direct[0]!="example.org" || p.Direct[1]!="192.0.2.1/32" {t.Fatalf("invalid saved settings: %+v %v",p,err)}
 {
  config,err:=singBoxSubscriptionWithRouting("naive+https://alice:dummy-password@proxy.example.com:443",p)
  if err!=nil {t.Fatal(err)}
  for _,expected:=range []string{"default_domain_resolver","bootstrap-dns","geo-ru","geo-by","category-ads-all","example.org","192.0.2.1/32","clash_mode","cache_file"} {
   if !strings.Contains(config,expected){t.Fatalf("missing %s",expected)}
  }
  if !strings.Contains(config,"http_clients") || !strings.Contains(config,"rules-http") || strings.Contains(config,"download_detour") {t.Fatal("incorrect 1.14 HTTP client")}
  disabled:=defaults;disabled.Enabled=false
  off,err:=singBoxSubscriptionWithRouting("naive+https://alice:dummy-password@proxy.example.com:443",disabled);if err!=nil {t.Fatal(err)}
  if strings.Contains(off,"rule_set") || strings.Contains(off,"http_clients") {t.Fatal("disabled routing must not download rules")}
  if dir:=os.Getenv("SING_BOX_TEST_CONFIG_DIR");dir!="" {
   if err:=os.WriteFile(filepath.Join(dir,"disabled-routing-1.14.json"),[]byte(off),0600);err!=nil {t.Fatal(err)}
   name:="routing-1.14.json"
   if err:=os.WriteFile(filepath.Join(dir,name),[]byte(config),0600);err!=nil {t.Fatal(err)}
   base,err:=singBoxSubscriptionWithRouting("naive+https://alice:dummy-password@proxy.example.com:443",defaults);if err!=nil {t.Fatal(err)}
   if err:=os.WriteFile(filepath.Join(dir,"base-"+name),[]byte(base),0600);err!=nil {t.Fatal(err)}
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
 modes:=map[string]string{}
 geo:=map[string]string{}
 cidrs:=map[string]string{}
 evaluated:=false
 for _,r:=range config.DNS.Rules {
  if r.Action=="evaluate"{if r.Server!="remote-dns"{t.Fatal("unexpected preliminary DNS")};evaluated=true}
  if r.MatchResponse&&!evaluated{t.Fatal("response match precedes evaluate")}
  for _,d:=range r.DomainSuffix {if r.ClashMode==""{domains[d]=r.Server}}
  if r.ClashMode!=""&&len(r.DomainSuffix)==0 {modes[r.ClashMode]=r.Server}
  for _,tag:=range r.RuleSet {if !r.MatchResponse{t.Fatal("geo DNS rule must match response")};geo[tag]=r.Action+":"+r.Server}
  for _,cidr:=range r.IPCIDR {cidrs[cidr]=r.Action+":"+r.Server}
 }
 for d,want:=range map[string]string{"ru":"direct-dns","by":"direct-dns","example.org":"direct-dns","example.com":"remote-dns","local":"bootstrap-dns"}{if domains[d]!=want{t.Fatalf("%s DNS = %s; want %s",d,domains[d],want)}}
 if modes["Direct"]!="direct-dns"||modes["Global"]!="remote-dns"{t.Fatal("invalid DNS modes")}
 for tag,want:=range map[string]string{"geo-ru":"route:direct-dns","geo-by":"route:direct-dns","asn-13335":"route:direct-dns","asn-15169":"respond:","asn-64500":"reject:"}{if geo[tag]!=want{t.Fatalf("%s DNS = %s; want %s",tag,geo[tag],want)}}
 for cidr,want:=range map[string]string{"192.0.2.0/24":"route:direct-dns","198.51.100.0/24":"respond:","203.0.113.0/24":"reject:"}{if cidrs[cidr]!=want{t.Fatalf("%s DNS = %s; want %s",cidr,cidrs[cidr],want)}}
 p.SplitDNS=false
 off,err:=singBoxSubscriptionWithRouting("naive+https://alice:dummy-password@proxy.example.com:443",p);if err!=nil{t.Fatal(err)}
 if strings.Contains(off,`"action": "evaluate"`){t.Fatal("split DNS disabled but evaluation is enabled")}
}
