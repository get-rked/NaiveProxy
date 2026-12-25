package forwardproxy

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSourcePolicyValidation(t *testing.T) {
	for _, p := range []sourcePolicy{{"off", "off"}, {"::1", ""}, {"", "10.0.0.1"}, {"127.0.0.1", ""}, {"", "fe80::1"}, {"", "::ffff:192.0.2.1"}, {"0.0.0.0", ""}, {"", "::"}, {"bad", ""}, {"", "2001:db8::1%eth0"}} {
		if p.valid(false) {
			t.Fatal(p)
		}
	}
	p := sourcePolicy{"192.0.2.35", "2001:db8::2"}
	if !p.valid(false) || p.valid(true) {
		t.Fatal("unassigned source accepted or startup rejected")
	}
	var d net.Dialer
	if p.bind(&d, "tcp", "[2001:db8::3]:443") != nil || d.LocalAddr.String() != "[2001:db8::2]:0" {
		t.Fatal(d.LocalAddr)
	}
	if (sourcePolicy{"off", ""}).bind(&d, "udp", "[::ffff:192.0.2.1]:53") == nil {
		t.Fatal("disabled IPv4")
	}
}

func TestSourceAddressOnSocket(t *testing.T) {
	// Inject loopback after validation to observe the real peer without external networking.
	e := routeExit{exitSpec: exitSpec{Type: "direct"}, source: sourcePolicy{"127.0.0.2", "off"}}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	l, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	l.SetDeadline(time.Now().Add(3 * time.Second))
	c, err := e.connect(ctx, &Handler{}, l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	peer, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	if peer.RemoteAddr().(*net.TCPAddr).IP.String() != "127.0.0.2" {
		t.Fatal(peer.RemoteAddr())
	}
	u, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer u.Close()
	u.SetDeadline(time.Now().Add(3 * time.Second))
	packet, err := e.connectNetwork(ctx, &Handler{}, "udp", u.LocalAddr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer packet.Close()
	if _, err = packet.Write([]byte("ok")); err != nil {
		t.Fatal(err)
	}
	_, src, err := u.ReadFromUDP(make([]byte, 8))
	if err != nil || src.IP.String() != "127.0.0.2" {
		t.Fatal(src, err)
	}
}

func TestSourceReload(t *testing.T) {
	m := routeManager{path: filepath.Join(t.TempDir(), "routes"), handler: &Handler{}}
	var prev *routeExit
	for _, raw := range []string{`{"Default":"direct"}`, `{"Default":"direct","SourceIPv4":"off"}`, `{"Default":"direct","SourceIPv6":"off"}`, `{"Default":"direct"}`} {
		if err := os.WriteFile(m.path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		if err := m.reload(); err != nil {
			t.Fatal(err)
		}
		next := m.current.Load().exits["direct"]
		if prev == next {
			t.Fatal("stale dialer")
		}
		prev = next
	}
	m.current.Load().close()
}
