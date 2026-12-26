package forwardproxy

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/http2"
	"golang.org/x/net/proxy"
	"golang.zx2c4.com/wireguard/conn"
	"golang.zx2c4.com/wireguard/device"
	"golang.zx2c4.com/wireguard/tun/netstack"
)

func keyHex(s string) string {
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil || len(b) != 32 || string(b) == string(make([]byte, 32)) {
		return ""
	}
	return hex.EncodeToString(b)
}
func (e exitSpec) ips() []netip.Addr {
	var out []netip.Addr
	for _, s := range strings.Split(e.Addresses, ",") {
		a, err := netip.ParsePrefix(strings.TrimSpace(s))
		if err != nil || !a.Addr().IsGlobalUnicast() || len(out) >= 2 {
			return nil
		}
		if len(out) > 0 && a.Addr().Is4() == out[0].Is4() {
			return nil
		}
		out = append(out, a.Addr())
	}
	return out
}

func (e exitSpec) isWarp() bool { return e.Type == "warp" || e.Type == "warp-plus" }

func (e exitSpec) keepalive() int {
	if e.PersistentKeepalive == nil {
		return 25
	}
	return *e.PersistentKeepalive
}
func (e exitSpec) sameSettings(other exitSpec) bool {
	if e.isWarp() && other.isWarp() {
		e.MTU = e.mtu()
		other.MTU = other.mtu()
	}
	if e.keepalive() != other.keepalive() {
		return false
	}
	e.PersistentKeepalive = nil
	other.PersistentKeepalive = nil
	return e == other
}
func (e exitSpec) mtu() int {
	if e.MTU == 0 {
		return 1280
	}
	return e.MTU
}
func (e exitSpec) prefixes() []netip.Prefix {
	raw := e.AllowedIPs
	if raw == "" {
		raw = "0.0.0.0/0, ::/0"
	}
	if len(raw) > 2048 {
		return nil
	}
	parts := strings.Split(raw, ",")
	if len(parts) > 64 {
		return nil
	}
	out := make([]netip.Prefix, 0, len(parts))
	for _, part := range parts {
		p, err := netip.ParsePrefix(strings.TrimSpace(part))
		if err != nil || p.Addr().Is4In6() || p != p.Masked() {
			return nil
		}
		out = append(out, p)
	}
	return out
}
func (e exitSpec) permits(ip netip.Addr) bool {
	for _, a := range e.ips() {
		if a.Is4() == ip.Is4() {
			for _, p := range e.prefixes() {
				if p.Contains(ip) {
					return true
				}
			}
		}
	}
	return false
}
func (e exitSpec) valid(h *Handler) bool {
	if (e.UOT != 0 && e.UOT != 2) || (e.Type != "naive" && (e.UOT != 0 || e.TFO || e.DisablePadding)) {
		return false
	}
	if e.Type == "retired" {
		return e.Disabled && e == (exitSpec{Name: e.Name, Type: "retired", Disabled: true})
	}
	if !e.isWarp() && e.Type != "wireguard" && (e.MTU != 0 || e.PersistentKeepalive != nil || e.AllowedIPs != "") {
		return false
	}
	host, p, err := net.SplitHostPort(e.Endpoint)
	port, pe := strconv.ParseUint(p, 10, 16)
	if err != nil || pe != nil || port == 0 || host == "" || len(host) > 253 || h.protectedHost(host) {
		return false
	}
	if ip := net.ParseIP(host); ip != nil {
		if h.hardenedIPDenied(ip) {
			return false
		}
	} else if !domainPattern.MatchString(strings.ToLower(host)) {
		return false
	}
	switch e.Type {
	case "warp", "warp-plus", "wireguard":
		if keyHex(e.Secret) == "" || keyHex(e.PublicKey) == "" || e.mtu() < 1280 || e.mtu() > 9000 || e.keepalive() < 0 || e.keepalive() > 65535 {
			return false
		}
		for _, a := range e.ips() {
			for _, p := range e.prefixes() {
				if p.Addr().Is4() == a.Is4() {
					return true
				}
			}
		}
		return false
	case "naive", "https", "socks5":
		return len(e.Username) <= 255 && len(e.Secret) <= 255 && !strings.Contains(e.Username, ":") && (e.Username == "") == (e.Secret == "") && (e.Type != "naive" || e.Username != "")
	}
	return false
}

