package caddy

import (
	"strings"
 "strconv"
 "github.com/get-rked/NaiveProxy/internal/legacyconfig"
	"testing"
)

func TestRenderProducesAuthenticatedForwardProxy(t *testing.T) {
	got, err := Render(Config{
		Domain: "Proxy.Example.com", ProbeDomain: "gate.example.com",
		Port: 443, AdminPort: 2019,
		Users: []Credential{{ID: "00112233445566778899aabbccddeeff", Username: "alice", Password: "long-secret-password"}},
	})
	if err != nil { t.Fatal(err) }
	for _, want := range []string{
		"admin 127.0.0.1:2019", "proxy.example.com, gate.example.com", "forward_proxy",
		"basic_auth \"alice\" \"long-secret-password\"", "probe_resistance gate.example.com",
		"traffic_limit \"alice\" \"00112233445566778899aabbccddeeff\" 0 0",
		"hide_ip", "hide_via", "ports 80 443",
	} {
		if !strings.Contains(got, want) { t.Errorf("rendered config does not contain %q:\n%s", want, got) }
	}
}

func TestRenderSupportsCustomTLSPaths(t *testing.T) {
 got,err:=Render(Config{Domain:"proxy.example.com",ProbeDomain:"gate.example.com",Port:443,AdminPort:2019,TLSCertPath:"/opt/naiveproxy/certs/cert.pem",TLSKeyPath:"/opt/naiveproxy/certs/key.pem",TrafficLogPath:"/opt/naiveproxy/data/traffic.jsonl",Users:[]Credential{{Username:"alice",Password:"long-secret-password"}}})
 if err!=nil{t.Fatal(err)}
 if !strings.Contains(got, "tls \"/opt/naiveproxy/certs/cert.pem\" \"/opt/naiveproxy/certs/key.pem\""){t.Fatalf("custom TLS directive missing: %s",got)}
 if !strings.Contains(got, "traffic_log \"/opt/naiveproxy/data/traffic.jsonl\""){t.Fatalf("traffic log directive missing: %s",got)}
}
func TestRenderRejectsRelativeTrafficLogPath(t *testing.T) { cfg:=Config{Domain:"proxy.example.com",ProbeDomain:"gate.example.com",Port:443,AdminPort:2019,TrafficLogPath:"relative/events.jsonl",Users:[]Credential{{Username:"alice",Password:"long-secret-password"}}};if _,err:=Render(cfg);err==nil{t.Fatal("relative traffic log path accepted")} }
func TestRenderRejectsIncompleteOrRelativeTLSPaths(t *testing.T) {
 base:=Config{Domain:"proxy.example.com",ProbeDomain:"gate.example.com",Port:443,AdminPort:2019,Users:[]Credential{{Username:"alice",Password:"long-secret-password"}}}
 base.TLSCertPath="/tmp/cert.pem"
 if _,err:=Render(base);err==nil{t.Fatal("incomplete TLS paths accepted")}
 base.TLSKeyPath="key.pem"
 if _,err:=Render(base);err==nil{t.Fatal("relative TLS path accepted")}
}
func TestRenderRejectsUnsafeConfiguration(t *testing.T) {
	base := Config{Domain:"proxy.example.com",ProbeDomain:"gate.example.com",Port:443,AdminPort:2019,Users:[]Credential{{Username:"alice",Password:"long-secret-password"}}}
	tests := []struct{name string; mutate func(*Config)}{
		{"invalid domain",func(c *Config){c.Domain="proxy.example.com; respond 200"}},
		{"IP domain",func(c *Config){c.Domain="127.0.0.1"}},
		{"invalid port",func(c *Config){c.Port=70000}},
		{"same admin port",func(c *Config){c.AdminPort=443}},
		{"empty users",func(c *Config){c.Users=nil}},
		{"weak password",func(c *Config){c.Users[0].Password="short"}},
		{"invalid username",func(c *Config){c.Users[0].Username="bad user"}},
		{"duplicate username",func(c *Config){c.Users=append(c.Users,Credential{Username:"ALICE",Password:"another-long-password"})}},
	}
	for _, tt := range tests {
		t.Run(tt.name,func(t *testing.T){cfg:=base;cfg.Users=append([]Credential(nil),base.Users...);tt.mutate(&cfg);if _,err:=Render(cfg);err==nil{t.Fatal("expected validation error")}})
	}
}

