package legacyconfig

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"net/url"
	"path/filepath"
	"time"
	"net"
)

// Settings is the complete schema_version=1 settings.json written by
// naiveproxy-manager.sh. Keeping the original semantics in a typed structure
// lets the database migration validate and preserve settings before Caddy is
// switched to the unified manager.
type Settings struct {
	SchemaVersion int             `json:"schema_version"`
	ManagerVersion string         `json:"manager_version"`
	Server ServerSettings        `json:"server"`
	TLS TLSSettings              `json:"tls"`
	Decoy DecoySettings          `json:"decoy"`
	Privacy PrivacySettings      `json:"privacy"`
	PAC PACSettings              `json:"pac"`
	Egress EgressSettings        `json:"egress"`
	Firewall FirewallSettings    `json:"firewall"`
	InstallMode string           `json:"install_mode"`
	ServerBuildMode string       `json:"server_build_mode"`
	UpstreamVersions UpstreamVersions `json:"upstream_versions"`
}

type ServerSettings struct {
	Domain string `json:"domain"`
	ListenPort int `json:"listen_port"`
	HTTP3 bool `json:"http3"`
	AutoHTTPSRedirects bool `json:"auto_https_redirects"`
}
type TLSSettings struct {
	Mode string `json:"mode"`
	ACMEEmail string `json:"acme_email"`
	Certificate string `json:"certificate"`
	PrivateKey string `json:"private_key"`
}
type DecoySettings struct {
	Mode string `json:"mode"`
	Upstream string `json:"upstream"`
	Redirect string `json:"redirect"`
	Title string `json:"title"`
	Root string `json:"root"`
}
type PrivacySettings struct {
	ProbeMode string `json:"probe_mode"`
	ProbeSecret string `json:"probe_secret"`
	HideIP bool `json:"hide_ip"`
	HideVia bool `json:"hide_via"`
	ExcludeActivityErrorLog bool `json:"exclude_activity_error_log"`
}
type PACSettings struct {
	Enabled bool `json:"enabled"`
	Path string `json:"path"`
}
type EgressSettings struct {
	TargetPortsMode string `json:"target_ports_mode"`
	TargetPorts []int `json:"target_ports"`
	ACLMode string `json:"acl_mode"`
	ACLCustom []string `json:"acl_custom"`
	Upstream string `json:"upstream"`
	DialTimeout string `json:"dial_timeout"`
	MaxIdleConns int `json:"max_idle_conns"`
	MaxIdleConnsPerHost int `json:"max_idle_conns_per_host"`
}
type FirewallSettings struct {
	ManageUFW bool `json:"manage_ufw"`
	OpenHTTPPort bool `json:"open_http_port"`
}
type UpstreamVersions struct {
	CaddyCore string `json:"caddy_core"`
	ServerRelease string `json:"server_release"`
	VendoredForwardproxyUpstreamCommit string `json:"vendored_forwardproxy_upstream_commit"`
	RecommendedClientRelease string `json:"recommended_client_release"`
}

var usernamePattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}package legacyconfig

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"net/url"
	"path/filepath"
	"time"
	"net"
)

// Settings is the complete schema_version=1 settings.json written by
// naiveproxy-manager.sh. Keeping the original semantics in a typed structure
// lets the database migration validate and preserve settings before Caddy is
// switched to the unified manager.
type Settings struct {
	SchemaVersion int             `json:"schema_version"`
	ManagerVersion string         `json:"manager_version"`
	Server ServerSettings        `json:"server"`
	TLS TLSSettings              `json:"tls"`
	Decoy DecoySettings          `json:"decoy"`
	Privacy PrivacySettings      `json:"privacy"`
	PAC PACSettings              `json:"pac"`
	Egress EgressSettings        `json:"egress"`
	Firewall FirewallSettings    `json:"firewall"`
	InstallMode string           `json:"install_mode"`
	ServerBuildMode string       `json:"server_build_mode"`
	UpstreamVersions UpstreamVersions `json:"upstream_versions"`
}

