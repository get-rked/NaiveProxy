package forwardproxy

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/http2"
	"golang.zx2c4.com/wireguard/conn/bindtest"
	"golang.zx2c4.com/wireguard/device"
)

const sampleRoutes = `{"Default":"direct","Exits":[{"Name":"exit","Type":"https","Endpoint":"example.net:443","Disabled":true}],"Groups":[{"Name":"pool","Mode":"balance","Members":["exit","direct"]}],"Rules":[{"Match":"domain:example.org","Target":"exit"},{"Match":"service:apple","Target":"block"},{"Match":"cidr:9.9.9.0/24","Target":"block"}],"Users":{"alice":"exit"}}`

func TestOutboundRouting(t *testing.T) {
	m := routeManager{handler: &Handler{}}
	tab, err := m.compile([]byte(sampleRoutes))
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range [][4]string{{"alice", "example.com", "8.8.8.8", "exit"}, {"alice", "cdn.apple.com", "8.8.8.8", "block"}, {"bob", "a.Example.org.", "8.8.8.8", "exit"}, {"bob", "notexample.org", "8.8.8.8", "direct"}, {"bob", "x", "9.9.9.9", "block"}} {
		if n := tab.choose(x[0], x[1], net.ParseIP(x[2])); n != x[3] {
			t.Fatal(x, n)
		}
	}
	if tab.candidates("pool")[0] != "exit" || tab.candidates("pool")[0] != "direct" {
		t.Fatal("balance")
	}
	g := tab.groups["pool"]
	g.Mode = "urltest"
	tab.exits["direct"].status.Store(&exitStatus{Online: true, Latency: 5})
	if tab.candidates("pool")[0] != "direct" {
		t.Fatal("url test")
	}
	g.Mode = "manual"
	if len(tab.candidates("pool")) != 1 {
		t.Fatal("manual fallback")
	}
	g.Mode = "failover"
	if tab.candidates("pool")[0] != "exit" {
		t.Fatal("priority")
	}
	for _, bad := range []string{`{}`, `{"Default":"missing"}`, `{"Default":"direct","Exits":[{"Name":"evil","Type":"https","Endpoint":"127.0.0.1:443"}]}`, `{"Default":"direct","Groups":[{"Name":"loop","Mode":"manual","Members":["loop"]}]}`, `{"Default":"direct","Rules":[{"Match":"geo:us","Target":"direct"}]}`, `{"Default":"direct","Unknown":1}`, `{"Default":"direct","Exits":[{"Type":"warp","Name":"x","Endpoint":"example.net:443"}]}`} {
		if _, err := m.compile([]byte(bad)); err == nil {
			t.Fatal(bad)
		}
	}
}

func TestOutboundACLAndFailClosed(t *testing.T) {
	var calls atomic.Int32
	h := &Handler{HardenedACL: true, AllowedPorts: []int{443}, accounting: &accountingStore{}, aclRules: []aclRule{&aclAllRule{allow: true}}}
	h.dialContext = func(_ context.Context, _, a string) (net.Conn, error) {
		calls.Add(1)
		if a != "8.8.8.8:443" {
			t.Errorf("unverified destination %s", a)
		}
		x, y := net.Pipe()
		y.Close()
		return x, nil
	}
	m := &routeManager{handler: h}
	h.accounting.routes = m
	tab, err := m.compile([]byte(sampleRoutes))
	if err != nil {
		t.Fatal(err)
	}
	m.current.Store(tab)
	for _, x := range [][2]string{{"bob", "127.0.0.1:443"}, {"bob", "169.254.169.254:443"}, {"bob", "8.8.8.8:25"}, {"alice", "8.8.8.8:443"}, {"bob", "9.9.9.9:443"}} {
		if c, _ := h.dialContextCheckACL(context.WithValue(context.Background(), routeUser{}, x[0]), "tcp", x[1]); c != nil {
			t.Fatal(x)
		}
	}
	if calls.Load() != 0 {
		t.Fatal("unexpected fallback")
	}
	c, err := h.dialContextCheckACL(context.Background(), "tcp", "8.8.8.8:443")
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	if calls.Load() != 1 {
		t.Fatal("direct")
	}
}
func TestOutboundConcurrentReload(t *testing.T) {
	m := routeManager{path: filepath.Join(t.TempDir(), "routes"), handler: &Handler{}}
	put := func(s string) {
		if err := os.WriteFile(m.path, []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
	}
	put(sampleRoutes)
	if err := m.reload(); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 1000; j++ {
				tab := m.current.Load()
				if tab.choose("alice", "site", net.IPv4(8, 8, 8, 8)) != "exit" {
					t.Error("wrong route")
					return
				}
				tab.candidates("pool")
				tab.exits["exit"].sent.Add(1)
			}
		}()
	}
	for i := 0; i < 50; i++ {
		if err := m.reload(); err != nil {
			t.Fatal(err)
		}
	}
	wg.Wait()
	old := m.current.Load()
	put("{")
	if m.reload() == nil || old != m.current.Load() {
		t.Fatal("bad revision activated")
	}
	old.close()
}
func TestOutboundNaiveH2Cascade(t *testing.T) {
	a, b := net.Pipe()
	defer b.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	timer := time.AfterFunc(6*time.Second, func() { a.Close(); b.Close() })
	defer timer.Stop()
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "8.8.8.8:443" || r.Method != "CONNECT" || r.Header.Get("Proxy-Authorization") != "Basic dTpw" || r.Header.Get("Padding") == "" {
			w.WriteHeader(400)
			return
		}
		w.Header().Set("Padding", "ok")
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		x, y := net.Pipe()
		defer x.Close()
		defer y.Close()
		go io.Copy(y, y)
		dualStream(x, r.Body, w, true)
	})
	go (&http2.Server{}).ServeConn(b, &http2.ServeConnOpts{Handler: handler})
	e := routeExit{exitSpec: exitSpec{Type: "naive", Username: "u", Secret: "p"}}
	c, err := e.openConnect(ctx, a, "8.8.8.8:443")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	for i := 1; i < 13; i++ {
		payload := bytes.Repeat([]byte{byte(i)}, i*121)
		if _, err = c.Write(payload); err != nil {
			t.Fatal(err)
		}
		buf := make([]byte, len(payload))
		if _, err = io.ReadFull(c, buf); err != nil || !bytes.Equal(buf, payload) {
			t.Fatal(i, err)
		}
	}
}