// Resolve only the next hop here. The destination has already been checked and
// pinned to a numeric address, even for SOCKS and HTTP CONNECT.
var errTunnelStart = errors.New("wireguard initialization failed")
var errPeerDNS = errors.New("peer DNS unavailable")
var errPeerACL = errors.New("peer blocked by ACL")

func (e *routeExit) connect(ctx context.Context, h *Handler, target string) (net.Conn, error) {
	return e.connectNetwork(ctx, h, "tcp", target)
}

func (e *routeExit) connectNetwork(ctx context.Context, h *Handler, network, target string) (net.Conn, error) {
	if e.Type == "direct" {
		d := net.Dialer{Timeout: time.Duration(h.DialTimeout), KeepAlive: 30 * time.Second}
		if err := e.source.bind(&d, network, target); err != nil {
			return nil, err
		}
		if d.LocalAddr == nil {
			return h.dialContext(ctx, network, target)
		}
		return d.DialContext(ctx, network, target)
	}
	if e.isWarp() || e.Type == "wireguard" {
		dest, err := netip.ParseAddrPort(target)
		if err != nil || !e.permits(dest.Addr()) {
			return nil, noRoute
		}
		// Reuse the pinned peer. WireGuard renews its session independently.
		e.tunnel.mu.Lock()
		ready := e.tunnel.dev != nil
		e.tunnel.mu.Unlock()
		if ready {
			return e.tunnel.dialNetwork(ctx, e.exitSpec, "", network, target)
		}
	}
	if network == "udp" && !e.isWarp() && e.Type != "wireguard" && !(e.Type == "naive" && e.UOT == 2) {
		return nil, noRoute
	}
	host, port, _ := net.SplitHostPort(e.Endpoint)
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil || len(ips) == 0 {
		return nil, errPeerDNS
	}
	if e.Type == "wireguard" || e.isWarp() {
		allowed := false
		for _, a := range ips {
			if !h.hardenedIPDenied(a.IP) && a.Zone == "" {
				allowed = true
				break
			}
		}
		if !allowed {
			return nil, errPeerACL
		}
	}
	for _, a := range ips {
		if h.hardenedIPDenied(a.IP) || a.Zone != "" {
			continue
		}
		addr := net.JoinHostPort(a.IP.String(), port)
		switch e.Type {
		case "warp", "warp-plus", "wireguard":
			return e.tunnel.dialNetwork(ctx, e.exitSpec, addr, network, target)
		case "socks5":
			var auth *proxy.Auth
			if e.Username != "" {
				auth = &proxy.Auth{User: e.Username, Password: e.Secret}
			}
			peer := &net.Dialer{}
			if e.source.bind(peer, "tcp", addr) != nil {
				continue
			}
			d, err := proxy.SOCKS5("tcp", addr, auth, peer)
			if err != nil {
				return nil, err
			}
			c, err := d.(proxy.ContextDialer).DialContext(ctx, "tcp", target)
			if err == nil {
				return c, nil
			}
		case "naive", "https":
			c, err := e.connectTLSNetwork(ctx, addr, host, network, target)
			if err == nil {
				return c, nil
			}
		}
	}
	return nil, noRoute
}

type streamExit struct {
	net.Conn
	reader  io.Reader
	writer  io.Writer
	cleanup func()
}

