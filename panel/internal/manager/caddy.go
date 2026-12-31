// Package manager owns local management decisions. The installer only supplies
// filesystem locations and applies the staged result under its transaction lock.
package manager

import (
	"naiveproxy-panel/internal/accounts"
	"naiveproxy-panel/internal/clientconfig"

	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

type Plan struct {
	Server struct {
		Client    *clientconfig.Options `json:"client"`
		Domain    string
		HTTP3     bool
		UOT       bool
		TFO       *bool
		Port      int      `json:"listen_port"`
		Redirects bool     `json:"auto_https_redirects"`
		Protected []string `json:"protected_addresses"`
	}
	TLS struct {
		Mode, Certificate string
		Key               string `json:"private_key"`
		Email             string `json:"acme_email"`
	}
	Decoy   struct{ Mode, Root, Redirect, Upstream string }
	Privacy struct {
		Probe   string `json:"probe_secret"`
		HideIP  bool   `json:"hide_ip"`
		HideVia bool   `json:"hide_via"`
		Exclude *bool  `json:"exclude_activity_error_log"`
	}
	PAC struct {
		Enabled bool
		Path    string
	}
	Egress struct {
		Upstream string
		Preset   string   `json:"acl_preset"`
		Ports    []int    `json:"target_ports"`
		Mode     string   `json:"target_ports_mode"`
		ACL      string   `json:"acl_mode"`
		Custom   []string `json:"acl_custom"`
		Timeout  string   `json:"dial_timeout"`
		Idle     int      `json:"max_idle_conns"`
		PerHost  int      `json:"max_idle_conns_per_host"`
	}
}

var hostLabel = regexp.MustCompile("^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$")

func domain(s string) bool {
	if len(s) < 4 || len(s) > 253 || !strings.Contains(s, ".") {
		return false
	}
	for _, part := range strings.Split(s, ".") {
		if !hostLabel.MatchString(part) {
			return false
		}
	}
	return true
}
func readPlan(path string) (Plan, error) {
	var p Plan
	raw, err := os.ReadFile(path)
	if err != nil {
		return p, err
	}
	if err = json.Unmarshal(raw, &p); err != nil {
		return p, err
	}
	p.Server.Domain = strings.ToLower(p.Server.Domain)
	p.Privacy.Probe = strings.ToLower(p.Privacy.Probe)
	if p.Egress.Preset == "" {
		p.Egress.Preset = "maximum"
	}
	return p, nil
}
func ranges(preset string) ([]string, error) {
	if preset != "basic" && preset != "balanced" && preset != "maximum" {
		return nil, errors.New("invalid ACL preset")
	}
	var out []string
	for _, cidr := range hardened {
		switch cidr {
		case "192.0.2.0/24", "198.51.100.0/24", "203.0.113.0/24", "2001:db8::/32", "3fff::/20":
			if preset == "basic" {
				continue
			}
		case "100::/64", "100:0:0:1::/64", "2001:10::/28":
			if preset != "maximum" {
				continue
			}
		}
		out = append(out, cidr)
	}
	return out, nil
}

const headers = `header {
    >Content-Security-Policy "sandbox; default-src 'none'; script-src 'none'; connect-src 'none'; style-src 'unsafe-inline' https:; img-src * data: blob:; font-src data: https:; media-src data: https:; object-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"
    >X-Content-Type-Options "nosniff"
    >Referrer-Policy "no-referrer"
    >X-Frame-Options "DENY"
    >Cache-Control "no-store"
}`

func headerBlock(indent string) string {
	return indent + strings.ReplaceAll(headers, "\n", "\n"+indent) + "\n"
}
func decoys(b *strings.Builder, root, staged, html string, hosts []string) error {
	sites := map[string]bool{}
	allowed := func(name string) bool {
		for _, h := range hosts {
			if h == name {
				return true
			}
		}
		return false
	}
	info, err := os.Lstat(root)
	if err == nil {
		if !info.IsDir() {
			return errors.New("unsafe decoy root")
		}
		dirs, err := os.ReadDir(root)
		if err != nil {
			return err
		}
		for _, dir := range dirs {
			if !dir.IsDir() || !domain(dir.Name()) {
				return errors.New("unsafe decoy directory")
			}
			if allowed(dir.Name()) {
				sites[dir.Name()] = true
			}
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if staged != "" && html != "" {
		if !allowed(staged) {
			return errors.New("unconfigured decoy domain")
		}
		sites[staged] = true
	}
	var names []string
	for name := range sites {
		names = append(names, name)
	}
	sort.Strings(names)
	for i, name := range names {
		dir := filepath.Join(root, name)
		page, err := os.Lstat(filepath.Join(dir, "index.html"))
		if err == nil {
			if !page.Mode().IsRegular() || page.Size() > 2<<20 {
				return errors.New("unsafe decoy page")
			}
		} else if !os.IsNotExist(err) {
			return err
		} else if name != staged || html == "" {
			continue
		}
		fmt.Fprintf(b, "        @decoy_site_%d {\n            host %s\n            not method CONNECT\n        }\n        handle @decoy_site_%d {\n            root * %q\n", i, name, i, dir)
		b.WriteString(headerBlock("            ") + "            file_server\n        }\n")
	}
	return nil
}
func render(a []string) error {
	if len(a) != 8 {
		return invalid
	}
	p, err := readPlan(a[0])
	if err != nil {
		return err
	}
	users, err := accounts.Read(a[1])
	if err != nil {
		return err
	}
	base, policy, usage := a[2], a[3], a[4]
	if base != "" && !regexp.MustCompile("^[A-Za-z0-9_-]{32,64}$").MatchString(base) {
		return errors.New("invalid panel base path")
	}
	s, v, e := p.Server, p.Privacy, p.Egress
	if e.Upstream != "" {
		return errors.New("upstream incompatible with mandatory hardened ACL")
	}
	cidrs, err := ranges(e.Preset)
	if err != nil {
		return err
	}
	if !domain(s.Domain) || !ValidListenPort(s.Port) || len(s.Protected) > 2 {
		return invalid
	}
	hosts := []string{s.Domain}
	if v.Probe != "" {
		if !domain(v.Probe) || v.Probe == s.Domain {
			return invalid
		}
		hosts = append(hosts, v.Probe)
	}
	var protected []string
	for _, host := range hosts {
		protected = append(protected, strconv.Quote(host))
	}
	for _, addr := range s.Protected {
		ip, err := netip.ParseAddr(addr)
		if err != nil || ip.Zone() != "" {
			return invalid
		}
		protected = append(protected, strconv.Quote(ip.String()))
	}
	var b strings.Builder
	line := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }
	protocols := "h1 h2"
	if s.HTTP3 {
		protocols += " h3"
	}
	line("{\n    order forward_proxy first\n    admin unix//run/naiveproxy-live/admin.sock|0600\n    grace_period 20s\n    servers {\n        protocols %s\n    }", protocols)
	if s.Port != 443 {
		line("    https_port %d", s.Port)
	}
	if !s.Redirects {
		line("    auto_https disable_redirects")
	}
	if v.Exclude == nil || *v.Exclude {
		line("    log {\n        exclude http.log.error\n        exclude http.handlers.forward_proxy\n    }")
	}
	line("}\n\n:%d, %s {\n    encode zstd gzip", s.Port, strings.Join(hosts, ", "))
	if p.TLS.Mode == "existing" {
		line("    tls %q %q", p.TLS.Certificate, p.TLS.Key)
	} else if p.TLS.Email != "" {
		line("    tls %q", p.TLS.Email)
	}
	line("\n    route {")
	if base != "" {
		prefix := "/" + base
		line("        handle %q {\n            redir %q 308\n        }", prefix, prefix+"/")
		line("        handle_path %q {\n            reverse_proxy 127.0.0.1:8787 {\n                header_up X-Real-IP {remote_host}\n            }\n        }\n", prefix+"/*")
	}
	if err = decoys(&b, a[5], a[6], a[7], hosts); err != nil {
		return err
	}
	line("        forward_proxy {\n            live_users\n            policy_file %q\n            usage_file %q", policy, usage)
	for _, u := range users {
		line("            basic_auth %q %q", u[0], u[1])
	}
	if v.HideIP {
		line("            hide_ip")
	}
	if v.HideVia {
		line("            hide_via")
	}
	line("            probe_resistance %q", v.Probe)
	if p.PAC.Enabled {
		line("            serve_pac %q", p.PAC.Path)
	}
	protectedHosts := strings.Join(protected, " ")
	line("            hardened_acl %s\n            acl_preset %s", protectedHosts, e.Preset)
	if s.UOT {
		line("            uot_v2")
	}
	if e.Mode != "unrestricted" {
		var ports []string
		for _, port := range e.Ports {
			if port < 1 || port > 65535 {
				return invalid
			}
			ports = append(ports, strconv.Itoa(port))
		}
		if len(ports) == 0 {
			return invalid
		}
		line("            ports %s", strings.Join(ports, " "))
	}
	line("            acl {\n                deny %s\n                deny %s", strings.Join(cidrs, " "), protectedHosts)
	for _, rule := range e.Custom {
		if !regexp.MustCompile("^[a-zA-Z0-9._*/:-]+$").MatchString(rule) {
			return invalid
		}
	}
	switch e.ACL {
	case "allowlist", "custom_deny":
		if len(e.Custom) == 0 {
			return invalid
		}
		if e.ACL == "allowlist" {
			line("                allow %s\n                deny all", strings.Join(e.Custom, " "))
		} else {
			line("                deny %s\n                allow all", strings.Join(e.Custom, " "))
		}
	case "plugin_default", "hardened":
		line("                allow all")
	default:
		return invalid
	}
	if d, err := time.ParseDuration(e.Timeout); err != nil || d <= 0 {
		return invalid
	}
	line("            }\n            dial_timeout %s\n            max_idle_conns %d\n            max_idle_conns_per_host %d\n        }\n", e.Timeout, e.Idle, e.PerHost)
	d := p.Decoy
	switch d.Mode {
	case "static":
		b.WriteString(headerBlock("        "))
		line("        root * %q\n        file_server", d.Root)
	case "reverse_proxy":
		b.WriteString(headerBlock("        "))
		line("        reverse_proxy %q", d.Upstream)
	case "redirect":
		line("        redir %q 302", d.Redirect)
	default:
		line("        respond \"Not Found\" 404")
	}
	line("    }\n}\n")
	_, err = fmt.Print(b.String())
	return err
}

var hardened = []string{
	"0.0.0.0/8",
	"10.0.0.0/8",
	"100.64.0.0/10",
	"127.0.0.0/8",
	"169.254.0.0/16",
	"172.16.0.0/12",
	"192.0.0.0/24",
	"192.0.2.0/24",
	"192.88.99.0/24",
	"192.168.0.0/16",
	"198.18.0.0/15",
	"198.51.100.0/24",
	"203.0.113.0/24",
	"224.0.0.0/4",
	"240.0.0.0/4",
	"255.255.255.255/32",
	"168.63.129.16/32",
	"::/96",
	"::1/128",
	"64:ff9b::/96",
	"64:ff9b:1::/48",
	"100::/64",
	"100:0:0:1::/64",
	"2001::/32",
	"2001:2::/48",
	"2001:10::/28",
	"2001:db8::/32",
	"2002::/16",
	"3fff::/20",
	"5f00::/16",
	"fc00::/7",
	"fe80::/10",
	"fec0::/10",
	"ff00::/8",
}
