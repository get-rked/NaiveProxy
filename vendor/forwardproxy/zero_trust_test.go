package forwardproxy

import (
	"context"
	"io"
	"net"
	"testing"
	"time"
)

// Stand-in for the local Cloudflare One service. No real enrollment or
// network access is needed to exercise the SOCKS handshake.
type localOneStub struct {
	t     *testing.T
	calls int
}

func (s *localOneStub) Dial(network, address string) (net.Conn, error) {
	s.calls++
	if network != "tcp" || address != "127.0.0.1:40000" {
		s.t.Errorf("unexpected hop %s", address)
		return nil, noRoute
	}
	a, b := net.Pipe()
	go func() {
		defer b.Close()
		b.SetDeadline(time.Now().Add(2 * time.Second))
		check := func(expected string) bool {
			buf := make([]byte, len(expected))
			_, err := io.ReadFull(b, buf)
			if err != nil || string(buf) != expected {
				s.t.Errorf("unexpected SOCKS frame %x: %v", buf, err)
				return false
			}
			return true
		}
		if !check("\x05\x01\x00") {
			return
		}
		b.Write([]byte{5, 0})
		if !check("\x05\x01\x00\x01\x08\x08\x08\x08\x01\xbb") {
			return
		}
		b.Write([]byte{5, 0, 0, 1, 127, 0, 0, 1, 1, 2})
		b.Write([]byte("ok"))
	}()
	return a, nil
}
func TestZeroTrustPinnedLocalProxy(t *testing.T) {
	h := &Handler{HardenedACL: true, AllowedPorts: []int{443}}
	stub := &localOneStub{t: t}
	e := &routeExit{exitSpec: exitSpec{Name: "team", Type: "warp-zero-trust", Endpoint: zeroTrustProxy}}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	for _, target := range []string{"127.0.0.1:40000", "169.254.169.254:443", "example.org:443", "8.8.8.8:25", "[::1]:443"} {
		if _, err := e.connectZeroTrust(ctx, h, target, stub); err == nil {
			t.Fatal(target)
		}
	}
	if stub.calls != 0 {
		t.Fatal("forbidden target reached local proxy")
	}
	c, err := e.connectZeroTrust(ctx, h, "8.8.8.8:443", stub)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	b, err := io.ReadAll(c)
	if err != nil || string(b) != "ok" {
		t.Fatal(err)
	}
}
func TestZeroTrustValidation(t *testing.T) {
	h := &Handler{HardenedACL: true}
	m := routeManager{handler: h}
	if _, err := m.compile([]byte(`{"Default":"zt","Exits":[{"Name":"zt","Type":"warp-zero-trust","Endpoint":"127.0.0.1:40000"}]}`)); err != nil {
		t.Fatal(err)
	}
	for _, e := range []exitSpec{
		{Type: "warp-zero-trust", Endpoint: "127.0.0.1:8787"},
		{Type: "warp-zero-trust", Endpoint: "example.org:40000"},
		{Type: "warp-zero-trust", Endpoint: zeroTrustProxy, Secret: "token"},
		{Type: "socks5", Endpoint: zeroTrustProxy},
		{Type: "warp", Endpoint: zeroTrustProxy},
	} {
		if e.valid(h) {
			t.Fatal("unexpected local or credentialed exit")
		}
	}
	for _, tc := range []struct {
		kind, gateway string
		ok            bool
	}{{"warp", "off", true}, {"warp-zero-trust", "on", true}, {"warp-zero-trust", "off", false}, {"warp-zero-trust", "", false}} {
		var s exitStatus
		parseExitTrace([]byte("ip=1.1.1.1\nwarp=on\ngateway="+tc.gateway+"\n"), tc.kind, &s)
		if s.Online != tc.ok {
			t.Fatal(tc, s)
		}
	}
}
