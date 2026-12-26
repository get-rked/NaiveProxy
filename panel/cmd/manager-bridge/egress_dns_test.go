package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestEgressDNS(t *testing.T) {
	dir := t.TempDir()
	b := bridge{policyFile: filepath.Join(dir, "users-policy.json")}
	for _, tc := range []struct {
		v4, v6, ip, tls, want, strategy string
		warn                            bool
	}{
		{"", "", "1.1.1.1", "", "1.1.1.1", "prefer_ipv4", false},
		{"off", "", "1.1.1.1", "", "2606:4700:4700::1111", "prefer_ipv6", false},
		{"off", "2001:db8::1", "8.8.8.8", "dns.google", "2001:4860:4860::8888", "prefer_ipv6", false},
		{"off", "", "9.9.9.9", "", "2620:fe::fe", "prefer_ipv6", false},
		{"off", "", "1.1.1.1", "custom.example", "1.1.1.1", "prefer_ipv6", true},
		{"off", "", "192.0.2.1", "custom.example", "192.0.2.1", "prefer_ipv6", true},
		{"off", "", "2001:db8::2", "custom.example", "2001:db8::2", "prefer_ipv6", false},
		{"", "off", "2606:4700:4700::1111", "", "1.1.1.1", "prefer_ipv4", false},
	} {
		raw, _ := json.Marshal(outboundConfig{Default: "direct", SourceIPv4: tc.v4, SourceIPv6: tc.v6})
		if err := os.WriteFile(filepath.Join(dir, "outbounds.json"), raw, 0600); err != nil {
			t.Fatal(err)
		}
		policy := defaultClientRouting()
		policy.ProxyDNS, policy.ProxyDNSTLSName = tc.ip, tc.tls
		effective, err := b.egressDNS(policy)
		if err != nil || effective.dnsFamilyMismatch != tc.warn || policy.ProxyDNS != tc.ip {
			t.Fatal(tc, err)
		}
		for _, enabled := range []bool{false, true} {
			effective.Enabled = enabled
			profile, err := singBoxSubscriptionWithRouting("naive+https://user:pass@proxy.example.org:8443", effective)
			if err != nil {
				t.Fatal(err)
			}
			var cfg struct {
				DNS struct {
					Strategy string
					Servers  []struct {
						Tag, Server, Detour string
						TLS                 struct {
							Name string `json:"server_name"`
						}
					}
				}
			}
			if json.Unmarshal([]byte(profile), &cfg) != nil || len(cfg.DNS.Servers) != 3 {
				t.Fatal("bad DNS configuration")
			}
			servers := cfg.DNS.Servers
			remote := servers[2]
			if servers[0].Tag != "bootstrap-dns" || servers[1].Server != policy.DirectDNS || remote.Server != tc.want || remote.Detour != "naive-out" || remote.TLS.Name != policy.proxyDNSTLSName() || cfg.DNS.Strategy != tc.strategy {
				t.Fatal(tc, cfg.DNS)
			}
		}
	}
}

func TestSeparateDNSFamilies(t *testing.T) {
	dir := t.TempDir()
	b := bridge{policyFile: filepath.Join(dir, "policy.json")}
	p := defaultClientRouting()
	p.ProxyDNS6 = "2001:db8::53"
	p.ProxyDNS6TLSName = "DNS.Example.org"
	p.DirectDNS6 = "fd00::53"
	for _, tc := range []struct {
		v4, v6                string
		direct, prefer, want6 bool
	}{
		{"off", "", false, false, true}, {"", "off", true, true, false}, {"", "", true, true, true}, {"", "", false, false, false},
	} {
		raw, _ := json.Marshal(outboundConfig{Default: "direct", SourceIPv4: tc.v4, SourceIPv6: tc.v6})
		if err := os.WriteFile(filepath.Join(dir, "outbounds.json"), raw, 0600); err != nil {
			t.Fatal(err)
		}
		p.UseDirect6, p.PreferProxy6 = tc.direct, tc.prefer
		q, err := b.egressDNS(p)
		if err != nil {
			t.Fatal(err)
		}
		direct, proxy, tls := p.DirectDNS, p.ProxyDNS, "cloudflare-dns.com"
		if tc.direct {
			direct = p.DirectDNS6
		}
		if tc.want6 {
			proxy, tls = p.ProxyDNS6, "dns.example.org"
		}
		if q.DirectDNS != direct || q.ProxyDNS != proxy || q.proxyDNSTLSName() != tls {
			t.Fatalf("%+v: %+v", tc, q)
		}
	}
	for _, ip := range []string{"1.1.1.1", "::ffff:1.1.1.1", "fd00::1", "fe80::1%eth0", "::1", "::", "ff02::1"} {
		p.ProxyDNS6 = ip
		if p.validateDNS() == nil {
			t.Errorf("accepted %s", ip)
		}
	}
}

func TestCascadeDNSIndependentOfNextHop(t *testing.T) {
	dir := t.TempDir()
	b := bridge{policyFile: filepath.Join(dir, "policy.json")}
	var cfg outboundConfig
	if err := json.Unmarshal([]byte(`{"SourceIPv4":"off","Default":"pool","Groups":[{"Name":"pool","Mode":"manual","Members":["hop"]}],"Exits":[{"Name":"hop","Type":"naive"}],"Users":{"local":"direct","forced":"hop"}}`), &cfg); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		user          string
		prefer, local bool
	}{
		{"", false, false}, {"local", false, true}, {"forced", false, false}, {"forced", true, false},
	} {
		raw, _ := json.Marshal(cfg)
		if err := os.WriteFile(filepath.Join(dir, "outbounds.json"), raw, 0600); err != nil {
			t.Fatal(err)
		}
		p := defaultClientRouting()
		p.PreferProxy6 = tc.prefer
		p.ProxyDNS6 = "2606:4700:4700::1111"
		q, err := b.userEgressDNS(p, tc.user)
		want := p.ProxyDNS
		if tc.prefer || tc.local {
			want = p.ProxyDNS6
		}
		if err != nil || q.ProxyDNS != want || q.preferIPv6 != tc.local || q.DirectDNS != p.DirectDNS {
			t.Fatalf("%+v: %+v %v", tc, q, err)
		}
	}
	cfg.Default = "direct"
	if err := json.Unmarshal([]byte(`{"Rules":[{"Match":"cidr:1.1.1.1/32","Target":"hop"}]}`), &cfg); err != nil {
		t.Fatal(err)
	}
	if !cfg.cascadeDNS("", "1.1.1.1", dir) || cfg.cascadeDNS("", "8.8.8.8", dir) || cfg.cascadeDNS("local", "1.1.1.1", dir) || !cfg.cascadeDNS("forced", "8.8.8.8", dir) {
		t.Fatal("route precedence")
	}
}
