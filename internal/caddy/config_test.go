package caddy

import (
 "strings"
 "testing"
)

func TestRenderWithoutUsersKeepsSiteButDisablesProxy(t *testing.T) {
 cfg:=Config{
  Domain:"proxy.example.com",ProbeDomain:"probe.example.com",
  Port:443,AdminPort:2019,
  ProxySiteDir:"/opt/naiveproxy/sites/site-one",
  ProbeSiteDir:"/opt/naiveproxy/sites/site-two",
 }
 rendered,err:=Render(cfg)
 if err!=nil { t.Fatalf("Render returned error: %v",err) }
 for _,forbidden:=range []string{"forward_proxy {","basic_auth ","probe_resistance "} {
  if strings.Contains(rendered,forbidden) { t.Fatalf("empty-user config unexpectedly contains %q:\n%s",forbidden,rendered) }
 }
 if !strings.Contains(rendered,"file_server") { t.Fatalf("decoy site handler missing:\n%s",rendered) }
 if !strings.Contains(rendered,"protocols h1 h2 h3") { t.Fatalf("HTTP protocol listener missing:\n%s",rendered) }
}

func TestRenderWithoutUsersAndWithoutSiteDirectoriesReturns404(t *testing.T) {
 cfg:=Config{Domain:"proxy.example.com",ProbeDomain:"probe.example.com",Port:443,AdminPort:2019}
 rendered,err:=Render(cfg)
 if err!=nil { t.Fatalf("Render returned error: %v",err) }
 if strings.Contains(rendered,"forward_proxy {")||strings.Contains(rendered,"probe_resistance ") {
  t.Fatalf("empty-user config must not enable proxy or probe resistance:\n%s",rendered)
 }
 if !strings.Contains(rendered,`respond "" 404`) { t.Fatalf("empty profile must fail closed with 404:\n%s",rendered) }
}

func TestRenderWithUsersKeepsAuthenticatedProxyAndProbeResistance(t *testing.T) {
 cfg:=Config{
  Domain:"proxy.example.com",ProbeDomain:"probe.example.com",Port:443,AdminPort:2019,
  Users:[]Credential{{Username:"alice",Password:"LongEnoughPassword123"}},
 }
 rendered,err:=Render(cfg)
 if err!=nil { t.Fatalf("Render returned error: %v",err) }
 for _,required:=range []string{"forward_proxy {","basic_auth \"alice\" \"LongEnoughPassword123\"","probe_resistance probe.example.com"} {
  if !strings.Contains(rendered,required) { t.Fatalf("authenticated config missing %q:\n%s",required,rendered) }
 }
}