func TestRenderEscapesCredentialValues(t *testing.T) {
	got,err:=Render(Config{Domain:"proxy.example.com",ProbeDomain:"gate.example.com",Port:443,AdminPort:2019,Users:[]Credential{{Username:"alice",Password:"long-secret \"quoted\" value"}}})
	if err!=nil{t.Fatal(err)}
	if !strings.Contains(got, "\"long-secret \\\"quoted\\\" value\"") { t.Fatalf("password was not safely quoted: %s",got) }
}

func TestRenderAllSupportsMultipleDomainProfiles(t *testing.T){
 users:=[]Credential{{Username:"alice",Password:"long-secret-password"}}
 got,err:=RenderAll([]Config{
  {Domain:"proxy-one.example.com",ProbeDomain:"gate-one.example.com",Port:443,AdminPort:2019,Users:users},
  {Domain:"proxy-two.example.com",ProbeDomain:"gate-two.example.com",Port:443,AdminPort:2019,Users:users},
 })
 if err!=nil{t.Fatal(err)}
 if strings.Count(got,"admin 127.0.0.1:2019")!=1||strings.Count(got,"forward_proxy")!=2{t.Fatalf("unexpected multi-domain config: %s",got)}
 if !strings.Contains(got,"@np_profile_1 expression")||!strings.Contains(got,"http.request.tls.server_name")||!strings.Contains(got,"proxy-two.example.com")||!strings.Contains(got,"gate-two.example.com"){t.Fatalf("second SNI profile missing or not matched by TLS SNI: %s",got)}
}
func TestRenderAllRejectsDuplicateHosts(t *testing.T){
 users:=[]Credential{{Username:"alice",Password:"long-secret-password"}}
 cfg:=Config{Domain:"proxy.example.com",ProbeDomain:"gate.example.com",Port:443,AdminPort:2019,Users:users}
 other:=Config{Domain:"proxy.example.com",ProbeDomain:"gate-two.example.com",Port:443,AdminPort:2019,Users:users}
 if _,err:=RenderAll([]Config{cfg,other});err==nil{t.Fatal("duplicate host accepted")}
}

func TestRenderRoutesProxyAndProbeToSeparateDecoySites(t *testing.T) {
 got,err:=Render(Config{
  Domain:"proxy.example.com",ProbeDomain:"gate.example.com",Port:443,AdminPort:2019,
  ProxySiteDir:"/opt/naiveproxy/data/sites/site-one",ProbeSiteDir:"/opt/naiveproxy/data/sites/site-two",
  Users:[]Credential{{Username:"alice",Password:"long-secret-password"}},
 })
 if err!=nil{t.Fatal(err)}
 for _,want:=range []string{
  "@np_proxy_page_0 expression",
  "root * \"/opt/naiveproxy/data/sites/site-one\"",
  "@np_probe_page_0 expression",
  "root * \"/opt/naiveproxy/data/sites/site-two\"",
  "{http.request.method} == \\\"CONNECT\\\"",
  "probe_resistance gate.example.com",
 } {
  if !strings.Contains(got,want){t.Errorf("missing %q in generated config:\\n%s",want,got)}
 }
 if strings.Count(got,"file_server")!=2{t.Fatalf("expected exactly two static site handlers:\\n%s",got)}
}
func TestRenderRejectsOnlyOneDecoySiteDirectory(t *testing.T) {
 cfg:=Config{Domain:"proxy.example.com",ProbeDomain:"gate.example.com",Port:443,AdminPort:2019,ProxySiteDir:"/opt/site-one",Users:[]Credential{{Username:"alice",Password:"long-secret-password"}}}
 if _,err:=Render(cfg);err==nil{t.Fatal("one-sided decoy site configuration accepted")}
}

