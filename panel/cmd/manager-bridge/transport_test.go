package main

import (
	"encoding/json"
	"testing"
)

func TestSubscriptionTransport(t *testing.T) {
	for _, enabled := range []bool{true, false} {
		policy := defaultClientRouting()
		policy.Enabled = enabled
		for _, uot := range []bool{false, true} {
			tfo := !uot
			raw, err := compileSubscription("naive+https://alice:pw@proxy.example.com:443", policy, uot, &tfo, nil)
			if err != nil {
				t.Fatal(err)
			}
			var cfg struct {
				Outbounds []map[string]any
				Route     struct{ Rules []map[string]any }
			}
			if err = json.Unmarshal([]byte(raw), &cfg); err != nil {
				t.Fatal(err)
			}
			out := cfg.Outbounds[0]
			if (out["udp_over_tcp"] != nil) != uot || (out["tcp_fast_open"] != nil) != tfo {
				t.Fatal(out)
			}
			reject, refresh, dns := false, false, false
			for _, r := range cfg.Route.Rules {
				reject = reject || r["network"] == "udp" && r["action"] == "reject"
				refresh = refresh || r["outbound"] == "subscription-direct"
				dns = dns || r["action"] == "hijack-dns"
			}
			if reject == uot || !refresh || !dns {
				t.Fatalf("routing=%v uot=%v rules=%v", enabled, uot, cfg.Route.Rules)
			}
		}
	}
}
