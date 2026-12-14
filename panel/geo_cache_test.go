package main

import (
 "context"
 "encoding/json"
 "net/http/httptest"
 "os"
 "path/filepath"
 "strings"
 "testing"
)

func TestGeoProfile(t *testing.T) {
 g:=newGeoCache(t.TempDir())
 g.db[geoFiles[0]]=geoDB{prefixes:map[string][]string{"geo-ru":{"192.0.2.0/24"},"geo-by":{"2001:db8::/32"}}}
 g.db[geoFiles[1]]=geoDB{prefixes:map[string][]string{"asn-13335":{"198.51.100.0/24"}}}
 raw:=`{"outbounds":[{"type":"naive","server":"proxy.example.com","server_port":443}],"http_clients":[{"tag":"rules-http","detour":"naive-out"}],"route":{"rule_set":[{"tag":"geo-ru","format":"binary","url":"https://example.com/ru.srs"},{"tag":"asn-13335","format":"source","url":"https://geo.invalid/asn-13335.json"},{"tag":"ads","url":"https://example.com/ads.srs"}]}}`
 updated,err:=rewriteGeoProfile(raw,"/secret/",g);if err!=nil{t.Fatal(err)}
 for _,value:=range []string{"https://proxy.example.com:443/secret/geo/geo-ru.json","https://proxy.example.com:443/secret/geo/asn-13335.json","geo-http","https://example.com/ads.srs"} {if !strings.Contains(updated,value){t.Fatalf("missing %s",value)}}
 if strings.Contains(updated,"geo.invalid"){t.Fatal("internal URL escaped")}
 if _,err=rewriteGeoProfile(raw,"/secret/",nil);err==nil{t.Fatal("missing ASN did not fail")}
 s:=&server{geo:g}
 req:=httptest.NewRequest("GET","/geo/geo-ru.json",nil);req.SetPathValue("name","geo-ru.json")
 rec:=httptest.NewRecorder();s.publicGeoRule(rec,req)
 if rec.Code!=200||!strings.Contains(rec.Body.String(),"192.0.2.0/24"){t.Fatalf("invalid rule: %d %s",rec.Code,rec.Body.String())}
 var decoded map[string]any
 if err=json.Unmarshal(rec.Body.Bytes(),&decoded);err!=nil||decoded["version"]!=float64(5){t.Fatalf("invalid source format: %v",err)}
 req.SetPathValue("name","../GeoLite2-ASN.mmdb");rec=httptest.NewRecorder();s.publicGeoRule(rec,req);if rec.Code!=404{t.Fatal("unexpected file served")}
 if dir:=os.Getenv("SING_BOX_TEST_CONFIG_DIR");dir!="" {
  body,err:=os.ReadFile(filepath.Join(dir,"base-routing-1.14.json"));if err!=nil{t.Fatal(err)}
  profile,err:=rewriteGeoProfile(string(body),"/secret/",g);if err!=nil{t.Fatal(err)}
  if err=os.WriteFile(filepath.Join(dir,"geo-profile-1.14.json"),[]byte(profile),0600);err!=nil{t.Fatal(err)}
  rule,err:=encodeGeoRule([]string{"192.0.2.0/24","2001:db8::/32"});if err!=nil{t.Fatal(err)}
  if err=os.WriteFile(filepath.Join(dir,"geo-test.json"),rule,0600);err!=nil{t.Fatal(err)}
 }
}
func TestGeoRejectInvalidDatabase(t *testing.T){
 if _,err:=decodeGeoDB(geoFiles[0],[]byte("not an mmdb"));err==nil{t.Fatal("invalid database accepted")}
}

func TestGeoLiveSources(t *testing.T) {
 if os.Getenv("GEO_MMDB_LIVE_TEST")!="1" {t.Skip("live sources not requested")}
 g:=newGeoCache(t.TempDir())
 for _,name:=range geoFiles {
  data,err:=g.verified(context.Background(),name);if err!=nil{t.Fatalf("%s: %v",name,err)}
  db,err:=decodeGeoDB(name,data);if err!=nil{t.Fatalf("%s: %v",name,err)}
  if len(db.prefixes)==0{t.Fatalf("%s has no prefixes",name)}
  if err=g.persist(name,data);err!=nil{t.Fatal(err)}
 }
 g.load()
 if _,ok:=g.rule("geo-ru");!ok{t.Fatal("RU missing from persistent cache")}
 if _,ok:=g.rule("geo-by");!ok{t.Fatal("BY missing from persistent cache")}
 for _,code:=range []string{"de","us","jp","br","cn"}{if _,ok:=g.rule("geo-"+code);!ok{t.Fatalf("%s missing from persistent cache",code)}}
 if _,ok:=g.rule("asn-13335");!ok{t.Fatal("AS13335 missing from persistent cache")}
}

