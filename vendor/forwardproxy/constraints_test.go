package forwardproxy

import (
 "net"
 "os"
 "path/filepath"
 "testing"
)

func TestRuleWindowAndLiveCounters(t *testing.T){
 r:=routeRule{start:22*60,end:7*60}
 if !r.inWindow(23*60)||!r.inWindow(0)||r.inWindow(7*60){t.Fatal("overnight window")}
 m:=routeManager{handler:&Handler{}}
 if _,err:=m.compile([]byte(`{"Default":"direct","ProbeSeconds":1}`));err==nil{t.Fatal("poll frequency")}
 table,err:=m.compile([]byte(`{"Default":"direct","Rules":[{"Match":"domain:example.org","Target":"block","Set":"one"}]}`))
 if err!=nil{t.Fatal(err)}
 table.decision("alice","example.org",net.ParseIP("1.1.1.1"))
 table.choose("alice","example.org",net.ParseIP("1.1.1.1"))
 if table.hits[0].Load()!=1{t.Fatal("simulated route counted")}
}

func TestLegacyPolicyRetainsStandardLimits(t *testing.T) {
	path := filepath.Join(t.TempDir(), "policy.json")
	raw := `{"users":{"alice":{"traffic_limit_bytes":123,"constraints":{"MaxIPs":1,"Days":1,"UpMbps":2}},"bob":{"disabled":true},"carol":{"expires_at":"2000-01-01T00:00:00Z"}}}`
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	p, err := loadAccountPolicy(path, "alice")
	if err != nil || p.TrafficLimitBytes != 123 {
		t.Fatal("standard traffic quota lost", err)
	}
	for _, name := range []string{"bob", "carol"} {
		if _, err := loadAccountPolicy(path, name); err == nil {
			t.Fatal("inactive user accepted", name)
		}
	}
}
