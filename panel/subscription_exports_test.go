package main

import (
 "encoding/base64"
 "encoding/json"
 "net/http/httptest"
 "strings"
 "testing"
)

func TestAutoSubscriptionFormat(t *testing.T){
 for _,c:=range []struct{ua,accept,want string}{
  {"Shadowrocket/2.2","text/html","shadowrocket"},{"sing-box/1.14","*/*","sing-box"},
  {"NaiveProxy/1","*/*","naive"},{"Mozilla/5.0","text/html,application/xhtml+xml","page"},{"unknown","*/*","shadowrocket"},
 }{
  r:=httptest.NewRequest("GET","/sub/token?format=auto",nil);r.Header.Set("User-Agent",c.ua);r.Header.Set("Accept",c.accept)
  if got:=autoSubscriptionFormat(r);got!=c.want{t.Errorf("%s: %s != %s",c.ua,got,c.want)}
 }
}
func TestSubscriptionExports(t *testing.T){
 raw:="naive+https://alice:dummy-password@proxy.example.com:8443\nhttp2://YWxpY2U6ZHVtbXktcGFzc3dvcmQ@proxy.example.com:8443\n"
 s:=&server{auth:&authManager{file:authFile{BasePath:strings.Repeat("x",32)}}}
 r:=httptest.NewRequest("GET","https://untrusted.example/sub/token?url=https://evil.example",nil);r.SetPathValue("token",strings.Repeat("a",43))
 w:=httptest.NewRecorder();s.serveSubscriptionExport(w,r,"naive",raw)
 var cfg map[string]string
 if e:=json.Unmarshal(w.Body.Bytes(),&cfg);e!=nil||cfg["proxy"]!="https://alice:dummy-password@proxy.example.com:8443"||cfg["listen"]!="socks://127.0.0.1:1080"{t.Fatalf("invalid naive export: %s %v",w.Body,e)}
 w=httptest.NewRecorder();s.serveSubscriptionExport(w,r,"shadowrocket",raw)
 decoded,e:=base64.StdEncoding.DecodeString(w.Body.String());if e!=nil||!strings.HasPrefix(string(decoded),"http2://")||strings.Contains(string(decoded),"naive+"){t.Fatalf("invalid shadowrocket export: %s",decoded)}
 w=httptest.NewRecorder();s.serveSubscriptionExport(w,r,"page",raw)
 body:=w.Body.String()
 for _,v:=range []string{"sing-box://import-remote-profile","?format=sing-box","?format=naive","?format=shadowrocket","http2://"}{if !strings.Contains(body,v){t.Errorf("page missing %s: %s",v,body)}}
 if strings.Contains(body,"evil.example")||strings.Contains(body,"untrusted.example")||strings.Contains(body,"#ZgotmplZ"){t.Fatalf("unsafe page: %s",body)}
 w=httptest.NewRecorder();s.serveSubscriptionExport(w,r,"naive","invalid");if w.Code!=503{t.Fatal("invalid subscription accepted")}
}