func TestRenderMountsPanelUnderSecretBasePathOnProbeHost(t *testing.T) {
 basePath := "/p-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
 got,err:=Render(Config{Domain:"proxy.example.com",ProbeDomain:"gate.example.com",PanelBasePath:basePath,Port:443,AdminPort:2019,Users:[]Credential{{Username:"alice",Password:"long-secret-password"}}})
 if err!=nil{t.Fatal(err)}
 panelStart:=strings.Index(got,"@np_panel_0 {");if panelStart<0{t.Fatalf("panel matcher missing: %s",got)};panelEnd:=strings.Index(got[panelStart:],"\n\t\t}");if panelEnd<0||!strings.Contains(got[panelStart:panelStart+panelEnd],"gate.example.com"){t.Fatalf("panel path is not bound to the probe/panel hostname: %s",got)}
 for _,want:=range []string{ "path "+basePath+" "+basePath+"/*", "uri strip_prefix "+basePath, "reverse_proxy 127.0.0.1:8787" } {
  if !strings.Contains(got,want){t.Errorf("missing %q in Caddyfile:\\n%s",want,got)}
 }
 if strings.Contains(got,"panel.example.com"){t.Fatalf("panel must not require a third DNS hostname: %s",got)}
}

func TestRenderRejectsInvalidPanelBasePath(t *testing.T) {
 cfg:=Config{Domain:"proxy.example.com",ProbeDomain:"gate.example.com",PanelBasePath:"/admin",Port:443,AdminPort:2019,Users:[]Credential{{Username:"alice",Password:"long-secret-password"}}}
 if _,err:=Render(cfg);err==nil{t.Fatal("non-random panel BasePath accepted")}
}


func TestRenderAllMountsPanelBasePathOnEachProbeHostname(t *testing.T) {
 basePath:="/p-bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
 users:=[]Credential{{Username:"alice",Password:"long-secret-password"}}
 got,err:=RenderAll([]Config{
  {Domain:"proxy-one.example.com",ProbeDomain:"gate-one.example.com",PanelBasePath:basePath,Port:443,AdminPort:2019,Users:users},
  {Domain:"proxy-two.example.net",ProbeDomain:"gate-two.example.net",PanelBasePath:basePath,Port:443,AdminPort:2019,Users:users},
 })
 if err!=nil{t.Fatal(err)}
 for _,host:=range []string{"gate-one.example.com","gate-two.example.net"}{
  marker:="expression {http.request.tls.server_name} == "+strconv.Quote(host)
  if !strings.Contains(got,marker){t.Errorf("panel BasePath is not routed on %s: %s",host,got)}
 }
}


func TestRenderAppliesImportedLegacyEgressAndPrivacySettings(t *testing.T) {
 settings:=&legacyconfig.Settings{
  Server:legacyconfig.ServerSettings{HTTP3:false,AutoHTTPSRedirects:false},
  Privacy:legacyconfig.PrivacySettings{ProbeSecret:"private-probe-secret",HideIP:false,HideVia:true},
  PAC:legacyconfig.PACSettings{Enabled:true,Path:"/pac/config.pac"},
  Egress:legacyconfig.EgressSettings{TargetPortsMode:"custom",TargetPorts:[]int{80,443,8443},ACLMode:"allowlist",ACLCustom:[]string{"192.0.2.0/24"},DialTimeout:"15s",MaxIdleConns:32,MaxIdleConnsPerHost:8},
 }
 cfg:=Config{Domain:"proxy.example.com",ProbeDomain:"gate.example.com",Port:443,AdminPort:2019,LegacySettings:settings,Users:[]Credential{{Username:"alice",Password:"long-secret-password"}}}
 got,err:=Render(cfg);if err!=nil{t.Fatal(err)}
 for _,want:=range []string{"order forward_proxy first","protocols h1 h2","auto_https disable_redirects","probe_resistance \"private-probe-secret\"","hide_via","serve_pac \"/pac/config.pac\"","ports 80 443 8443","allow 192.0.2.0/24","deny all","dial_timeout 15s","max_idle_conns 32","max_idle_conns_per_host 8"} {
  if !strings.Contains(got,want){t.Errorf("missing %q in rendered config:\\n%s",want,got)}
 }
 if strings.Contains(got,"\t\t\t\thide_ip"){t.Fatal("hide_ip must respect imported false value")}
}