type ServerSettings struct {
	Domain string `json:"domain"`
	ListenPort int `json:"listen_port"`
	HTTP3 bool `json:"http3"`
	AutoHTTPSRedirects bool `json:"auto_https_redirects"`
}
type TLSSettings struct {
	Mode string `json:"mode"`
	ACMEEmail string `json:"acme_email"`
	Certificate string `json:"certificate"`
	PrivateKey string `json:"private_key"`
}
type DecoySettings struct {
	Mode string `json:"mode"`
	Upstream string `json:"upstream"`
	Redirect string `json:"redirect"`
	Title string `json:"title"`
	Root string `json:"root"`
}
type PrivacySettings struct {
	ProbeMode string `json:"probe_mode"`
	ProbeSecret string `json:"probe_secret"`
	HideIP bool `json:"hide_ip"`
	HideVia bool `json:"hide_via"`
	ExcludeActivityErrorLog bool `json:"exclude_activity_error_log"`
}
type PACSettings struct {
	Enabled bool `json:"enabled"`
	Path string `json:"path"`
}
type EgressSettings struct {
	TargetPortsMode string `json:"target_ports_mode"`
	TargetPorts []int `json:"target_ports"`
	ACLMode string `json:"acl_mode"`
	ACLCustom []string `json:"acl_custom"`
	Upstream string `json:"upstream"`
	DialTimeout string `json:"dial_timeout"`
	MaxIdleConns int `json:"max_idle_conns"`
	MaxIdleConnsPerHost int `json:"max_idle_conns_per_host"`
}
type FirewallSettings struct {
	ManageUFW bool `json:"manage_ufw"`
	OpenHTTPPort bool `json:"open_http_port"`
}
type UpstreamVersions struct {
	CaddyCore string `json:"caddy_core"`
	ServerRelease string `json:"server_release"`
	VendoredForwardproxyUpstreamCommit string `json:"vendored_forwardproxy_upstream_commit"`
	RecommendedClientRelease string `json:"recommended_client_release"`
}

)
var domainPattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)+package legacyconfig

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"net/url"
	"path/filepath"
	"time"
	"net"
)

// Settings is the complete schema_version=1 settings.json written by
// naiveproxy-manager.sh. Keeping the original semantics in a typed structure
// lets the database migration validate and preserve settings before Caddy is
// switched to the unified manager.
type Settings struct {
	SchemaVersion int             `json:"schema_version"`
	ManagerVersion string         `json:"manager_version"`
	Server ServerSettings        `json:"server"`
	TLS TLSSettings              `json:"tls"`
	Decoy DecoySettings          `json:"decoy"`
	Privacy PrivacySettings      `json:"privacy"`
	PAC PACSettings              `json:"pac"`
	Egress EgressSettings        `json:"egress"`
	Firewall FirewallSettings    `json:"firewall"`
	InstallMode string           `json:"install_mode"`
	ServerBuildMode string       `json:"server_build_mode"`
	UpstreamVersions UpstreamVersions `json:"upstream_versions"`
}

