package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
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

func TestConnectionErrorReachesOperationStatus(t *testing.T) {
	path := filepath.Join(t.TempDir(), "manager")
	if err := os.WriteFile(path, []byte("#!/bin/sh\necho secret-diagnostic >&2\nexit 62\n"), 0700); err != nil {
		t.Fatal(err)
	}
	b := bridge{managerCommand: path, operations: newOperationRegistry()}
	id := strings.Repeat("a", 64)
	b.operations.jobs[id] = operationRecord{ID: id, Status: "accepted"}
	b.runConnectionChange(id, []byte(`{"operation":"connection.update"}`))
	r := b.operationStatus(request{Payload: json.RawMessage(`{"id":"` + id + `"}`)})
	v := r.Data.(map[string]string)
	if !r.OK || v["status"] != "failed" || !strings.Contains(v["error"], "манифест") || strings.Contains(v["error"], "secret") {
		t.Fatalf("failure status: %+v", r)
	}
}
