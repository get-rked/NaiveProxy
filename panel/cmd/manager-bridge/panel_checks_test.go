package main

import (
	"strings"
	"testing"
)

func TestRenewalMode(t *testing.T) {
	if state, _ := renewalMode("acme", "proxy.example.org", "probe.example.org", "https_port 8443\n:8443, proxy.example.org, probe.example.org {", 8443); state != "ok" {
		t.Fatal(state)
	}
	const site = ":443, proxy.example.org, probe.example.org {\n"
	for _, tc := range []struct{ mode, config, want string }{
		{"acme", site, "ok"}, {"acme", "auto_https disable_redirects\n" + site, "ok"},
		{"acme", site + "tls admin@example.org\n", "ok"}, {"existing", site + "tls /secret.crt /secret.key\n", "warning"},
		{"acme", "auto_https disable_certs\n" + site, "error"}, {"acme", "auto_https off\n" + site, "error"},
		{"acme", site + "tls /secret.crt /secret.key\n", "error"}, {"acme", ":443, proxy.example.org {", "error"},
	} {
		state, detail := renewalMode(tc.mode, "proxy.example.org", "probe.example.org", tc.config, 443)
		if state != tc.want || strings.Contains(detail, "secret") {
			t.Fatal(tc, state, detail)
		}
	}
}