type ServerSettings struct {
	Domain string `json:"domain"`
	ListenPort int `json:"listen_port"`
	HTTP3 bool `json:"http3"`
	AutoHTTPSRedirects bool `json:"auto_https_redirects"`
}
type TLSSettings struct {
	Mode string `json:"mode"`
	ACMEEmail string `json:"acme_email"`
	Certificate string `json:"certificate"`
	PrivateKey string `json:"private_key"`
}
type DecoySettings struct {
	Mode string `json:"mode"`
	Upstream string `json:"upstream"`
	Redirect string `json:"redirect"`
	Title string `json:"title"`
	Root string `json:"root"`
}
type PrivacySettings struct {
	ProbeMode string `json:"probe_mode"`
	ProbeSecret string `json:"probe_secret"`
	HideIP bool `json:"hide_ip"`
	HideVia bool `json:"hide_via"`
	ExcludeActivityErrorLog bool `json:"exclude_activity_error_log"`
}
type PACSettings struct {
	Enabled bool `json:"enabled"`
	Path string `json:"path"`
}
type EgressSettings struct {
	TargetPortsMode string `json:"target_ports_mode"`
	TargetPorts []int `json:"target_ports"`
	ACLMode string `json:"acl_mode"`
	ACLCustom []string `json:"acl_custom"`
	Upstream string `json:"upstream"`
	DialTimeout string `json:"dial_timeout"`
	MaxIdleConns int `json:"max_idle_conns"`
	MaxIdleConnsPerHost int `json:"max_idle_conns_per_host"`
}
type FirewallSettings struct {
	ManageUFW bool `json:"manage_ufw"`
	OpenHTTPPort bool `json:"open_http_port"`
}
type UpstreamVersions struct {
	CaddyCore string `json:"caddy_core"`
	ServerRelease string `json:"server_release"`
	VendoredForwardproxyUpstreamCommit string `json:"vendored_forwardproxy_upstream_commit"`
	RecommendedClientRelease string `json:"recommended_client_release"`
}

)
var emailPattern = regexp.MustCompile(`^[^[:space:]@]+@[^[:space:]@]+\\.[^[:space:]@]+package legacyconfig

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"net/url"
	"path/filepath"
	"time"
	"net"
)

// Settings is the complete schema_version=1 settings.json written by
// naiveproxy-manager.sh. Keeping the original semantics in a typed structure
// lets the database migration validate and preserve settings before Caddy is
// switched to the unified manager.
type Settings struct {
	SchemaVersion int             `json:"schema_version"`
	ManagerVersion string         `json:"manager_version"`
	Server ServerSettings        `json:"server"`
	TLS TLSSettings              `json:"tls"`
	Decoy DecoySettings          `json:"decoy"`
	Privacy PrivacySettings      `json:"privacy"`
	PAC PACSettings              `json:"pac"`
	Egress EgressSettings        `json:"egress"`
	Firewall FirewallSettings    `json:"firewall"`
	InstallMode string           `json:"install_mode"`
	ServerBuildMode string       `json:"server_build_mode"`
	UpstreamVersions UpstreamVersions `json:"upstream_versions"`
}

type ServerSettings struct {
	Domain string `json:"domain"`
	ListenPort int `json:"listen_port"`
	HTTP3 bool `json:"http3"`
	AutoHTTPSRedirects bool `json:"auto_https_redirects"`
}
type TLSSettings struct {
	Mode string `json:"mode"`
	ACMEEmail string `json:"acme_email"`
	Certificate string `json:"certificate"`
	PrivateKey string `json:"private_key"`
}
type DecoySettings struct {
	Mode string `json:"mode"`
	Upstream string `json:"upstream"`
	Redirect string `json:"redirect"`
	Title string `json:"title"`
	Root string `json:"root"`
}
type PrivacySettings struct {
	ProbeMode string `json:"probe_mode"`
	ProbeSecret string `json:"probe_secret"`
	HideIP bool `json:"hide_ip"`
	HideVia bool `json:"hide_via"`
	ExcludeActivityErrorLog bool `json:"exclude_activity_error_log"`
}
type PACSettings struct {
	Enabled bool `json:"enabled"`
	Path string `json:"path"`
}
type EgressSettings struct {
	TargetPortsMode string `json:"target_ports_mode"`
	TargetPorts []int `json:"target_ports"`
	ACLMode string `json:"acl_mode"`
	ACLCustom []string `json:"acl_custom"`
	Upstream string `json:"upstream"`
	DialTimeout string `json:"dial_timeout"`
	MaxIdleConns int `json:"max_idle_conns"`
	MaxIdleConnsPerHost int `json:"max_idle_conns_per_host"`
}
type FirewallSettings struct {
	ManageUFW bool `json:"manage_ufw"`
	OpenHTTPPort bool `json:"open_http_port"`
}
type UpstreamVersions struct {
	CaddyCore string `json:"caddy_core"`
	ServerRelease string `json:"server_release"`
	VendoredForwardproxyUpstreamCommit string `json:"vendored_forwardproxy_upstream_commit"`
	RecommendedClientRelease string `json:"recommended_client_release"`
}

)
var durationPattern = regexp.MustCompile(`^[1-9][0-9]*(ms|s|m|h)package legacyconfig

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"net/url"
	"path/filepath"
	"time"
	"net"
)

// Settings is the complete schema_version=1 settings.json written by
// naiveproxy-manager.sh. Keeping the original semantics in a typed structure
// lets the database migration validate and preserve settings before Caddy is
// switched to the unified manager.
type Settings struct {
	SchemaVersion int             `json:"schema_version"`
	ManagerVersion string         `json:"manager_version"`
	Server ServerSettings        `json:"server"`
	TLS TLSSettings              `json:"tls"`
	Decoy DecoySettings          `json:"decoy"`
	Privacy PrivacySettings      `json:"privacy"`
	PAC PACSettings              `json:"pac"`
	Egress EgressSettings        `json:"egress"`
	Firewall FirewallSettings    `json:"firewall"`
	InstallMode string           `json:"install_mode"`
	ServerBuildMode string       `json:"server_build_mode"`
	UpstreamVersions UpstreamVersions `json:"upstream_versions"`
}

