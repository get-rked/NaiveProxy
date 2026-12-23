package manager

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestTransportPlan(t *testing.T) {
	d := t.TempDir()
	from, to := filepath.Join(d, "source"), filepath.Join(d, "result")
	if err := os.WriteFile(from, []byte(`{"server":{"listen_port":443},"privacy":{}}`), 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{from, to, "proxy.example.com", "probe.example.com", "false", "", "true", "false"}
	if err := connectionPlan(args); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(to)
	var p Plan
	if err != nil || json.Unmarshal(raw, &p) != nil || !p.Server.UOT || p.Server.TFO == nil || *p.Server.TFO || p.Server.Port != 443 {
		t.Fatalf("%s %v", raw, err)
	}
	if connectionPlan(args[:7]) == nil {
		t.Fatal("partial flags accepted")
	}
	args[7] = "yes"
	if connectionPlan(args) == nil {
		t.Fatal("invalid flag accepted")
	}
}