func TestRenderPreservesLegacyTLSAndDecoyModes(t *testing.T) {
 baseSettings:=&legacyconfig.Settings{
  Server:legacyconfig.ServerSettings{HTTP3:true,AutoHTTPSRedirects:true},
  TLS:legacyconfig.TLSSettings{Mode:"acme",ACMEEmail:"ops@example.com"},
  Decoy:legacyconfig.DecoySettings{Mode:"reverse_proxy",Upstream:"https://origin.example.net"},
  Egress:legacyconfig.EgressSettings{TargetPortsMode:"unrestricted",ACLMode:"hardened",DialTimeout:"30s",MaxIdleConns:256,MaxIdleConnsPerHost:8},
 }
 cfg:=Config{Domain:"proxy.example.com",ProbeDomain:"gate.example.com",Port:443,AdminPort:2019,TLSACMEEmail:"ops@example.com",LegacySettings:baseSettings,Users:[]Credential{{Username:"alice",Password:"long-secret-password"}}}
 got,err:=Render(cfg);if err!=nil{t.Fatal(err)}
 for _,want:=range []string{"tls \\"ops@example.com\\"","reverse_proxy \\"https://origin.example.net\\""}{if !strings.Contains(got,want){t.Errorf("missing %q:\\n%s",want,got)}}
 baseSettings.Decoy=legacyconfig.DecoySettings{Mode:"redirect",Redirect:"https://www.example.net/path"}
 got,err=Render(cfg);if err!=nil{t.Fatal(err)}
 if !strings.Contains(got,"redir \\"https://www.example.net/path\\" 302"){t.Fatalf("redirect decoy missing:\\n%s",got)}
 baseSettings.Decoy=legacyconfig.DecoySettings{Mode:"respond"}
 got,err=Render(cfg);if err!=nil{t.Fatal(err)}
 if !strings.Contains(got,"respond \\"Not Found\\" 404"){t.Fatalf("respond decoy missing:\\n%s",got)}
}


func TestRenderRespondDecoyUsesLegacyNotFoundResponse(t *testing.T) {
 settings:=&legacyconfig.Settings{
  Decoy:legacyconfig.DecoySettings{Mode:"respond",Title:"Ignored title"},
  Egress:legacyconfig.EgressSettings{TargetPortsMode:"unrestricted",ACLMode:"hardened",DialTimeout:"30s",MaxIdleConns:256,MaxIdleConnsPerHost:8},
  Egress:legacyconfig.EgressSettings{TargetPortsMode:"unrestricted",ACLMode:"hardened",DialTimeout:"30s",MaxIdleConns:256,MaxIdleConnsPerHost:8},
 }
 cfg:=Config{Domain:"proxy.example.com",ProbeDomain:"gate.example.com",Port:443,AdminPort:2019,LegacySettings:settings,Users:[]Credential{{Username:"alice",Password:"long-secret-password"}}}
 got,err:=Render(cfg);if err!=nil{t.Fatal(err)}
 if !strings.Contains(got,"respond \\"Not Found\\" 404"){t.Fatalf("legacy respond fallback not preserved:\\n%s",got)}
}
