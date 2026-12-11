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