func (c *streamExit) Read(b []byte) (int, error)  { return c.reader.Read(b) }
func (c *streamExit) Write(b []byte) (int, error) { return c.writer.Write(b) }
func (c *streamExit) CloseWrite() error {
	if w, ok := c.writer.(closeWriter); ok {
		return w.CloseWrite()
	}
	if w, ok := c.writer.(*io.PipeWriter); ok {
		return w.Close()
	}
	return nil
}
func (c *streamExit) Close() error {
	if c.cleanup != nil {
		c.cleanup()
	}
	return c.Conn.Close()
}

func (e *routeExit) connectTLSNetwork(ctx context.Context, addr, host, network, target string) (net.Conn, error) {
	protocols := []string{"http/1.1"}
	if e.Type == "naive" {
		protocols = []string{"h2"}
	}
	d := tls.Dialer{Config: &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12, NextProtos: protocols}}
	if e.TFO && e.Type == "naive" {
		d.NetDialer = fastOpenDialer()
	}
	if d.NetDialer == nil {
		d.NetDialer = &net.Dialer{}
	}
	if err := e.source.bind(d.NetDialer, "tcp", addr); err != nil {
		return nil, err
	}
	c, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	if e.Type == "naive" && c.(*tls.Conn).ConnectionState().NegotiatedProtocol != "h2" {
		c.Close()
		return nil, noRoute
	}
	if network == "udp" {
		return e.openUOT(ctx, c, target)
	}
	return e.openConnect(ctx, c, target)
}
func (e *routeExit) openConnect(ctx context.Context, c net.Conn, target string) (net.Conn, error) {
	ok := false
	defer func() {
		if !ok {
			c.Close()
		}
	}()
	if deadline, exists := ctx.Deadline(); exists {
		c.SetDeadline(deadline)
	}
	req := &http.Request{Method: "CONNECT", Host: target, URL: &url.URL{Host: target}, Header: make(http.Header)}
	if e.Username != "" {
		req.Header.Set("Proxy-Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(e.Username+":"+e.Secret)))
	}
	if e.Type == "https" {
		if req.Write(c) != nil {
			return nil, noRoute
		}
		reader := bufio.NewReader(c)
		resp, err := http.ReadResponse(reader, req)
		if err != nil || resp.StatusCode != 200 {
			return nil, noRoute
		}
		c.SetDeadline(time.Time{})
		ok = true
		return &streamExit{Conn: c, reader: reader, writer: c}, nil
	}
	cc, err := (&http2.Transport{}).NewClientConn(c)
	if err != nil {
		return nil, err
	}
	if !e.DisablePadding {
		req.Header.Set("Padding", strings.Repeat("~", 48))
	}
	pr, pw := io.Pipe()
	req.Body = pr
	resp, err := cc.RoundTrip(req)
	if err != nil || resp.StatusCode != 200 || (!e.DisablePadding && resp.Header.Get("Padding") == "") {
		pw.Close()
		cc.Close()
		return nil, noRoute
	}
	c.SetDeadline(time.Time{})
	if e.DisablePadding {
		ok = true
		return &streamExit{Conn: c, reader: resp.Body, writer: pw, cleanup: func() { pw.Close(); resp.Body.Close(); cc.Close() }}, nil
	}
	// Both directions use the same eight-frame codec as our inbound listener.
	in, decoded := io.Pipe()
	plain, out := io.Pipe()
	go func() {
		_, err := flushingIoCopy(pw, plain, make([]byte, 65536), AddPadding)
		pw.CloseWithError(err)
		plain.CloseWithError(err)
	}()
	go func() {
		_, err := flushingIoCopy(decoded, resp.Body, make([]byte, 65536), RemovePadding)
		decoded.CloseWithError(err)
		resp.Body.Close()
	}()
	ok = true
	return &streamExit{Conn: c, reader: in, writer: out, cleanup: func() { out.Close(); in.Close(); pw.Close(); resp.Body.Close(); cc.Close() }}, nil
}

// A userspace tunnel never modifies host routes, DNS, interfaces or SSH.
// Unchanged exits keep their device. Replaced WARP peers must not overlap.
type wireTunnel struct {
	bind    conn.Bind
	mu      sync.Mutex
	dev     *device.Device
	stack   *netstack.Net
	refs    int
	retired bool
	stopped bool
	streams map[*wireConn]struct{}
}

// A WARP endpoint can roam back to the old socket on any packet, including
// keepalives. Stop UDP synchronously, then release only this exit's streams.
// A pending dial retains the stack until it returns, but cannot publish a
// connection after the peer is stopped.
func (w *wireTunnel) stopForReplacement() {
	w.mu.Lock()
	w.retired = true
	w.stopped = true
	if w.dev != nil {
		_ = w.dev.Down()
	}
	streams := w.streams
	w.streams = nil
	w.tryClose()
	w.mu.Unlock()
	for c := range streams {
		c.Close()
	}
}

func (w *wireTunnel) retire() { w.mu.Lock(); defer w.mu.Unlock(); w.retired = true; w.tryClose() }
func (w *wireTunnel) tryClose() {
	if w.retired && w.refs == 0 && w.dev != nil {
		w.dev.Close()
		w.dev = nil
		w.stack = nil
	}
}
func (w *wireTunnel) release() { w.mu.Lock(); defer w.mu.Unlock(); w.refs--; w.tryClose() }

type wireConn struct {
	net.Conn
	owner *wireTunnel
	once  sync.Once
}

func (c *wireConn) CloseWrite() error {
	if w, ok := c.Conn.(closeWriter); ok {
		return w.CloseWrite()
	}
	return nil
}
func (c *wireConn) Close() error {
	var err error
	c.once.Do(func() {
		err = c.Conn.Close()
		w := c.owner
		w.mu.Lock()
		delete(w.streams, c)
		w.refs--
		w.tryClose()
		w.mu.Unlock()
	})
	return err
}
func (w *wireTunnel) acquire(e exitSpec, addr string) (*netstack.Net, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.retired {
		return nil, noRoute
	}
	if w.dev == nil {
		tun, stack, err := netstack.CreateNetTUN(e.ips(), nil, e.mtu())
		if err != nil {
			return nil, errTunnelStart
		}
		bind := w.bind
		if bind == nil {
			bind = conn.NewDefaultBind()
		}
		dev := device.NewDevice(tun, bind, device.NewLogger(device.LogLevelSilent, ""))
		cfg := fmt.Sprintf("private_key=%s\npublic_key=%s\nendpoint=%s\n", keyHex(e.Secret), keyHex(e.PublicKey), addr)
		for _, p := range e.prefixes() {
			cfg += "allowed_ip=" + p.String() + "\n"
		}
		cfg += fmt.Sprintf("persistent_keepalive_interval=%d\n", e.keepalive())
		if dev.IpcSet(cfg) != nil || dev.Up() != nil {
			dev.Close()
			return nil, errTunnelStart
		}
		w.dev = dev
		w.stack = stack
	}
	w.refs++
	return w.stack, nil
}
func (w *wireTunnel) dial(ctx context.Context, e exitSpec, addr, target string) (net.Conn, error) {
	return w.dialNetwork(ctx, e, addr, "tcp", target)
}

func (w *wireTunnel) dialNetwork(ctx context.Context, e exitSpec, addr, network, target string) (net.Conn, error) {
	stack, err := w.acquire(e, addr)
	if err != nil {
		return nil, err
	}
	c, err := stack.DialContext(ctx, network, target)
	if err != nil {
		w.release()
		return nil, err
	}
	stream := &wireConn{Conn: c, owner: w}
	if e.isWarp() {
		w.mu.Lock()
		if w.stopped {
			w.mu.Unlock()
			stream.Close()
			return nil, noRoute
		}
		if w.streams == nil {
			w.streams = make(map[*wireConn]struct{})
		}
		w.streams[stream] = struct{}{}
		w.mu.Unlock()
	}
	return stream, nil
}
