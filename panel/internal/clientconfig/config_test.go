package clientconfig

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestInstallerAndSubscriptionUseSameProfile(t *testing.T) {
	p := Profile{Server: "proxy.example.com", Port: 443, Username: "alice", Password: "Dummy@/+=Secret"}
	uri, _ := p.links()
	q, err := Parse(uri)
	if err != nil || p != q {
		t.Fatal("profile roundtrip failed")
	}
	if !reflect.DeepEqual(p.Native(false), q.Native(false)) || strings.Contains(q.Native(false)["proxy"], "#") {
		t.Fatal("native export mismatch")
	}
	raw, err := q.SingBox("77.88.8.8", "1.1.1.1", "cloudflare-dns.com", func(map[string]any) {})
	if err != nil {
		t.Fatal(err)
	}
	var result struct{ Outbounds []map[string]any }
	if json.Unmarshal([]byte(raw), &result) != nil || len(result.Outbounds) == 0 {
		t.Fatal("missing outbound")
	}
	out := result.Outbounds[0]
	if !reflect.DeepEqual(out["extra_headers"], map[string]any{"User-Agent": "sing-box"}) {
		t.Fatal("user agent mismatch")
	}
	delete(out, "domain_resolver")
	expected, _ := json.Marshal(p.Outbound("naive-out", false))
	got, _ := json.Marshal(out)
	if string(got) != string(expected) {
		t.Fatal("subscription differs from export")
	}
}

func TestTransportOptions(t *testing.T) {
	for _, uot := range []bool{false, true} {
		for _, tfo := range []bool{false, true} {
			p := Profile{Server: "proxy.example.com", Port: 443, Username: "alice", Password: "pw", UOT: uot, TFO: &tfo}
			naive, link := p.links()
			parsed, err := Parse(naive)
			if err != nil || parsed.UOT != uot || (parsed.TFO == nil || *parsed.TFO) != tfo {
				t.Fatal(naive, err)
			}
			if strings.Contains(link, "&uot=2") != uot || strings.Contains(link, "&tfo=1") != tfo {
				t.Fatal(link)
			}
			for _, quic := range []bool{false, true} {
				out := p.Outbound("proxy", quic)
				if _, ok := out["tcp_fast_open"]; ok != (tfo && !quic) || ok && out["tcp_fast_open"] != true {
					t.Fatal(out)
				}
				if v, ok := out["udp_over_tcp"]; ok != uot || ok && !reflect.DeepEqual(v, map[string]any{"enabled": true, "version": 2}) {
					t.Fatal(out)
				}
			}
		}
	}
}
