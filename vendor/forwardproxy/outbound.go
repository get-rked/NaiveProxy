package forwardproxy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/oschwald/maxminddb-golang"
)

type routeUser struct{}
type exitSpec struct {
	Transport                                                    string `json:"Transport,omitempty"`
	AllowedIPs                                                   string `json:"AllowedIPs,omitempty"`
	MTU                                                          int    `json:"MTU,omitempty"`
	PersistentKeepalive                                          *int   `json:"PersistentKeepalive,omitempty"`
	DisablePadding                                               bool   `json:"DisablePadding,omitempty"`
	UOT                                                          uint8  `json:"UOT,omitempty"`
	TFO                                                          bool   `json:"TFO,omitempty"`
	Name, Type, Endpoint, Username, Secret, PublicKey, Addresses string
	Disabled                                                     bool
}
type routeGroup struct {
	Name, Mode string
	Members    []string
}
type routeRule struct {
 start,end int
	Disabled      bool   `json:"Disabled,omitempty"`
	Comment       string `json:"Comment,omitempty"`
	Match, Target string
  Set string `json:"Set,omitempty"`
  Window string `json:"Window,omitempty"`
	prefix        netip.Prefix
}
type routeConfig struct {
 ProbeSeconds int `json:"ProbeSeconds,omitempty"`
	SourceIPv4 string `json:"SourceIPv4,omitempty"`
	SourceIPv6 string `json:"SourceIPv6,omitempty"`
	Default    string
	Exits      []exitSpec
	Groups     []routeGroup
	Rules      []routeRule
	Users      map[string]string
}

var invalidRoute = errors.New("invalid outbound configuration")
var noRoute = errors.New("outbound unavailable")
var routeName = regexp.MustCompile("^[a-zA-Z0-9_-]{1,48}$")
var domainPattern = regexp.MustCompile("^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)*$")
var services = map[string][]string{
	"apple":    {"apple.com", "apple-dns.net", "icloud.com", "icloud.net", "mzstatic.com", "cdn-apple.com", "apple-cloudkit.com"},
	"google":   {"google.com", "googleapis.com", "gstatic.com", "googleusercontent.com"},
	"youtube":  {"youtube.com", "youtu.be", "googlevideo.com", "ytimg.com"},
	"telegram": {"telegram.org", "t.me", "telegram.me"},
}

type exitStatus struct {
 Hits []uint64 `json:"Hits,omitempty"`
 Failovers map[string]string `json:"Failovers,omitempty"`
	LastTransport           string `json:"LastTransport,omitempty"`
	Error4, Error6          string
	PeerIP, DNS4, DNS6      string
	Error                   string
	LastHandshake           int64
	Testing                 bool
	IP, IPv6, Country, Warp string
	Latency                 int64
	Checked                 int64
	Online                  bool
	RetryAt, AverageMS, Latency4, Latency6 int64
	Sent, Received          uint64
}
type routeExit struct {
	source sourcePolicy
	exitSpec
	sent, received atomic.Uint64
	testing        atomic.Bool
	health         exitHealth
	status         atomic.Pointer[exitStatus]
	tunnel         wireTunnel
	naive          naivePool
	quic           naivePool
	lastTransport  atomic.Uint32
}
type groupState struct {
 selected atomic.Pointer[string]
	routeGroup
	seq   atomic.Uint64
	mu    sync.Mutex
	order atomic.Pointer[[]string]
}
type routeTable struct {
 hits [512]atomic.Uint64
 timed []int
	index   routeIndex
	cfg     routeConfig
	exits   map[string]*routeExit
	groups  map[string]*groupState
	country *maxminddb.Reader
	handler *Handler
	cancel  context.CancelFunc
}
type routeManager struct {
	reloadMu      sync.Mutex
	initialDirect routeExit
	candidate     bool
	path          string
	handler       *Handler
	current       atomic.Pointer[routeTable]
}

