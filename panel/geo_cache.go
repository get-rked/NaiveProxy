package main

import (
 "context"
 "crypto/sha256"
 "encoding/hex"
 "encoding/json"
 "errors"
 "fmt"
 "io"
 "net"
 "net/http"
 "net/url"
 "os"
 "path/filepath"
 "regexp"
 "sort"
 "strconv"
 "strings"
 "sync"
 "time"

 "github.com/oschwald/maxminddb-golang"
 "naiveproxy-panel/internal/routingcatalog"
)

const geoCDN = "https://cdn.jsdelivr.net/gh/Loyalsoldier/geoip@release/"
const geoRaw = "https://raw.githubusercontent.com/Loyalsoldier/geoip/release/"
const geoLimit = 64 << 20

var geoFiles = []string{"Country-without-asn.mmdb", "GeoLite2-ASN.mmdb"}
var geoCountryTag = regexp.MustCompile(`^geo-[a-z]{2}package main

import (
 "context"
 "crypto/sha256"
 "encoding/hex"
 "encoding/json"
 "errors"
 "fmt"
 "io"
 "net"
 "net/http"
 "net/url"
 "os"
 "path/filepath"
 "regexp"
 "sort"
 "strconv"
 "strings"
 "sync"
 "time"

 "github.com/oschwald/maxminddb-golang"
 "naiveproxy-panel/internal/routingcatalog"
)

const geoCDN = "https://cdn.jsdelivr.net/gh/Loyalsoldier/geoip@release/"
const geoRaw = "https://raw.githubusercontent.com/Loyalsoldier/geoip/release/"
const geoLimit = 64 << 20

var geoFiles = []string{"Country-without-asn.mmdb", "GeoLite2-ASN.mmdb"}
)
var geoASNTag = regexp.MustCompile(`^asn-[1-9][0-9]{0,9}$`)
var geoASNInput = regexp.MustCompile(`^as[0-9]+$`)

type geoDB struct {
 prefixes map[string][]string
 updated time.Time
 built time.Time
 size int
 err string
}

type geoCache struct {
 dir string
 client *http.Client
 mu sync.RWMutex
 db map[string]geoDB
 refreshing bool
}

type geoDBStatus struct {
 Name string `json:"name"`
 Ready bool `json:"ready"`
 UpdatedAt string `json:"updated_at,omitempty"`
 DatabaseAt string `json:"database_at,omitempty"`
 Size int `json:"size"`
 Error string `json:"error,omitempty"`
}

func newGeoCache(dir string) *geoCache {
 return &geoCache{dir:dir,client:&http.Client{Timeout:90*time.Second},db:make(map[string]geoDB)}
}

func decodeGeoDB(name string,data []byte) (geoDB,error) {
 var result geoDB
 if len(data)==0 || len(data)>geoLimit {return result,errors.New("invalid database size")}
 db,err:=maxminddb.FromBytes(data)
 if err!=nil {return result,err}
 defer db.Close()
 isASN:=name==geoFiles[1]
 if (!isASN && !strings.Contains(strings.ToLower(db.Metadata.DatabaseType),"country")) || (isASN && !strings.Contains(strings.ToLower(db.Metadata.DatabaseType),"asn")) {return result,errors.New("unexpected database type")}
 result.prefixes=make(map[string][]string)
 it:=db.Networks(maxminddb.SkipAliasedNetworks)
 count:=0
 for it.Next() {
  count++
  if count>3000000 {return geoDB{},errors.New("too many database networks")}
  var record struct {
   Country struct {ISOCode string `maxminddb:"iso_code"`} `maxminddb:"country"`
   ASN uint32 `maxminddb:"autonomous_system_number"`
  }
  network,err:=it.Network(&record)
  if err!=nil {return geoDB{},err}
  var tag string
  if isASN {
   if record.ASN!=0 {tag="asn-"+strconv.FormatUint(uint64(record.ASN),10)}
  } else {
   code:=strings.ToLower(record.Country.ISOCode)
   if len(code)==2&&code[0]>='a'&&code[0]<='z'&&code[1]>='a'&&code[1]<='z'{tag="geo-"+code}
  }
  if tag!="" {
   // A global /0 prefix cannot be a legitimate selected country or ASN rule.
   ones,_:=network.Mask.Size();if ones==0 {return geoDB{},errors.New("invalid global network")}
   result.prefixes[tag]=append(result.prefixes[tag],network.String())
  }
 }
 if err:=it.Err();err!=nil {return geoDB{},err}
 if (!isASN && (len(result.prefixes["geo-ru"])==0 || len(result.prefixes["geo-by"])==0)) || (isASN && len(result.prefixes)==0) {return geoDB{},errors.New("database contains no required geographic data")}
 result.built=time.Unix(int64(db.Metadata.BuildEpoch),0).UTC()
 result.size=len(data)
 return result,nil
}

func (g *geoCache) fetch(ctx context.Context,address string,max int64) ([]byte,error) {
 req,err:=http.NewRequestWithContext(ctx,http.MethodGet,address,nil);if err!=nil{return nil,err}
 res,err:=g.client.Do(req);if err!=nil{return nil,err};defer res.Body.Close()
 if res.StatusCode!=http.StatusOK {return nil,fmt.Errorf("upstream HTTP %d",res.StatusCode)}
 body,err:=io.ReadAll(io.LimitReader(res.Body,max+1))
 if err!=nil{return nil,err};if int64(len(body))>max{return nil,errors.New("upstream file exceeds size limit")}
 return body,nil
}

func (g *geoCache) verified(ctx context.Context,name string) ([]byte,error) {
 for _,base:=range []string{geoCDN,geoRaw} {
  checksum,err:=g.fetch(ctx,base+name+".sha256sum",4096);if err!=nil{continue}
  fields:=strings.Fields(string(checksum));if len(fields)==0{continue}
  want,err:=hex.DecodeString(fields[0]);if err!=nil||len(want)!=sha256.Size{continue}
  data,err:=g.fetch(ctx,base+name,geoLimit);if err!=nil{continue}
  got:=sha256.Sum256(data)
  if strings.EqualFold(hex.EncodeToString(got[:]),fields[0]) {return data,nil}
 }
 return nil,errors.New("download or SHA-256 verification failed")
}

func (g *geoCache) persist(name string,data []byte) error {
 if err:=os.MkdirAll(g.dir,0700);err!=nil{return err}
 f,err:=os.CreateTemp(g.dir,".geo-*");if err!=nil{return err}
 defer os.Remove(f.Name());defer f.Close()
 if _,err=f.Write(data);err!=nil{return err}
 if err=f.Sync();err!=nil{return err};if err=f.Close();err!=nil{return err}
 return os.Rename(f.Name(),filepath.Join(g.dir,name))
}

func (g *geoCache) load() {
 for _,name:=range geoFiles {
  path:=filepath.Join(g.dir,name)
  info,err:=os.Lstat(path);if err!=nil||!info.Mode().IsRegular()||info.Size()>geoLimit{continue}
  data,err:=os.ReadFile(path);if err!=nil{continue}
  result,err:=decodeGeoDB(name,data);if err!=nil{continue}
  result.updated=info.ModTime().UTC()
  g.mu.Lock();g.db[name]=result;g.mu.Unlock()
 }
}

func (g *geoCache) beginRefresh(ctx context.Context) bool {
 g.mu.Lock()
 if g.refreshing {g.mu.Unlock();return false}
 g.refreshing=true;g.mu.Unlock()
 go func(){
  defer func(){g.mu.Lock();g.refreshing=false;g.mu.Unlock()}()
  for _,name:=range geoFiles {
   data,err:=g.verified(ctx,name)
   var result geoDB
   if err==nil {result,err=decodeGeoDB(name,data)}
   if err==nil {err=g.persist(name,data)}
   g.mu.Lock()
   if err!=nil {
    old:=g.db[name];old.err="Не удалось обновить базу; предыдущий кеш сохранён";g.db[name]=old
   } else {
    result.updated=time.Now().UTC();g.db[name]=result
   }
   g.mu.Unlock()
  }
 }()
 return true
}

func (g *geoCache) run(ctx context.Context) {
 g.beginRefresh(ctx)
 ticker:=time.NewTicker(24*time.Hour);defer ticker.Stop()
 for {select{case <-ctx.Done():return;case <-ticker.C:g.beginRefresh(ctx)}}
}

func (g *geoCache) rule(tag string) ([]string,bool) {
 if g==nil{return nil,false}
 name:=geoFiles[0]
 if geoASNTag.MatchString(tag){name=geoFiles[1]}else if !geoCountryTag.MatchString(tag){return nil,false}
 g.mu.RLock();defer g.mu.RUnlock()
 values,ok:=g.db[name].prefixes[tag]
 return values,ok&&len(values)>0
}

// Reject unknown ASNs before committing global routing settings. A typo must
// not make every user's remote profile unavailable.
func validateGeoASNSettings(payload []byte,g *geoCache) error {
 var p struct {Direct []string;Proxy []string;Reject []string;Rules []struct{Kind string;Value string}}
 if err:=json.Unmarshal(payload,&p);err!=nil{return errors.New("invalid routing settings")}
 lists:=[][]string{p.Direct,p.Proxy,p.Reject}
 if p.Rules!=nil {
  var values []string
  for _,row:=range p.Rules{
   if row.Kind=="asn"{values=append(values,row.Value)}
   if row.Kind=="geo"{code:=strings.ToLower(strings.TrimSpace(row.Value));if _,ok:=g.rule("geo-"+code);!ok&&!routingcatalog.HasGeoIPSet(code){return fmt.Errorf("GeoIP %s отсутствует в базе Country",code)}}
  }
  lists=[][]string{values}
 }
 for _,list:=range lists {
  for _,value:=range list {
   v:=strings.TrimPrefix(strings.ToLower(strings.TrimSpace(value)),".")
   if !geoASNInput.MatchString(v){continue}
   n,err:=strconv.ParseUint(v[2:],10,32)
   if err!=nil||n==0{return errors.New("invalid ASN")}
   if _,ok:=g.rule("asn-"+strconv.FormatUint(n,10));!ok{return fmt.Errorf("AS%d отсутствует в кеше GeoLite2-ASN; обновите базу и проверьте номер",n)}
  }
 }
 return nil
}

func encodeGeoRule(prefixes []string) ([]byte,error) {
 if len(prefixes)==0{return nil,errors.New("empty geo rule")}
 return json.Marshal(map[string]any{"version":5,"rules":[]any{map[string]any{"ip_cidr":prefixes}}})
}

func (s *server) publicGeoRule(w http.ResponseWriter,r *http.Request) {
 name:=r.PathValue("name")
 if !strings.HasSuffix(name,".json"){http.NotFound(w,r);return}
 prefixes,ok:=s.geo.rule(strings.TrimSuffix(name,".json"));if !ok{http.NotFound(w,r);return}
 body,err:=encodeGeoRule(prefixes);if err!=nil{http.Error(w,"rule unavailable",503);return}
 w.Header().Set("Content-Type","application/json")
 w.Header().Set("Cache-Control","public, max-age=300")
 w.Header().Set("X-Content-Type-Options","nosniff")
 digest:=sha256.Sum256(body);etag:="\""+hex.EncodeToString(digest[:])+"\""
 w.Header().Set("ETag",etag)
 if r.Header.Get("If-None-Match")==etag{w.WriteHeader(http.StatusNotModified);return}
 _,_=w.Write(body)
}

func (s *server) geoStatus(w http.ResponseWriter,r *http.Request) {
 w.Header().Set("Cache-Control","no-store")
 if s.geo==nil {http.Error(w,"geo cache unavailable",503);return}
 g:=s.geo;g.mu.RLock();defer g.mu.RUnlock()
 databases:=make([]geoDBStatus,0,len(geoFiles))
 for _,name:=range geoFiles {
  db:=g.db[name];status:=geoDBStatus{Name:name,Ready:len(db.prefixes)>0,Size:db.size,Error:db.err}
  if !db.updated.IsZero(){status.UpdatedAt=db.updated.Format(time.RFC3339)}
  if !db.built.IsZero(){status.DatabaseAt=db.built.Format(time.RFC3339)}
  databases=append(databases,status)
 }
 countries:=map[string]bool{}
 for _,code:=range routingcatalog.Countries(){countries[code]=true}
 for tag:=range g.db[geoFiles[0]].prefixes{if geoCountryTag.MatchString(tag){countries[strings.TrimPrefix(tag,"geo-")]=true}}
 codes:=make([]string,0,len(countries));for code:=range countries{codes=append(codes,code)};sort.Strings(codes)
 writeJSON(w,http.StatusOK,map[string]any{"refreshing":g.refreshing,"databases":databases,"countries":codes,"geo_named":routingcatalog.GeoNamed(),"geosites":routingcatalog.GeoSites()})
}

func (s *server) geoRefresh(w http.ResponseWriter,r *http.Request) {
 if s.geo==nil {http.Error(w,"geo cache unavailable",503);return}
 s.geo.beginRefresh(context.Background())
 writeJSON(w,http.StatusAccepted,map[string]string{"status":"refreshing"})
}

// Only rule sets created by the bridge are rewritten. The public server name
// comes from its validated Naive outbound, never from untrusted Host headers.
func rewriteGeoProfile(content,base string,g *geoCache) (string,error) {
 var profile map[string]any
 if err:=json.Unmarshal([]byte(content),&profile);err!=nil{return "",err}
 route,_:=profile["route"].(map[string]any);sets,_:=route["rule_set"].([]any)
 if len(sets)==0{return content,nil}
 changed:=false
 for _,raw:=range sets {
  item,ok:=raw.(map[string]any);if !ok{continue}
  tag,_:=item["tag"].(string)
  if !geoCountryTag.MatchString(tag) && !geoASNTag.MatchString(tag){continue}
  if _,ok:=g.rule(tag);!ok {
   // Country can use the author's precompiled SRS before the first sync.
   // An unknown ASN must not silently bypass its configured routing action.
   if geoASNTag.MatchString(tag){return "",errors.New("ASN rule unavailable")}
   if !routingcatalog.HasCountry(strings.TrimPrefix(tag,"geo-")){return "",errors.New("country rule unavailable")}
   continue
  }
  outbounds,_:=profile["outbounds"].([]any)
  host:="";port:=443
  for _,rawOutbound:=range outbounds {
   outbound,_:=rawOutbound.(map[string]any)
   if outbound["type"]=="naive" {
    host,_=outbound["server"].(string);if n,ok:=outbound["server_port"].(float64);ok{port=int(n)};break
   }
  }
  if host==""||port<1||port>65535{return "",errors.New("invalid proxy host")}
  address:=url.URL{Scheme:"https",Host:net.JoinHostPort(host,strconv.Itoa(port)),Path:strings.TrimSuffix(base,"/")+"/geo/"+tag+".json"}
  item["url"]=address.String();item["format"]="source";item["http_client"]="geo-http"
  changed=true
 }
 if !changed{return content,nil}
 clients,_:=profile["http_clients"].([]any)
 // A native direct HTTP dialer with bootstrap DNS avoids both a proxy loop
 // and sing-box 1.14 restrictions on detouring to empty direct outbounds.
 profile["http_clients"]=append(clients,map[string]any{"tag":"geo-http","domain_resolver":"bootstrap-dns"})
 body,err:=json.MarshalIndent(profile,"","  ");if err!=nil{return "",err}
 return string(body)+"\n",nil
}
