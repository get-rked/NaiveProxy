package forwardproxy

import (
	"context"
	"io"
	"net"
	"net/http"
	"path/filepath"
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
	set := map[string]bool{}
	for _, g := range t.groups {
		if g.Mode == "urltest" {
			for _, n := range g.Members {
				set[n] = true
			}
		}
	}
	if len(set) == 0 {
		return
	}
	tick := time.NewTicker(2 * time.Minute)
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
	if !e.testing.CompareAndSwap(false, true) {
		return
	}
	go t.runProbe(parent, e)
}
func (t *routeTable) runProbe(parent context.Context, e *routeExit) {
	defer e.testing.Store(false)
	ctx, cancel := context.WithTimeout(parent, 12*time.Second)
	defer cancel()
	start := time.Now()
	s := &exitStatus{Checked: start.Unix()}
	t.trace(ctx, e, "1.1.1.1:443", s)
	s.Latency = time.Since(start).Milliseconds()
	if e.Type == "warp" || e.Type == "wireguard" {
		for _, ip := range e.ips() {
			if ip.Is6() {
				var v6 exitStatus
				t.trace(ctx, e, "[2606:4700:4700::1111]:443", &v6)
				s.IPv6 = v6.IP
				if s.IP == "" && v6.Online {
					s.Country = v6.Country
					s.Warp = v6.Warp
					s.Online = true
					s.Latency = time.Since(start).Milliseconds()
				}
			}
		}
	}
	e.status.Store(s)
}
func (t *routeTable) trace(ctx context.Context, e *routeExit, addr string, s *exitStatus) {
	// Transport dials can outlive a canceled request. Bound the dial independently.
	tr := &http.Transport{DisableKeepAlives: true, DialContext: func(_ context.Context, _, _ string) (net.Conn, error) {
		return e.connect(ctx, t.handler, addr)
	}}
	req, _ := http.NewRequestWithContext(ctx, "GET", "https://one.one.one.one/cdn-cgi/trace", nil)
	resp, err := tr.RoundTrip(req)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if err != nil {
		return
	}
	parseExitTrace(data, e.Type, s)
}
func parseExitTrace(data []byte, kind string, s *exitStatus) {
	for _, line := range strings.Split(string(data), "\n") {
		k, v, _ := strings.Cut(line, "=")
		switch k {
		case "ip":
			if net.ParseIP(v) != nil {
				s.IP = v
			}
		case "loc":
			s.Country = v
		case "gateway":
			s.Gateway = v
		case "warp":
			s.Warp = v
		}
	}
	s.Online = s.IP != ""
	switch kind {
	case "warp":
		s.Online = s.Online && (s.Warp == "on" || s.Warp == "plus")
	case "warp-zero-trust":
		s.Online = s.Online && s.Gateway == "on"
	}
}