func TestOutboundWireGuardPair(t *testing.T) {
	binds := bindtest.NewChannelBinds()
	var spec [2]exitSpec
	var tunnels [2]wireTunnel
	for i := 0; i < 2; i++ {
		key, err := ecdh.X25519().GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		spec[i].Secret = base64.StdEncoding.EncodeToString(key.Bytes())
		spec[1-i].PublicKey = base64.StdEncoding.EncodeToString(key.PublicKey().Bytes())
		spec[i].Addresses = fmt.Sprintf("10.0.0.%d/32", i+1)
		zero := 0
		spec[i].PersistentKeepalive = &zero
		spec[i].MTU = 1400
		spec[i].AllowedIPs = "10.0.0.0/24"
		tunnels[i].bind = binds[i]
		defer tunnels[i].retire()
	}
	stack, err := tunnels[1].acquire(spec[1], "127.0.0.1:2")
	if err != nil {
		t.Fatal(err)
	}
	defer tunnels[1].release()
	ln, err := stack.ListenTCPAddrPort(netip.MustParseAddrPort("10.0.0.2:443"))
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		c, err := ln.Accept()
		if err == nil {
			defer c.Close()
			io.Copy(c, c)
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	c, err := tunnels[0].dial(ctx, spec[0], "127.0.0.1:1", "10.0.0.2:443")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if tunnels[0].lastHandshake() == 0 {
		t.Fatal("handshake not recorded")
	}
	c.SetDeadline(time.Now().Add(4 * time.Second))
	tunnels[0].retire()
	if _, err = c.Write([]byte("warp")); err != nil {
		t.Fatal(err)
	}
	var got [4]byte
	if _, err = io.ReadFull(c, got[:]); err != nil || string(got[:]) != "warp" {
		t.Fatal(err)
	}
}
func BenchmarkOutboundMatch(b *testing.B) {
	var cfg routeConfig
	json.Unmarshal([]byte(sampleRoutes), &cfg)
	m := routeManager{handler: &Handler{}}
	tab, _ := m.compile([]byte(sampleRoutes))
	ip := net.IPv4(8, 8, 8, 8)
	b.ReportAllocs()
	b.RunParallel(func(p *testing.PB) {
		for p.Next() {
			tab.choose("bob", "example.com", ip)
		}
	})
}

func TestOutboundHTTPSConnect(t *testing.T) {
	for _, code := range []int{200, 407} {
		a, b := net.Pipe()
		go func() {
			defer b.Close()
			req, err := http.ReadRequest(bufio.NewReader(b))
			if err != nil || req.Host != "1.1.1.1:443" || req.Header.Get("Proxy-Authorization") != "Basic dTpw" {
				return
			}
			fmt.Fprintf(b, "HTTP/1.1 %d Result\r\n\r\nhello", code)
		}()
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		e := routeExit{exitSpec: exitSpec{Type: "https", Username: "u", Secret: "p"}}
		c, err := e.openConnect(ctx, a, "1.1.1.1:443")
		cancel()
		if code != 200 {
			if err == nil {
				t.Fatal("proxy rejection ignored")
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(c)
		c.Close()
		if err != nil || string(body) != "hello" {
			t.Fatal("lost buffered bytes", err)
		}
	}
}

func TestOutboundDisabledRules(t *testing.T) {
	m := routeManager{handler: &Handler{}}
	tab, err := m.compile([]byte(`{"Default":"direct","Rules":[{"Match":"geo:ru","Target":"block","Disabled":true},{"Match":"domain:example.org","Target":"block","Comment":"пауза","Disabled":true},{"Match":"domain:a.example.org","Target":"block"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if tab.country != nil || tab.cfg.Rules[1].Comment != "пауза" {
		t.Fatal("disabled rule metadata")
	}
	for host, want := range map[string]string{"example.org": "direct", "a.example.org": "block"} {
		if got := tab.choose("", host, net.IPv4(8, 8, 8, 8)); got != want {
			t.Fatal(host, got)
		}
	}
}

func TestOutboundDiagnosticBeforeFirstSave(t *testing.T) {
	h := &Handler{PolicyFile: filepath.Join(t.TempDir(), "policy"), accounting: &accountingStore{}}
	started, release := make(chan string, 2), make(chan struct{})
	defer close(release)
	h.dialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		select {
		case started <- addr:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		<-release
		return nil, io.EOF
	}
	if err := h.openRoutes(); err != nil {
		t.Fatal(err)
	}
	m := h.accounting.routes
	status := func() map[string]exitStatus {
		return m.command(liveChange{Operation: "outbounds.status"}).(map[string]exitStatus)
	}
	if _, ok := status()["direct"]; !ok || m.current.Load() != nil {
		t.Fatal("missing initial direct or enabled routing")
	}
	req := liveChange{Operation: "outbounds.check", Username: "direct"}
	if m.command(req) != true || !status()["direct"].Testing || m.command(req) != true {
		t.Fatal("check was not acknowledged synchronously")
	}
	want := map[string]bool{"1.1.1.1:443": true, "[2606:4700:4700::1111]:443": true}
	for len(want) > 0 {
		select {
		case addr := <-started:
			if !want[addr] {
				t.Fatalf("unexpected or repeated probe: %s", addr)
			}
			delete(want, addr)
		case <-time.After(2 * time.Second):
			t.Fatal("missing probes", want)
		}
	}
}

func TestOutboundTunnelOptions(t *testing.T) {
	key := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))
	e := exitSpec{Type: "warp", Endpoint: "example.org:2408", Secret: key, PublicKey: key, Addresses: "172.16.0.2/32"}
	if !e.valid(&Handler{}) || e.mtu() != 1280 || e.keepalive() != 25 || !e.permits(netip.MustParseAddr("1.1.1.1")) {
		t.Fatal("legacy defaults")
	}
	e.AllowedIPs = "10.0.0.0/8, ::/0"
	if !e.permits(netip.MustParseAddr("10.2.3.4")) || e.permits(netip.MustParseAddr("1.1.1.1")) || e.permits(netip.MustParseAddr("2606:4700::1")) {
		t.Fatal("incorrect tunnel scope")
	}
	for _, bad := range []string{"1.1.1.1/24", "::/0", "0.0.0.0/0\nlisten_port=1", "bad"} {
		e.AllowedIPs = bad
		if e.valid(&Handler{}) {
			t.Fatal(bad)
		}
	}
	e.AllowedIPs = "0.0.0.0/0"
	a, b := 0, 0
	e.PersistentKeepalive = &a
	other := e
	other.PersistentKeepalive = &b
	if !e.valid(&Handler{}) || !e.sameSettings(other) || e.keepalive() != 0 {
		t.Fatal("zero keepalive")
	}
	b = 65536
	if other.valid(&Handler{}) || e.sameSettings(other) {
		t.Fatal("invalid keepalive")
	}
	e.MTU = 1279
	if e.valid(&Handler{}) {
		t.Fatal("invalid MTU")
	}
	var s exitStatus
	parseExitTrace([]byte("ip=1.1.1.1\r\nwarp=plus\r\n"), "warp", &s)
	if !s.Online {
		t.Fatal("CRLF trace")
	}
}

func TestOutboundWarpReloadLiveMTU(t *testing.T) {
	for _, kind := range []string{"warp", "warp-plus"} {
		t.Run(kind, func(t *testing.T) { testWarpReloadLiveMTU(t, kind) })
	}
}

func testWarpReloadLiveMTU(t *testing.T, kind string) {
	binds := bindtest.NewChannelBinds()
	var spec [2]exitSpec
	for i := range spec {
		key, err := ecdh.X25519().GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		spec[i].Secret = base64.StdEncoding.EncodeToString(key.Bytes())
		spec[1-i].PublicKey = base64.StdEncoding.EncodeToString(key.PublicKey().Bytes())
		spec[i].Addresses = fmt.Sprintf("10.0.0.%d/32", i+1)
	}
	client := &spec[0]
	// Only the client initiates handshakes, as with a remote WARP endpoint.
	spec[1].PersistentKeepalive = new(int)
	client.Name = "warp1"
	client.Type = kind
	client.Endpoint = "example.org:2408"
	server := wireTunnel{bind: binds[1]}
	stack, err := server.acquire(spec[1], "127.0.0.1:2")
	if err != nil {
		t.Fatal(err)
	}
	defer server.retire()
	defer server.release()
	target := "10.0.0.2:443"
	ln, err := stack.ListenTCPAddrPort(netip.MustParseAddrPort(target))
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) { defer c.Close(); io.Copy(c, c) }(c)
		}
	}()
	m := routeManager{path: filepath.Join(t.TempDir(), "routes"), handler: &Handler{}}
	cfg := routeConfig{Default: "direct", Exits: []exitSpec{*client, {Name: "other", Type: "https", Endpoint: "example.net:443"}}}
	apply := func(mtu int) error {
		cfg.Exits[0].MTU = mtu
		data, err := json.Marshal(cfg)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(m.path, data, 0600); err != nil {
			t.Fatal(err)
		}
		return m.reload()
	}
	if err := apply(0); err != nil {
		t.Fatal(err)
	}
	defer func() { m.current.Load().close() }()
	old := m.current.Load().exits["warp1"]
	other := m.current.Load().exits["other"]
	connect := func(e *routeExit) net.Conn {
		t.Helper()
		e.tunnel.bind = binds[0]
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		c, err := e.tunnel.dial(ctx, e.exitSpec, "127.0.0.1:1", target)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		c.SetDeadline(time.Now().Add(4 * time.Second))
		if _, err := c.Write([]byte("warp")); err != nil {
			t.Fatal(err)
		}
		var buf [4]byte
		if _, err := io.ReadFull(c, buf[:]); err != nil || string(buf[:]) != "warp" {
			t.Fatal("echo", err)
		}
		return c
	}
	first := connect(old)
	closed := old.tunnel.dev.Wait()
	if apply(1279) == nil {
		t.Fatal("invalid MTU accepted")
	}
	if apply(1280) != nil || m.current.Load().exits["warp1"] != old {
		t.Fatal("default MTU reset live tunnel")
	}
	select {
	case <-closed:
		t.Fatal("old peer closed prematurely")
	default:
	}
	if err := apply(1400); err != nil {
		t.Fatal(err)
	}
	select {
	case <-closed:
	default:
		t.Fatal("old peer still active")
	}
	next := m.current.Load().exits["warp1"]
	if next == old || next.MTU != 1400 || m.current.Load().exits["other"] != other {
		t.Fatal("incorrect replacement scope")
	}
	if _, err := old.tunnel.acquire(old.exitSpec, "127.0.0.1:1"); err == nil {
		t.Fatal("retired peer reopened")
	}
	// The same remote peer rate-limits successive handshake initiations.
	time.Sleep(2 * device.HandshakeInitationRate)
	second := connect(next)
	first.Close()
	if next.tunnel.lastHandshake() == 0 {
		t.Fatal("replacement handshake missing")
	}
	second.Close()
}

func TestOutboundWarpPlusRequiresPremiumTrace(t *testing.T) {
	for _, tc := range []struct {
		trace string
		want  bool
	}{
		{"ip=1.1.1.1\nwarp=plus\n", true},
		{"ip=1.1.1.1\nwarp=on\n", false},
		{"ip=1.1.1.1\nwarp=off\n", false},
		{"warp=plus\n", false},
	} {
		var status exitStatus
		parseExitTrace([]byte(tc.trace), "warp-plus", &status)
		if status.Online != tc.want {
			t.Errorf("unexpected status for %q", tc.trace)
		}
	}
}

func TestOutboundRetiredProfileCannotDial(t *testing.T) {
	m := routeManager{handler: &Handler{}}
	table, err := m.compile([]byte(`{"Default":"old","Exits":[{"Name":"old","Type":"warp-zero-trust"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	defer table.close()
	if e := table.exits["old"]; e == nil || !e.Disabled || e.Endpoint != "" || e.Type != "retired" {
		t.Fatal("obsolete route must stay disabled")
	}
}