func (m *routeManager) compile(raw []byte) (*routeTable, error) {
	var cfg routeConfig
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if len(raw) > 96<<10 || dec.Decode(&cfg) != nil || dec.Decode(new(any)) != io.EOF || len(cfg.Exits) > 32 || len(cfg.Groups) > 32 || len(cfg.Rules) > 512 || len(cfg.Users) > 500 {
		return nil, invalidRoute
	}
	if cfg.ProbeSeconds!=0&&(cfg.ProbeSeconds<30||cfg.ProbeSeconds>3600){return nil,invalidRoute}
 t := &routeTable{cfg: cfg, handler: m.handler, exits: map[string]*routeExit{"direct": {exitSpec: exitSpec{Name: "direct", Type: "direct"}}}, groups: map[string]*groupState{}}
	source := sourcePolicy{cfg.SourceIPv4, cfg.SourceIPv6}
	if !source.valid(m.candidate) {
		return nil, invalidRoute
	}
	t.exits["direct"].source = source
	validName := func(s string) bool {
		return routeName.MatchString(s) && s != "block" && t.exits[s] == nil && t.groups[s] == nil
	}
	for _, e := range cfg.Exits {
		// Preserve route references without ever dialing a removed local proxy.
		if e.Type == "warp-zero-trust" {
			e = exitSpec{Name: e.Name, Type: "retired", Disabled: true}
		}
		if !validName(e.Name) || !e.valid(m.handler) {
			return nil, invalidRoute
		}
		exit := &routeExit{exitSpec: e}
		if e.Type == "naive" || e.Type == "https" || e.Type == "socks5" {
			exit.source = source
		}
		t.exits[e.Name] = exit
	}
	for _, g := range cfg.Groups {
		if !validName(g.Name) || len(g.Members) < 1 || len(g.Members) > 32 {
			return nil, invalidRoute
		}
		switch g.Mode {
		case "manual", "failover", "balance", "urltest":
		default:
			return nil, invalidRoute
		}
		seen := map[string]bool{}
		for _, n := range g.Members {
			if t.exits[n] == nil || seen[n] {
				return nil, invalidRoute
			}
			seen[n] = true
		}
		t.groups[g.Name] = &groupState{routeGroup: g}
	}
	known := func(n string) bool { return n == "block" || t.exits[n] != nil || t.groups[n] != nil }
	if !known(cfg.Default) {
		return nil, invalidRoute
	}
	for u, n := range cfg.Users {
		if u == "" || len(u) > 128 || !known(n) {
			return nil, invalidRoute
		}
	}
	for i, r := range cfg.Rules {
		k, v, _ := strings.Cut(r.Match, ":")
		if len(r.Set)>96{return nil,invalidRoute}
  if r.Window!=""{
   a,b,ok:=strings.Cut(r.Window,"-")
   start,e1:=time.Parse("15:04",a);end,e2:=time.Parse("15:04",b)
   if !ok||len(a)!=5||len(b)!=5||e1!=nil||e2!=nil||a==b{return nil,invalidRoute}
   t.cfg.Rules[i].start=start.Hour()*60+start.Minute()
   t.cfg.Rules[i].end=end.Hour()*60+end.Minute()
  }
  if utf8.RuneCountInString(r.Comment) > 120 || !known(r.Target) || v == "" || len(v) > 253 {
			return nil, invalidRoute
		}
		switch k {
		case "domain":
			if !domainPattern.MatchString(v) {
				return nil, invalidRoute
			}
		case "service":
			if services[v] == nil {
				return nil, invalidRoute
			}
		case "cidr":
			p, err := netip.ParsePrefix(v)
			if err != nil {
				return nil, invalidRoute
			}
			t.cfg.Rules[i].prefix = p
		case "geo":
			if len(v) != 2 || v[0] < 'a' || v[0] > 'z' || v[1] < 'a' || v[1] > 'z' {
				return nil, invalidRoute
			}
			if !r.Disabled && t.country == nil {
				filename := "outbound-country.mmdb"
				if m.candidate {
					filename = "outbound-country.next"
				}
				data, err := os.ReadFile(filepath.Join(filepath.Dir(m.path), filename))
				if err != nil {
					return nil, invalidRoute
				}
				t.country, err = maxminddb.FromBytes(data)
				if err != nil || !strings.Contains(strings.ToLower(t.country.Metadata.DatabaseType), "country") {
					return nil, invalidRoute
				}
			}
		default:
			return nil, invalidRoute
		}
	}
	t.buildIndex()
	return t, nil
}

