package caddy

import (
 "context"
 "os"
 "path/filepath"
 "testing"
)

func TestGeneratedMultiProfileCaddyfileValidates(t *testing.T) {
 binary := os.Getenv("CADDY_BIN")
 if binary == "" { t.Skip("CADDY_BIN is not set; run through the Caddy integration workflow") }
 users := []Credential{{ID:"00112233445566778899aabbccddeeff",Username:"ci-user",Password:"ci-test-password-not-for-production"}}
 siteOne:=filepath.Join(t.TempDir(),"site-one")
 siteTwo:=filepath.Join(t.TempDir(),"site-two")
 if err:=os.MkdirAll(siteOne,0700);err!=nil{t.Fatal(err)}
 if err:=os.MkdirAll(siteTwo,0700);err!=nil{t.Fatal(err)}
 rendered,err := RenderAll([]Config{
  {Domain:"proxy-one.example.com",ProbeDomain:"gate-one.example.com",PanelBasePath:"/p-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",Port:443,AdminPort:2019,Users:users,ProxySiteDir:siteOne,ProbeSiteDir:siteTwo},
  {Domain:"proxy-two.example.net",ProbeDomain:"gate-two.example.net",PanelBasePath:"/p-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",Port:443,AdminPort:2019,Users:users,ProxySiteDir:siteOne,ProbeSiteDir:siteTwo},
 })
 if err != nil { t.Fatal(err) }
 rendered,err=AppendPublicUpstreamRoutes(rendered,[]PublicUpstreamRoute{{Hostname:"app.example.com",Port:3000}},[]string{"proxy-one.example.com","gate-one.example.com","proxy-two.example.net","gate-two.example.net"})
 if err!=nil{t.Fatal(err)}
 path := filepath.Join(t.TempDir(),"Caddyfile")
 if err := os.WriteFile(path,[]byte(rendered),0600); err != nil { t.Fatal(err) }
 if err := (Runtime{Binary:binary}).Validate(context.Background(),path); err != nil {
  t.Fatalf("generated Caddyfile failed caddy validate: %v\n%s",err,rendered)
 }
}