type ServerSettings struct {
	Domain string `json:"domain"`
	ListenPort int `json:"listen_port"`
	HTTP3 bool `json:"http3"`
	AutoHTTPSRedirects bool `json:"auto_https_redirects"`
}
type TLSSettings struct {
	Mode string `json:"mode"`
	ACMEEmail string `json:"acme_email"`
	Certificate string `json:"certificate"`
	PrivateKey string `json:"private_key"`
}
type DecoySettings struct {
	Mode string `json:"mode"`
	Upstream string `json:"upstream"`
	Redirect string `json:"redirect"`
	Title string `json:"title"`
	Root string `json:"root"`
}
type PrivacySettings struct {
	ProbeMode string `json:"probe_mode"`
	ProbeSecret string `json:"probe_secret"`
	HideIP bool `json:"hide_ip"`
	HideVia bool `json:"hide_via"`
	ExcludeActivityErrorLog bool `json:"exclude_activity_error_log"`
}
type PACSettings struct {
	Enabled bool `json:"enabled"`
	Path string `json:"path"`
}
type EgressSettings struct {
	TargetPortsMode string `json:"target_ports_mode"`
	TargetPorts []int `json:"target_ports"`
	ACLMode string `json:"acl_mode"`
	ACLCustom []string `json:"acl_custom"`
	Upstream string `json:"upstream"`
	DialTimeout string `json:"dial_timeout"`
	MaxIdleConns int `json:"max_idle_conns"`
	MaxIdleConnsPerHost int `json:"max_idle_conns_per_host"`
}
type FirewallSettings struct {
	ManageUFW bool `json:"manage_ufw"`
	OpenHTTPPort bool `json:"open_http_port"`
}
type UpstreamVersions struct {
	CaddyCore string `json:"caddy_core"`
	ServerRelease string `json:"server_release"`
	VendoredForwardproxyUpstreamCommit string `json:"vendored_forwardproxy_upstream_commit"`
	RecommendedClientRelease string `json:"recommended_client_release"`
}

)
var passwordPattern = regexp.MustCompile(`^[A-Za-z0-9._~!$()*+,=@%/-]{12,128}$`)

type User struct {
	Username string
	Password string
}

// ReadSettings parses the legacy file strictly: unknown fields, malformed
// values, trailing JSON and unsupported schema versions fail before migration.
func ReadSettings(path string) (Settings, error) {
	file, err := os.Open(path)
	if err != nil { return Settings{}, fmt.Errorf("open legacy settings: %w", err) }
	defer file.Close()
	decoder := json.NewDecoder(file)
	decoder.DisallowUnknownFields()
	var settings Settings
	if err := decoder.Decode(&settings); err != nil { return Settings{}, fmt.Errorf("decode legacy settings: %w", err) }
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF { return Settings{}, fmt.Errorf("legacy settings must contain exactly one JSON object") }
	if settings.SchemaVersion != 1 { return Settings{}, fmt.Errorf("unsupported legacy settings schema_version %d", settings.SchemaVersion) }
	if err := settings.Validate(); err != nil { return Settings{}, err }
	return settings, nil
}

