package forwardproxy

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestDirectHealthGrant(t *testing.T) {
	var g healthGrant
	token := g.issue("alice")
	r := http.Request{Method: "CONNECT", Host: "example.com:443", RemoteAddr: "127.0.0.1:53211", TLS: &tls.ConnectionState{}}
	remote := r
	remote.RemoteAddr = "192.0.2.1:443"
	remote.Header = http.Header{"X-Forwarded-For": {"127.0.0.1"}}
	if token == "" || g.consume(&remote, r.Host, "alice", token) || g.consume(&r, "other.org:443", "alice", token) || g.consume(&r, r.Host, "bob", token) || g.consume(&r, r.Host, "alice", "") {
		t.Fatal("untrusted request")
	}
	var n atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if g.consume(&r, r.Host, "alice", token) {
				n.Add(1)
			}
		}()
	}
	wg.Wait()
	if n.Load() != 1 {
		t.Fatal("grant use count", n.Load())
	}
	token = g.issue("alice")
	g.entries[0].until = time.Now().Add(-time.Second)
	if g.consume(&r, r.Host, "alice", token) {
		t.Fatal("expired")
	}
}
func TestDirectHealthPreservesACLAndUserRoute(t *testing.T) {
	h := Handler{HardenedACL: true, AllowedPorts: []int{443}, accounting: &accountingStore{}, aclRules: []aclRule{&aclAllRule{allow: true}}}
	m := &routeManager{handler: &h}
	h.accounting.routes = m
	tab, err := m.compile([]byte(`{"Default":"block","Users":{"alice":"block"}}`))
	if err != nil {
		t.Fatal(err)
	}
	m.current.Store(tab)
	calls := 0
	h.dialContext = func(_ context.Context, _, a string) (net.Conn, error) {
		calls++
		x, y := net.Pipe()
		y.Close()
		return x, nil
	}
	user := context.WithValue(context.Background(), routeUser{}, "alice")
	probe := context.WithValue(user, directHealthKey{}, true)
	for _, addr := range []string{"127.0.0.1:443", "169.254.169.254:443", "8.8.8.8:25"} {
		if _, err := h.dialContextCheckACL(probe, "tcp", addr); err == nil {
			t.Fatal(addr)
		}
	}
	c, err := h.dialContextCheckACL(probe, "tcp", "8.8.8.8:443")
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	if _, err = h.dialContextCheckACL(user, "tcp", "8.8.8.8:443"); err == nil || calls != 1 {
		t.Fatal("user route changed")
	}
}
