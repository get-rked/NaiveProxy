package clientconfig

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func Parse(link string) (Profile, error) {
	var p Profile
	u, err := url.Parse(strings.TrimSpace(link))
	if err != nil || u.Scheme != "naive+https" || u.User == nil || u.Hostname() == "" || u.Path != "" {
		return p, errors.New("invalid NaiveProxy URI")
	}
	params, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return Profile{}, errors.New("invalid NaiveProxy options")
	}
	for key, values := range params {
		expected, known := map[string]string{"padding": "1", "uot": "2", "tfo": "1"}[key]
		if !known || len(values) != 1 || values[0] != expected {
			return Profile{}, errors.New("invalid NaiveProxy option")
		}
	}
	p.UOT = params.Has("uot")
	if params.Has("padding") && !params.Has("tfo") {
		p.TFO = new(bool)
	}
	p.Username = u.User.Username()
	p.Password, _ = u.User.Password()
	if p.Username == "" || p.Password == "" {
		return p, errors.New("invalid NaiveProxy credentials")
	}
	p.Server = u.Hostname()
	p.Port = 443
	if u.Port() != "" {
		p.Port, err = strconv.Atoi(u.Port())
		if err != nil || p.Port < 1 || p.Port > 65535 {
			return Profile{}, errors.New("invalid NaiveProxy port")
		}
	}
	return p, nil
}
func (p Profile) Native(quic bool) map[string]string {
	scheme := "https"
	if quic {
		scheme = "quic"
	}
	host := p.Server
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	if p.Port != 443 {
		host += fmt.Sprintf(":%d", p.Port)
	}
	return map[string]string{"listen": "socks://127.0.0.1:1080", "proxy": scheme + "://" + escape(p.Username) + ":" + escape(p.Password) + "@" + host}
}

// Whitelist report fields. Credentials, upstream URLs and probe secrets never
// belong in the report, including on installations with older plan schemas.
func finishExport(raw []byte, dir string, count int, generator string, verified map[string]string) error {
	var plan struct {
		Version string `json:"manager_version"`
		Server  struct {
			Domain    string   `json:"domain"`
			Port      int      `json:"listen_port"`
			HTTP3     bool     `json:"http3"`
			Redirects bool     `json:"auto_https_redirects"`
			Addresses []string `json:"protected_addresses,omitempty"`
		}
		TLS, Decoy struct{ Mode string }
		Privacy    struct {
			ProbeMode string `json:"probe_mode"`
			HideIP    bool   `json:"hide_ip"`
			HideVia   bool   `json:"hide_via"`
		}
		Egress struct {
			Ports    string `json:"target_ports_mode"`
			ACL      string `json:"acl_mode"`
			Upstream string
		}
		Versions map[string]string `json:"upstream_versions"`
	}
	if err := json.Unmarshal(raw, &plan); err != nil {
		return err
	}
	report := map[string]any{"profile_generator": generator, "manager_version": plan.Version, "schema_version": 1, "server": plan.Server, "tls_mode": plan.TLS.Mode, "decoy_mode": plan.Decoy.Mode, "privacy": plan.Privacy, "egress": map[string]any{"target_ports_mode": plan.Egress.Ports, "acl_mode": plan.Egress.ACL, "upstream_configured": plan.Egress.Upstream != ""}, "user_count": count, "upstream_versions": plan.Versions}
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	if err = write(filepath.Join(dir, "install-report.json"), append(data, '\n')); err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var sums strings.Builder
	for _, entry := range entries {
		if !entry.Type().IsRegular() {
			return errors.New("unsafe client artifact")
		}
		if sum, ok := verified[entry.Name()]; ok {
			fmt.Fprintf(&sums, "%s  %s\n", sum, entry.Name())
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return err
		}
		fmt.Fprintf(&sums, "%x  %s\n", sha256.Sum256(data), entry.Name())
	}
	return write(filepath.Join(dir, "checksums.sha256"), []byte(sums.String()))
}