func (s Settings) Validate() error {
	if len(s.Server.Domain)>253 || !domainPattern.MatchString(strings.ToLower(s.Server.Domain)) || net.ParseIP(s.Server.Domain)!=nil || s.Server.ListenPort < 1 || s.Server.ListenPort > 65535 {
		return fmt.Errorf("legacy settings contain an invalid server domain or listen_port")
	}
	if s.TLS.Mode != "acme" && s.TLS.Mode != "existing" { return fmt.Errorf("unsupported legacy TLS mode %q", s.TLS.Mode) }
	if s.TLS.Mode == "existing" && (s.TLS.Certificate == "" || s.TLS.PrivateKey == "") {
		return fmt.Errorf("legacy existing TLS mode requires certificate and private_key paths")
	}
	switch s.Decoy.Mode {
	case "static":
		if s.Decoy.Root=="" || !filepath.IsAbs(s.Decoy.Root) { return fmt.Errorf("legacy decoy root must be an absolute path") }
	case "reverse_proxy":
		u,err:=url.Parse(s.Decoy.Upstream); if err!=nil || u.Scheme!="https" || u.Host=="" || u.User!=nil { return fmt.Errorf("legacy decoy upstream must be a valid HTTPS URL") }
	case "redirect":
		u,err:=url.Parse(s.Decoy.Redirect); if err!=nil || u.Scheme!="https" || u.Host=="" || u.User!=nil { return fmt.Errorf("legacy decoy redirect must be a valid HTTPS URL") }
	case "respond":
	default: return fmt.Errorf("unsupported legacy decoy mode %q", s.Decoy.Mode)
	}
	if s.TLS.Mode=="existing" && (!filepath.IsAbs(s.TLS.Certificate)||!filepath.IsAbs(s.TLS.PrivateKey)) { return fmt.Errorf("legacy TLS certificate and key paths must be absolute") }
	if s.TLS.ACMEEmail!="" && !emailPattern.MatchString(s.TLS.ACMEEmail) { return fmt.Errorf("legacy ACME email is invalid") }
	if len(s.Decoy.Title)<1 || len(s.Decoy.Title)>80 || strings.ContainsAny(s.Decoy.Title,"\r\n") { return fmt.Errorf("legacy decoy title is invalid") }
	if len(s.Privacy.ProbeSecret)>253 || !domainPattern.MatchString(strings.ToLower(s.Privacy.ProbeSecret)) || net.ParseIP(s.Privacy.ProbeSecret)!=nil { return fmt.Errorf("legacy probe secret must be a DNS name") }
	if s.Egress.Upstream!="" { return fmt.Errorf("legacy upstream hop is unsupported by this build; refusing to silently change proxy egress") }
	if s.Privacy.ProbeMode != "secret_domain" { return fmt.Errorf("unsupported legacy probe mode %q", s.Privacy.ProbeMode) }
	switch s.Egress.TargetPortsMode {
	case "web", "common", "custom", "unrestricted":
	default: return fmt.Errorf("unsupported legacy target_ports_mode %q", s.Egress.TargetPortsMode)
	}
	switch s.Egress.ACLMode {
	case "plugin_default", "hardened", "custom_deny", "allowlist":
	default: return fmt.Errorf("unsupported legacy acl_mode %q", s.Egress.ACLMode)
	}
	if s.Egress.MaxIdleConns < 1 || s.Egress.MaxIdleConnsPerHost < 1 || s.Egress.DialTimeout == "" {
		return fmt.Errorf("legacy egress connection settings are incomplete")
	}
	if !durationPattern.MatchString(s.Egress.DialTimeout) { return fmt.Errorf("legacy egress dial_timeout is invalid") }; if _, err := time.ParseDuration(s.Egress.DialTimeout); err != nil {
		return fmt.Errorf("legacy egress dial_timeout is invalid")
	}
	aclPattern := regexp.MustCompile("^[A-Za-z0-9.*:/_-]+$")
	if (s.Egress.ACLMode=="custom_deny" || s.Egress.ACLMode=="allowlist") && len(s.Egress.ACLCustom)==0 { return fmt.Errorf("legacy custom ACL mode requires at least one rule") }
	if s.Egress.TargetPortsMode!="unrestricted" && len(s.Egress.TargetPorts)==0 { return fmt.Errorf("legacy target ports mode requires at least one port") }
	seenPorts:=map[int]bool{}
	for _, port := range s.Egress.TargetPorts { if seenPorts[port] { return fmt.Errorf("legacy target ports contains a duplicate") }; seenPorts[port]=true }
	for _, rule := range s.Egress.ACLCustom {
		if !aclPattern.MatchString(rule) { return fmt.Errorf("legacy ACL contains an invalid rule") }
	}
	for _, port := range s.Egress.TargetPorts {
		if port < 1 || port > 65535 { return fmt.Errorf("legacy target port %d is invalid", port) }
	}
	return nil
}

// ReadUsers reads the tab-separated legacy credential file without logging or
// transforming passwords. Duplicate names and malformed records are rejected.
func ReadUsers(path string) ([]User, error) {
	file, err := os.Open(path)
	if err != nil { return nil, fmt.Errorf("open legacy users: %w", err) }
	defer file.Close()
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 4096), 16*1024)
	users := make([]User, 0)
	seen := make(map[string]struct{})
	line := 0
	for scanner.Scan() {
		line++
		raw := strings.TrimSuffix(scanner.Text(), "\r")
		if raw == "" { continue }
		if strings.Count(raw, "\t") != 1 { return nil, fmt.Errorf("legacy users line %d must contain exactly two tab-separated fields", line) }
		parts := strings.SplitN(raw, "\t", 2)
		user := User{Username: parts[0], Password: parts[1]}
		if !usernamePattern.MatchString(user.Username) { return nil, fmt.Errorf("legacy users line %d has an invalid username", line) }
		if !passwordPattern.MatchString(user.Password) { return nil, fmt.Errorf("legacy users line %d has an invalid password format", line) }
		key := strings.ToLower(user.Username)
		if _, ok := seen[key]; ok { return nil, fmt.Errorf("legacy users contains duplicate username %q", user.Username) }
		seen[key] = struct{}{}
		users = append(users, user)
		if len(users) > 500 { return nil, fmt.Errorf("legacy users exceeds the 500-user limit") }
	}
	if err := scanner.Err(); err != nil { return nil, fmt.Errorf("read legacy users: %w", err) }
	return users, nil
}

// MarshalCanonical returns stable JSON for durable storage and migration
// comparisons. It never includes user credentials.
func (s Settings) MarshalCanonical() ([]byte, error) {
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(s); err != nil { return nil, err }
	return out.Bytes(), nil
}
