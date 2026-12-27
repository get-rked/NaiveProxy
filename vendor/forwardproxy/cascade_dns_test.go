package forwardproxy

import (
	"golang.org/x/net/dns/dnsmessage"
	"testing"
)

func TestCascadeTraces(t *testing.T) {
	v4 := exitStatus{Online: true, IP: "192.0.2.1", DNS4: "ok", PeerIP: "2001:db8::1"}
	v6 := exitStatus{Online: true, IP: "2001:db8::2", DNS6: "ok"}
	for _, x := range []struct{ a, b exitStatus }{{v4, v6}, {v4, exitStatus{DNS6: "failed"}}, {exitStatus{Error: "disabled"}, v6}, {exitStatus{}, exitStatus{}}} {
		s := combineTraces(x.a, x.b)
		if s.Online != (x.a.Online || x.b.Online) || s.IP != x.a.IP || s.IPv6 != x.b.IP || s.DNS4 != x.a.DNS4 || s.DNS6 != x.b.DNS6 || x.a.Online && s.PeerIP != v4.PeerIP {
			t.Fatal(s)
		}
	}
}
func TestCascadeDNSAnswer(t *testing.T) {
	q := dnsmessage.Question{Name: dnsmessage.MustNewName("example.com."), Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET}
	m := dnsmessage.Message{Header: dnsmessage.Header{Response: true}, Questions: []dnsmessage.Question{q}, Answers: []dnsmessage.Resource{{Header: dnsmessage.ResourceHeader{Name: q.Name, Class: q.Class, Type: q.Type}, Body: &dnsmessage.AResource{A: [4]byte{192, 0, 2, 1}}}}}
	data, err := m.Pack()
	if err != nil || !validDNSAnswer(data, q) || validDNSAnswer(data[:10], q) {
		t.Fatal(err)
	}
	q.Type = dnsmessage.TypeAAAA
	if validDNSAnswer(data, q) {
		t.Fatal("mismatched answer")
	}
}

func TestPartialTraceFailure(t *testing.T) {
	v4 := exitStatus{Online: true, IP: "192.0.2.1"}
	v6 := exitStatus{Error: "trace_eof", DNS6: "ok"}
	s := combineTraces(v4, v6)
	if !s.Online || s.Error != "" || s.Error6 != "trace_eof" || s.DNS6 != "ok" || s.IPv6 != "" {
		t.Fatal(s)
	}
	if sameTraceFamily("2606:4700:4700::1111", "::ffff:192.0.2.1") || !sameTraceFamily("2606:4700:4700::1111", "2001:db8::1") {
		t.Fatal("wrong trace family")
	}
}

func TestCascadeFallbackIPv6(t *testing.T) {
	for _, raw := range []string{"192.0.2.1", "::ffff:192.0.2.1", "::1", "fd00::1", "fe80::1%eth0", "invalid", "2606:4700::1\nextra"} {
		if parsePublicIPv6([]byte(raw)) != "" {
			t.Fatal("invalid address accepted", raw)
		}
	}
	ip := parsePublicIPv6([]byte("2606:4700:0000::1\n"))
	got := combineTraces(exitStatus{Online: true, IP: "192.0.2.1"}, exitStatus{Online: ip != "", IP: ip})
	if got.IPv6 != "2606:4700::1" || got.IP != "192.0.2.1" {
		t.Fatal(got)
	}
}
