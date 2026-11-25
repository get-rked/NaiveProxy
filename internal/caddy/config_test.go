package caddy

import (
	"strings"
	"testing"
)

func TestRenderProducesAuthenticatedForwardProxy(t *testing.T) {
	got, err := Render(Config{
		Domain: "Proxy.Example.com", ProbeDomain: "gate.example.com",
		Port: 443, AdminPort: 2019,
		Users: []Credential{{Username: "alice", Password: "long-secret-password"}},
	})
	if err != nil { t.Fatal(err) }
	for _, want := range []string{
		"admin 127.0.0.1:2019", ":443, proxy.example.com, gate.example.com", "forward_proxy",
		"basic_auth \"alice\" \"long-secret-password\"", "probe_resistance gate.example.com",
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
