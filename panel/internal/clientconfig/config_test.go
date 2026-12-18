package clientconfig

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestInstallerAndSubscriptionUseSameProfile(t *testing.T) {
	p := Profile{"proxy.example.com", 443, "alice", "Dummy@/+=Secret"}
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
