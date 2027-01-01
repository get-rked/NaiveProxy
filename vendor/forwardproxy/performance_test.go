package forwardproxy

import (
	"encoding/json"
	"fmt"
	"net"
	"sync"
	"testing"
)

func TestIndexPreservesFirstMatchAndPersonalBlocks(t *testing.T) {
	m := routeManager{handler: &Handler{}}
	table, err := m.compile([]byte(`{"Default":"direct","Exits":[{"Name":"exit","Type":"https","Endpoint":"example.net:443","Disabled":true}],"Users":{"alice":"exit"},"Rules":[{"Match":"domain:example.org","Target":"direct"},{"Match":"domain:a.example.org","Target":"block"},{"Match":"cidr:2001:db8::/32","Target":"exit"},{"Match":"cidr:2001:db8:1::/48","Target":"block"},{"Match":"cidr:8.0.0.0/8","Target":"block"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range [][4]string{
		{"bob", "a.example.org", "8.8.8.8", "direct"},
		{"alice", "a.example.org", "1.1.1.1", "block"},
		{"bob", "elsewhere", "2001:db8:1::1", "exit"},
		{"alice", "elsewhere", "2001:db8:1::1", "block"},
		{"bob", "elsewhere", "8.8.8.8", "block"},
	} {
		if got := table.choose(c[0], c[1], net.ParseIP(c[2])); got != c[3] {
			t.Fatalf("%v got %s", c, got)
		}
	}
}

func TestIndependentTrafficLocksAndReset(t *testing.T) {
	s, err := newAccountingStore("")
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				n, err := s.reserve("shared", 7, 10001)
				if err != nil {
					return
				}
				if err = s.commitDirection("shared", n, n, "upload"); err != nil {
					t.Error(err)
					return
				}
			}
		}()
	}
	wg.Wait()
	if v := s.usage("shared"); v.UsedBytes != 10001 || v.UploadedBytes != 10001 {
		t.Fatal(v)
	}
	if err := s.updateCounters(liveChange{Operation: "users.reset-traffic", Username: "shared"}); err != nil {
		t.Fatal(err)
	}
	if s.usedBytes("shared") != 0 {
		t.Fatal("quota was not reset")
	}
}

func BenchmarkCredentialLookup(b *testing.B) {
	for _, size := range []int{1, 100, 500} {
		b.Run(fmt.Sprint(size), func(b *testing.B) {
			keys := make([][]byte, size)
			for i := range keys {
				keys[i] = EncodeAuthCredentials(fmt.Sprint(i), "test-password")
			}
			index := indexCredentials(keys)
			last := keys[len(keys)-1]
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if !index.matches(credentialUser(string(last)), last) {
					b.Fatal("missing")
				}
			}
		})
	}
}

func BenchmarkOutboundMatchLast(b *testing.B) {
	for _, size := range []int{1, 100, 512} {
		b.Run(fmt.Sprint(size), func(b *testing.B) {
			cfg := routeConfig{Default: "direct"}
			for i := 1; i <= size; i++ {
				cfg.Rules = append(cfg.Rules, routeRule{Match: fmt.Sprintf("domain:r%d.example.org", i), Target: "block"})
			}
			raw, err := json.Marshal(cfg)
			if err != nil {
				b.Fatal(err)
			}
			m := routeManager{handler: &Handler{}}
			table, err := m.compile(raw)
			if err != nil {
				b.Fatal(err)
			}
			host := fmt.Sprintf("sub.r%d.example.org", size)
			ip := net.IPv4(8, 8, 8, 8)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if table.choose("bob", host, ip) != "block" {
					b.Fatal("last rule missed")
				}
			}
		})
	}
}
