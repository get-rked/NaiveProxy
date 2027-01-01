package forwardproxy

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/netip"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func (h *Handler) openRoutes() error {
	m := &routeManager{handler: h, path: filepath.Join(filepath.Dir(h.PolicyFile), "outbounds.json")}
	m.initialDirect.exitSpec = exitSpec{Name: "direct", Type: "direct"}
	h.accounting.routes = m
	return m.reload()
}

// Keep diagnostics available before the first save without switching normal
// connections to routed mode or disabling HTTP connection reuse.
func (m *routeManager) diagnosticTable() *routeTable {
	if t := m.current.Load(); t != nil {
		return t
	}
	return &routeTable{handler: m.handler, exits: map[string]*routeExit{"direct": &m.initialDirect}}
}
func (m *routeManager) command(req liveChange) any {
	switch req.Operation {
	case "outbounds.explain":
		var q struct{ User, Host, IP string }
		t := m.current.Load()
		if json.Unmarshal(req.Config, &q) != nil || len(q.Host)>253 || len(q.User)>128 || net.ParseIP(q.IP)==nil { return false }
		if t == nil { return map[string]any{"target":"direct","rule":0,"personal":false} }
		target, rule := t.decision(q.User, strings.ToLower(strings.TrimSuffix(q.Host,".")), net.ParseIP(q.IP))
		return map[string]any{"target":target,"rule":rule,"personal":t.cfg.Users[q.User]!=""}
	case "outbounds.validate":
		validation := routeManager{handler: m.handler, path: m.path, candidate: true}
		_, err := validation.compile(req.Config)
		return err == nil
	case "outbounds.reload":
		return m.reload() == nil
	case "outbounds.status":
		out := map[string]exitStatus{}
		if t := m.diagnosticTable(); t != nil {
			for name, e := range t.exits {
				var s exitStatus
				testing := e.testing.Load()
				if p := e.status.Load(); p != nil {
					s = *p
				}
				switch e.lastTransport.Load() {
				case 2:
					s.LastTransport = "h2"
				case 3:
					s.LastTransport = "h3"
				}
				if name=="direct"{
     for i:=range t.cfg.Rules{s.Hits=append(s.Hits,t.hits[i].Load())}
     s.Failovers=map[string]string{}
     for k,g:=range t.groups{if member:=g.selected.Load();member!=nil{s.Failovers[k]=*member}}
    }
    s.RetryAt, s.AverageMS = e.health.read()
				s.Testing = testing
				s.Sent = e.sent.Load()
				s.Received = e.received.Load()
				out[name] = s
			}
		}
		return out
	case "outbounds.check":
		if t := m.diagnosticTable(); t != nil {
			if e := t.exits[req.Username]; e != nil && !e.Disabled {
				t.startProbe(context.Background(), e)
				return true
			}
		}
	}
	return false
}
func (t *routeTable) monitor(ctx context.Context) {
	// Compiling or reloading a table without a provisioned transport
	// must never start network traffic.
	if t.handler == nil || t.handler.dialContext == nil { return }
	set := map[string]bool{}
	for _, g := range t.groups {
		if g.Mode == "urltest" || g.Mode == "failover" || g.Mode == "balance" {
			for _, n := range g.Members {
				set[n] = true
			}
		}
	}
	if len(set) == 0 {
		return
	}
	interval:=t.cfg.ProbeSeconds
 if interval==0{interval=120}
 tick := time.NewTicker(time.Duration(interval)*time.Second)
	defer tick.Stop()
	for {
		for n := range set {
			if e := t.exits[n]; !e.Disabled {
				t.startProbe(ctx, e)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
func (t *routeTable) startProbe(parent context.Context, e *routeExit) {
	if parent.Err()!=nil || t.handler == nil || t.handler.dialContext==nil { return }
	if !e.testing.CompareAndSwap(false, true) {
		return
	}
	go t.runProbe(parent, e)
}

type handshakeSummary struct{ seconds int64 }

// The IPC export also includes key material. Inspect only the timestamp,
// never retain the buffer or send it to the UI or logger.
func (s *handshakeSummary) Write(data []byte) (int, error) {
	n := len(data)
	for len(data) > 0 {
		line, rest, _ := bytes.Cut(data, []byte("\n"))
		if value, ok := bytes.CutPrefix(line, []byte("last_handshake_time_sec=")); ok {
			s.seconds, _ = strconv.ParseInt(string(value), 10, 64)
		}
		data = rest
	}
	return n, nil
}
func (w *wireTunnel) lastHandshake() int64 {
	w.mu.Lock()
	defer w.mu.Unlock()
	var s handshakeSummary
	if w.dev != nil {
		_ = w.dev.IpcGetOperation(&s)
	}
	return s.seconds
}

func (t *routeTable) runProbe(parent context.Context, e *routeExit) {
	defer e.testing.Store(false)
	ctx, cancel := context.WithTimeout(parent, 12*time.Second)
	defer cancel()
	start := time.Now()
	wg := e.isWarp() || e.Type == "wireguard"
	// Test destinations independently. Source families only constrain the
	// connection to a proxy peer, never the addresses beyond that peer.
	probe := func(v6 bool) exitStatus {
		if e.Type == "direct" && ((v6 && e.source.v6 == "off") || (!v6 && e.source.v4 == "off")) {
			return exitStatus{Error: "disabled"}
		}
		if e.Type != "naive" && e.Type != "https" && e.Type != "socks5" {
			return t.traceFamily(ctx, e, v6)
		}
		ip := "1.1.1.1"
		if v6 {
			ip = "2606:4700:4700::1111"
		}
		// A stalled trace must not consume the DNS probe's deadline.
		dns := make(chan string, 1)
		go func() { dns <- t.probeDoH(ctx, e, ip) }()
		traceCtx := ctx
		if v6 {
			var stop context.CancelFunc
			traceCtx, stop = context.WithTimeout(ctx, 8*time.Second)
			defer stop()
		}
		s := t.traceFamily(traceCtx, e, v6)
		if v6 && !s.Online && ctx.Err() == nil {
			// Keep the target pinned and use the same exit as the primary check.
			// A direct dial or the peer's AAAA record cannot prove the exit IP.
			const host = "api6.ipify.org"
			ips, _ := net.DefaultResolver.LookupNetIP(ctx, "ip6", host)
			for _, addr := range ips {
				if !addr.Is6() || addr.Is4In6() || addr.Zone() != "" || t.handler.hardenedIPDenied(net.IP(addr.AsSlice())) {
					continue
				}
				if alt := t.trace(ctx, e, host, addr.String()); alt.Online {
					s = alt
				}
				break
			}
		}
		if v6 {
			s.DNS6 = <-dns
		} else {
			s.DNS4 = <-dns
		}
		return s
	}
	ch := make(chan exitStatus, 1)
	go func() { ch <- probe(true) }()
	v4 := probe(false)
	v6 := <-ch
	s := combineTraces(v4, v6)
	if wg {
		s.LastHandshake = e.tunnel.lastHandshake()
		if !s.Online && s.LastHandshake == 0 && (s.Error == "timeout" || s.Error == "connect") {
			s.Error = "handshake"
		}
	}
	s.Checked = start.Unix()
	s.Latency4, s.Latency6 = v4.Latency, v6.Latency
	// Each address family has its own probe result.
	if parent.Err() != nil { return }
	e.health.record(time.Now(), s.Online, s.Latency)
	e.status.Store(&s)
	for _, g := range t.groups {
		if g.Mode == "urltest" {
			t.rankGroup(g)
		}
	}
}

func combineTraces(v4, v6 exitStatus) exitStatus {
	s := v4
	if !s.Online && (v6.Online || s.Error == "disabled" || s.Error == "allowed_ips" || s.IP == "" && v6.IP != "") {
		s = v6
	}
	s.IP, s.IPv6 = v4.IP, v6.IP
	s.DNS4, s.DNS6 = v4.DNS4, v6.DNS6
	s.Error4, s.Error6 = v4.Error, v6.Error
	return s
}

func (t *routeTable) traceFamily(ctx context.Context, e *routeExit, v6 bool) exitStatus {
	fixed, network := "1.1.1.1", "ip4"
	if v6 {
		fixed, network = "2606:4700:4700::1111", "ip6"
	}
	wg := e.isWarp() || e.Type == "wireguard"
	var s exitStatus
	s.Error = "allowed_ips"
	if wg || e.Type == "naive" || e.Type == "https" || e.Type == "socks5" {
		lookup, stop := context.WithTimeout(ctx, 2*time.Second)
		ips, _ := net.DefaultResolver.LookupNetIP(lookup, network, "www.cloudflare.com")
		stop()
		for _, ip := range ips {
			if t.handler.hardenedIPDenied(net.IP(ip.AsSlice())) || wg && !e.permits(ip) {
				continue
			}
			attempt, end := context.WithTimeout(ctx, 6*time.Second)
			s = t.trace(attempt, e, "www.cloudflare.com", ip.String())
			end()
			if s.Online {
				return s
			}
			break
		}
	}
	if wg && !e.permits(netip.MustParseAddr(fixed)) {
		return s
	}
	fallback := t.trace(ctx, e, "one.one.one.one", fixed)
	if !fallback.Online && s.IP != "" {
		return s
	}
	return fallback
}

func (t *routeTable) trace(ctx context.Context, e *routeExit, host, ip string) exitStatus {
	start := time.Now()
	var s exitStatus
	tr := &http.Transport{DisableKeepAlives: true, DialContext: func(_ context.Context, _, _ string) (net.Conn, error) {
		return e.connect(ctx, t.handler, net.JoinHostPort(ip, "443"))
	}}
	path := "/cdn-cgi/trace"
	if host == "api6.ipify.org" {
		path = "/"
	}
	req, _ := http.NewRequestWithContext(ctx, "GET", "https://"+host+path, nil)
	if e.Type == "naive" || e.Type == "https" {
		req = req.WithContext(httptrace.WithClientTrace(req.Context(), &httptrace.ClientTrace{GotConn: func(info httptrace.GotConnInfo) {
			s.PeerIP, _, _ = net.SplitHostPort(info.Conn.RemoteAddr().String())
		}}))
	}
	resp, err := tr.RoundTrip(req)
	s.Latency = time.Since(start).Milliseconds()
	if err != nil {
		s.Error = "connect"
		var cert *tls.CertificateVerificationError
		var failure *cascadeFailure
		if errors.As(err, &failure) {
			s.Error = failure.code
		} else if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			s.Error = "timeout"
		} else if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			s.Error = "trace_eof"
		} else if errors.As(err, &cert) {
			s.Error = "tls"
		} else if errors.Is(err, errTunnelStart) {
			s.Error = "tunnel_start"
		} else if errors.Is(err, errPeerDNS) {
			s.Error = "peer_dns"
		} else if errors.Is(err, errPeerACL) {
			s.Error = "peer_acl"
		}
		return s
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		s.Error = "http_" + strconv.Itoa(resp.StatusCode)
		return s
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if err != nil {
		s.Error = "read"
		return s
	}
	if host == "api6.ipify.org" {
		s.IP = parsePublicIPv6(data)
		s.Online = s.IP != ""
	} else {
		parseExitTrace(data, e.Type, &s)
	}
	if s.IP != "" && !sameTraceFamily(ip, s.IP) {
		s.IP, s.Online, s.Error = "", false, "trace_family"
		return s
	}
	if s.IP == "" {
		s.Error = "invalid_trace"
	} else if !s.Online {
		s.Error = "warp_off"
		if e.Type == "warp-plus" {
			s.Error = "warp_plus_off"
		}
	}
	return s
}
func parseExitTrace(data []byte, kind string, s *exitStatus) {
	for _, line := range strings.Split(string(data), "\n") {
		k, v, _ := strings.Cut(strings.TrimSpace(line), "=")
		switch k {
		case "ip":
			if net.ParseIP(v) != nil {
				s.IP = v
			}
		case "loc":
			s.Country = v
		case "warp":
			s.Warp = v
		}
	}
	s.Online = s.IP != ""
	switch kind {
	case "warp":
		s.Online = s.Online && (s.Warp == "on" || s.Warp == "plus")
	case "warp-plus":
		s.Online = s.Online && s.Warp == "plus"
	}
}

func sameTraceFamily(target, reported string) bool {
	a, err := netip.ParseAddr(target)
	b, other := netip.ParseAddr(reported)
	return err == nil && other == nil && a.Unmap().Is4() == b.Unmap().Is4()
}

func parsePublicIPv6(data []byte) string {
	addr, err := netip.ParseAddr(strings.TrimSpace(string(data)))
	if err != nil || !addr.Is6() || addr.Is4In6() || addr.Zone() != "" ||
		hardenedDestinationDenied(net.IP(addr.AsSlice()), "maximum") {
		return ""
	}
	return addr.String()
}
