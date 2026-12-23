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

func TestClientOptionsPlan(t *testing.T) {
	d := t.TempDir()
	from, to := filepath.Join(d, "source"), filepath.Join(d, "result")
	if err := os.WriteFile(from, []byte(`{"server":{},"privacy":{}}`), 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{from, to, "proxy.example.com", "probe.example.com", "true", "", "true", "false", `{"user_agent":"Browser/5","mtu":1350,"keepalive":25,"quic":true,"bbr":true}`}
	if err := connectionPlan(args); err != nil {
		t.Fatal(err)
	}
	p, err := readPlan(to)
	c := p.Server.Client
	if err != nil || c == nil || c.MTU != 1350 || !c.QUIC || !c.BBR || c.UserAgent != "Browser/5" || c.KeepAlive != 25 {
		t.Fatal(c, err)
	}
	args[4] = "false"
	if connectionPlan(args) == nil {
		t.Fatal("QUIC on H2-only server")
	}
}
