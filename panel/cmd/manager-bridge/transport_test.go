package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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

func TestBridgeConnectionPort(t *testing.T) {
	path := filepath.Join(t.TempDir(), "manager")
	script := `#!/bin/sh
[ "$1" = "--internal-panel-connection-change" ] || exit 1
grep -q '"listen_port":8443' || exit 1
echo '{"ok":true}'
`
	if err := os.WriteFile(path, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	b := bridge{managerCommand: path, operations: newOperationRegistry()}
	send := func(port string) response {
		return b.handle(request{Operation: "connection.update", Payload: json.RawMessage(`{"domain":"proxy.example.org","http3":true,"uot":true,"tfo":true,"listen_port":` + port + `}`)})
	}
	for _, port := range []string{"0", "80", "8787", "65536", "-1", "1.5", `"8443"`} {
		if send(port).OK {
			t.Fatal("accepted invalid port", port)
		}
	}
	got := send("8443")
	if !got.OK {
		t.Fatal(got.Error)
	}
	id := got.Data.(map[string]string)["operation_id"]
	for i := 0; i < 150; i++ {
		result := b.operationStatus(request{Payload: json.RawMessage(`{"id":"` + id + `"}`)})
		if !result.OK {
			t.Fatal(result.Error)
		}
		v := result.Data.(map[string]string)
		if v["status"] == "succeeded" {
			return
		}
		if v["status"] == "failed" {
			t.Fatal(v["error"])
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("manager did not complete")
}
