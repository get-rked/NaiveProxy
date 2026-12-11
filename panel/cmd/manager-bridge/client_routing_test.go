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
 if err!=nil || defaults.Enabled {t.Fatalf("default must preserve existing routing: %v",err)}
 p:=defaults;p.Enabled=true;p.BlockAds=true;p.Direct=[]string{"Example.ORG","192.0.2.1"};p.Proxy=[]string{"example.com"};p.Reject=[]string{"ads.example.net"}
 payload,_:=json.Marshal(p)
 if r:=b.updateClientRouting(request{Payload:payload});!r.OK {t.Fatalf("save failed: %+v",r)}
 p,err=b.readClientRouting();if err!=nil || p.Direct[0]!="example.org" || p.Direct[1]!="192.0.2.1/32" {t.Fatalf("invalid saved settings: %+v %v",p,err)}
 for _,modern:=range []bool{false,true} {
  config,err:=singBoxSubscriptionWithRouting("naive+https://alice:dummy-password@proxy.example.com:443",p,modern)
  if err!=nil {t.Fatal(err)}
  for _,expected:=range []string{"default_domain_resolver","bootstrap-dns","geo-ru","geo-by","category-ads-all","example.org","192.0.2.1/32","clash_mode","cache_file"} {
   if !strings.Contains(config,expected){t.Fatalf("missing %s",expected)}
  }
  if modern && (!strings.Contains(config,"http_clients") || strings.Contains(config,"download_detour")) {t.Fatal("incorrect modern HTTP client")}
  if !modern && !strings.Contains(config,"download_detour"){t.Fatal("missing 1.13 detour")}
  if dir:=os.Getenv("SING_BOX_TEST_CONFIG_DIR");dir!="" {
   name:="routing-1.13.json";if modern{name="routing-1.14.json"}
   if err:=os.WriteFile(filepath.Join(dir,name),[]byte(config),0600);err!=nil {t.Fatal(err)}
   base,err:=singBoxSubscriptionWithRouting("naive+https://alice:dummy-password@proxy.example.com:443",defaults,modern);if err!=nil {t.Fatal(err)}
   if err:=os.WriteFile(filepath.Join(dir,"base-"+name),[]byte(base),0600);err!=nil {t.Fatal(err)}
  }
 }
 p.Proxy=[]string{"example.org"};payload,_=json.Marshal(p)
 if r:=b.updateClientRouting(request{Payload:payload});r.OK {t.Fatal("duplicate rule accepted")}
 p.Proxy=[]string{"https://example.com"};payload,_=json.Marshal(p)
 if r:=b.updateClientRouting(request{Payload:payload});r.OK {t.Fatal("URL accepted as a domain")}
}
