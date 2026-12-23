package clientconfig

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestClientOptions(t *testing.T) {
	for _, raw := range []string{`{"user_agent":"x\r\nHost: y"}`, `{"keepalive":86401}`, `{"mtu":1279}`, `{"mtu":9001}`, `{"quic":true}`, `{"unknown":true}`} {
		if _, err := ParseOptions(raw, false); err == nil {
			t.Fatal(raw)
		}
	}
	o := &Options{UserAgent: "Mobile/1.0", KeepAlive: 30, MTU: 1400, BBR: true}
	p := Profile{Server: "test.example", Port: 443, Options: o}
	for _, q := range []bool{false, true} {
		o.QUIC = q
		raw, err := p.SingBox("1.1.1.1", "8.8.8.8", "dns.google", func(map[string]any) {})
		if err != nil {
			t.Fatal(err)
		}
		var cfg struct{ Inbounds, Outbounds []map[string]any }
		if json.Unmarshal([]byte(raw), &cfg) != nil || cfg.Inbounds[0]["mtu"] != float64(1400) {
			t.Fatal(raw)
		}
		out := cfg.Outbounds[0]
		if out["extra_headers"].(map[string]any)["User-Agent"] != o.UserAgent || out["quic"] != q || (out["tcp_keep_alive"] == "30s") == q || (out["quic_congestion_control"] == "bbr") != q {
			t.Fatal(out)
		}
	}
	*o = Options{}
	if p.Outbound("", false)["disable_tcp_keep_alive"] != true || p.Outbound("", true)["quic_congestion_control"] != nil {
		t.Fatal("disabled flags")
	}
	o.KeepAlive = -1
	raw, _ := p.SingBox("1.1.1.1", "8.8.8.8", "dns.google", func(map[string]any) {})
	for _, key := range []string{"tcp_keep_alive", "extra_headers", "mtu"} {
		if strings.Contains(raw, key) {
			t.Fatal(key)
		}
	}
}