func TestGeoASNSettingsValidation(t *testing.T) {
 g:=newGeoCache(t.TempDir())
 g.db[geoFiles[1]]=geoDB{prefixes:map[string][]string{"asn-13335":{"192.0.2.0/24"}}}
 for _,payload:=range []string{`{"direct":["AS013335","example.org"]}`,`{"direct":["192.0.2.0/24"]}`,`{"rules":[{"kind":"asn","action":"block","value":"AS013335"}]}`,`{"direct":["AS123"],"rules":[]}` } {
  if err:=validateGeoASNSettings([]byte(payload),g);err!=nil{t.Fatal(err)}
 }
 for _,payload:=range []string{`{"direct":["AS123"]}`,`{"proxy":["AS0"]}`,`{"reject":["AS4294967296"]}`,`{"rules":[{"kind":"asn","action":"proxy","value":"AS123"}]}` } {
  if err:=validateGeoASNSettings([]byte(payload),g);err==nil{t.Fatalf("invalid ASN accepted: %s",payload)}
 }
 if err:=validateGeoASNSettings([]byte(`{"direct":["AS13335"]}`),nil);err==nil{t.Fatal("unavailable cache accepted ASN")}
}

func TestFullGeoCatalogAndRewrite(t *testing.T) {
 g:=newGeoCache(t.TempDir())
 g.db[geoFiles[0]]=geoDB{prefixes:map[string][]string{"geo-de":{"192.0.2.0/24"},"geo-us":{"198.51.100.0/24"}}}
 raw:=`{"outbounds":[{"type":"naive","server":"proxy.example.com","server_port":443}],"route":{"rule_set":[{"tag":"geo-de","format":"binary","url":"https://example.com/de.srs"},{"tag":"geo-telegram","format":"binary","url":"https://example.com/telegram.srs"}]}}`
 updated,err:=rewriteGeoProfile(raw,"/secret/",g);if err!=nil{t.Fatal(err)}
 if !strings.Contains(updated,"/secret/geo/geo-de.json")||!strings.Contains(updated,"https://example.com/telegram.srs"){t.Fatal("incorrect country or named dataset rewriting")}
 for _,code:=range []string{"de","us","jp","private","telegram"}{
  payload:=[]byte(`{"rules":[{"kind":"geo","value":"`+code+`"}]}`)
  if err:=validateGeoASNSettings(payload,g);err!=nil{t.Fatalf("%s: %v",code,err)}
 }
 if err:=validateGeoASNSettings([]byte(`{"rules":[{"kind":"geo","value":"zz"}]}`),g);err==nil{t.Fatal("unknown country accepted")}
 s:=&server{geo:g}
 req:=httptest.NewRequest("GET","/geo/geo-de.json",nil);req.SetPathValue("name","geo-de.json")
 rec:=httptest.NewRecorder();s.publicGeoRule(rec,req)
 if rec.Code!=200||!strings.Contains(rec.Body.String(),"192.0.2.0/24"){t.Fatal("DE rule not published")}
 rec=httptest.NewRecorder();s.geoStatus(rec,httptest.NewRequest("GET","/api/routing/geo",nil))
 var catalog struct{Countries []string;GeoNamed []string `json:"geo_named"`;Geosites []string}
 if err=json.Unmarshal(rec.Body.Bytes(),&catalog);err!=nil{t.Fatal(err)}
 if len(catalog.Countries)<249||len(catalog.GeoNamed)<10||len(catalog.Geosites)<2000{t.Fatalf("incomplete catalog: %d %d %d",len(catalog.Countries),len(catalog.GeoNamed),len(catalog.Geosites))}
}
