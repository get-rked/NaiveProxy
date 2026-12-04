package settings

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadSettingsPreservesAllSections(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	raw := `{
	  "schema_version":1,"manager_version":"1",
	  "server":{"domain":"proxy.example.com","listen_port":443,"http3":true,"auto_https_redirects":false},
	  "tls":{"mode":"acme","acme_email":"","certificate":"","private_key":""},
	  "decoy":{"mode":"static","upstream":"","redirect":"","title":"Welcome","root":"/srv/www"},
	  "privacy":{"probe_mode":"secret_domain","probe_secret":"probe.example.com","hide_ip":true,"hide_via":true,"exclude_activity_error_log":true},
	  "pac":{"enabled":true,"path":"/secret/pac.pac"},
	  "egress":{"target_ports_mode":"custom","target_ports":[80,443,8443],"acl_mode":"allowlist","acl_custom":["203.0.113.0/24"],"upstream":"","dial_timeout":"30s","max_idle_conns":256,"max_idle_conns_per_host":8},
	  "firewall":{"manage_ufw":true,"open_http_port":false},
	  "install_mode":"quick","server_build_mode":"source_patched",
	  "upstream_versions":{"caddy_core":"v2.11.4","server_release":"v2.11.4","vendored_forwardproxy_upstream_commit":"abc","recommended_client_release":"v1"}
	}`
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil { t.Fatal(err) }
	got, err := ReadInitialSettings(path)
	if err != nil { t.Fatal(err) }
	if !got.PAC.Enabled || got.Egress.ACLMode != "allowlist" || len(got.Egress.TargetPorts) != 3 || got.Server.AutoHTTPSRedirects {
		t.Fatalf("initial settings were not preserved: %+v", got)
	}
}

func TestReadUsersRejectsDuplicatesAndPreservesCredentials(t *testing.T) {
	path := filepath.Join(t.TempDir(), "users.tsv")
	if err := os.WriteFile(path, []byte("alice\t0123456789ab\n"), 0600); err != nil { t.Fatal(err) }
	got, err := ReadInitialUsers(path)
	if err != nil { t.Fatal(err) }
	if len(got) != 1 || got[0].Username != "alice" || got[0].Password != "0123456789ab" {
		t.Fatalf("unexpected imported credentials: %+v", got)
	}
	if err := os.WriteFile(path, []byte("alice\t0123456789ab\nALICE\t0123456789ab\n"), 0600); err != nil { t.Fatal(err) }
	if _, err := ReadInitialUsers(path); err == nil { t.Fatal("expected duplicate username rejection") }
}

func TestReadSettingsRejectsUnknownFields(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	raw := `{"schema_version":1,"unexpected":true}`
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil { t.Fatal(err) }
	if _, err := ReadInitialSettings(path); err == nil { t.Fatal("expected strict schema rejection") }
}


func TestValidateRejectsUnsafeTLSDecoyAndUnsupportedUpstream(t *testing.T) {
 base:=Settings{
  SchemaVersion:1,
  Server:ServerSettings{Domain:"proxy.example.com",ListenPort:443},
  TLS:TLSSettings{Mode:"existing",Certificate:"/etc/naiveproxy/cert.pem",PrivateKey:"/etc/naiveproxy/key.pem"},
  Decoy:DecoySettings{Mode:"reverse_proxy",Upstream:"https://origin.example.com",Title:"Welcome"},
  Privacy:PrivacySettings{ProbeMode:"secret_domain",ProbeSecret:"gate.example.com"},
  Egress:EgressSettings{TargetPortsMode:"unrestricted",ACLMode:"hardened",DialTimeout:"30s",MaxIdleConns:256,MaxIdleConnsPerHost:8},
 }
 if err:=base.Validate();err!=nil{t.Fatalf("valid initial settings rejected: %v",err)}
 bad:=base;bad.TLS.Certificate="relative/cert.pem";if bad.Validate()==nil{t.Fatal("relative TLS path accepted")}
 bad=base;bad.Decoy.Upstream="http://origin.example.com";if bad.Validate()==nil{t.Fatal("non-HTTPS decoy upstream accepted")}
 bad=base;bad.Egress.Upstream="https://hop.example.com";if bad.Validate()==nil{t.Fatal("unsupported upstream hop accepted")}
}


func TestValidateRejectsInvalidLegacyValues(t *testing.T) {
 base:=Settings{
  SchemaVersion:1,
  Server:ServerSettings{Domain:"proxy.example.com",ListenPort:443},
  TLS:TLSSettings{Mode:"acme"},
  Decoy:DecoySettings{Mode:"static",Title:"Welcome",Root:"/opt/naiveproxy/www"},
  Privacy:PrivacySettings{ProbeMode:"secret_domain",ProbeSecret:"gate.example.com"},
  Egress:EgressSettings{TargetPortsMode:"web",TargetPorts:[]int{80,443},ACLMode:"hardened",DialTimeout:"30s",MaxIdleConns:256,MaxIdleConnsPerHost:8},
 }
 if err:=base.Validate();err!=nil{t.Fatalf("valid settings rejected: %v",err)}
 bad:=base;bad.Server.Domain="127.0.0.1";if bad.Validate()==nil{t.Fatal("IP address accepted as server domain")}
 bad=base;bad.Privacy.ProbeSecret="";if bad.Validate()==nil{t.Fatal("empty probe secret accepted")}
 bad=base;bad.Decoy.Title="bad\nheader";if bad.Validate()==nil{t.Fatal("multiline decoy title accepted")}
}