func (m *routeManager) reload() error {
	m.reloadMu.Lock()
	defer m.reloadMu.Unlock()
	b, err := os.ReadFile(m.path)
	if os.IsNotExist(err) && m.current.Load() == nil {
		return nil
	}
	if err != nil {
		return err
	}
	t, err := m.compile(b)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.cancel = cancel
	old := m.current.Load()
	if old != nil {
		for name, e := range t.exits {
			if prev := old.exits[name]; prev != nil && prev.source == e.source && prev.exitSpec.sameSettings(e.exitSpec) {
				t.exits[name] = prev
			}
		}
	}
	// Stop the previous WARP peer before a replacement can send a
	// handshake with the same identity from a different UDP socket.
	if old != nil {
		old.drain(t)
	}
	m.current.Store(t)
	go t.monitor(ctx)
	return nil
}
func (t *routeTable) close() { t.drain(nil) }
func (t *routeTable) drain(next *routeTable) {
	if t.cancel != nil {
		t.cancel()
	}
	for name, e := range t.exits {
		if next == nil || next.exits[name] != e {
			if e.Type == "naive" {
				e.naive.retire()
				e.quic.retire()
			} else if next != nil && e.isWarp() {
				e.tunnel.stopForReplacement()
			} else {
				e.tunnel.retire()
			}
		}
	}
}
func domainMatches(h, d string) bool { return h == d || strings.HasSuffix(h, "."+d) }
func (t *routeTable) candidates(n string) []string {
	g := t.groups[n]
	if g == nil {
		return []string{n}
	}
	a := g.Members
	switch g.Mode {
	case "manual":
		return a[:1]
	case "balance":
		i := int((g.seq.Add(1) - 1) % uint64(len(a)))
		if i == 0 {
			return a
		}
		return append(a[i:len(a):len(a)], a[:i]...)
	case "urltest":
		if order := g.order.Load(); order != nil {
			return *order
		}
		return t.rankGroup(g)
	}
	return a
}
func (t *routeTable) dial(ctx context.Context, n, address string) (net.Conn, error) {
	return t.dialNetwork(ctx, "tcp", n, address)
}

func (t *routeTable) dialNetwork(ctx context.Context, network, n, address string) (net.Conn, error) {
	names := t.candidates(n)
	if g := t.groups[n]; g != nil && g.Mode != "manual" {
		names = t.availableFirst(names, time.Now())
		// Cap the entire failover chain, including retries, at the caller's
		// deadline or twelve seconds, whichever comes first.
		var stop context.CancelFunc
		ctx, stop = context.WithTimeout(ctx, 12*time.Second)
		defer stop()
	}
	for i, name := range names {
		e := t.exits[name]
		if e == nil || e.Disabled || ctx.Err() != nil {
			continue
		}
		budget := 10*time.Second
		if i+1 < len(names) {
			budget = 4*time.Second
			if deadline, ok := ctx.Deadline(); ok {
				budget = min(budget, max(time.Millisecond, time.Until(deadline)/2))
			}
		}
		attempt, cancel := context.WithTimeout(ctx, budget)
		c, err := e.connectNetwork(attempt, t.handler, network, address)
		timedOut := attempt.Err() == context.DeadlineExceeded
		cancel()
		if ctx.Err() == nil && (err == nil || timedOut) {
			e.health.record(time.Now(), err == nil, 0)
		}
		if err == nil {
			if g:=t.groups[n];g!=nil&&g.Mode=="failover"{
    if old:=g.selected.Load();old==nil||*old!=name{chosen:=name;g.selected.Store(&chosen)}
   }
   return &countedExit{Conn: c, e: e}, nil
		}
	}
	return nil, noRoute
}

type countedExit struct {
	net.Conn
	e *routeExit
}

func (c *countedExit) CloseWrite() error {
	if w, ok := c.Conn.(closeWriter); ok {
		return w.CloseWrite()
	}
	return nil
}
func (c *countedExit) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b)
	c.e.received.Add(uint64(n))
	return n, err
}
func (c *countedExit) Write(b []byte) (int, error) {
	n, err := c.Conn.Write(b)
	c.e.sent.Add(uint64(n))
	return n, err
}
