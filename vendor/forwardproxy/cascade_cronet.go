package forwardproxy

import (
	"context"
	"encoding/base64"
	"errors"
	"log"
	"net"
	"net/netip"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/miekg/dns"
	"github.com/sagernet/cronet-go"
	"github.com/sagernet/sing/common/logger"
	M "github.com/sagernet/sing/common/metadata"
	"github.com/sagernet/sing/common/uot"
)

type cascadeFailure struct {
	code string
	err  error
}

func (f *cascadeFailure) Error() string { return f.code }
func (f *cascadeFailure) Unwrap() error { return f.err }

func cascadeErrorCode(err error) string {
	var failure *cascadeFailure
	var native cronet.NetError
	switch {
	case errors.As(err, &failure):
		return failure.code
	case errors.As(err, &native):
		return "cronet_" + native.Name()
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case err.Error() == "unexpected response status: 407":
		return "cronet_auth"
	case strings.HasPrefix(err.Error(), "unexpected response status: "):
		return "cronet_connect"
	default:
		return "cronet_stream"
	}
}

// The engine may open additional TCP sockets. Every socket must use the
// exact peer approved by the outer resolver and ACL, even on reconnect.
type pinnedDialer struct {
	peer netip.AddrPort
	dial *net.Dialer
	quic bool
}

// Chromium may suppress AAAA queries based on its own reachability probe.
// For a DNS name pinned to IPv6, hand its private resolver a synthetic A
// record. Only this engine's socket callback sees it. The OS always connects
// to the ACL-approved IPv6 peer, and TLS still uses the original DNS name.
func (d pinnedDialer) resolverPeer() netip.AddrPort {
	if d.peer.Addr().Is6() {
		return netip.AddrPortFrom(netip.MustParseAddr("192.0.2.1"), d.peer.Port())
	}
	return d.peer
}

func (d pinnedDialer) DialContext(ctx context.Context, network string, dst M.Socksaddr) (net.Conn, error) {
	want := "tcp"
	if d.quic {
		want = "udp"
	}
	if network != want || dst.Fqdn != "" || (dst.Addr.Unmap() != d.peer.Addr() && dst.Addr.Unmap() != d.resolverPeer().Addr()) || dst.Port != d.peer.Port() {
		return nil, noRoute
	}
	family := want + "4"
	if d.peer.Addr().Is6() {
		family = want + "6"
	}
	return d.dial.DialContext(ctx, family, d.peer.String())
}

func (pinnedDialer) ListenPacket(context.Context, M.Socksaddr) (net.PacketConn, error) {
	return nil, noRoute
}

func (e *routeExit) startNaive(peer netip.AddrPort, host, roots string, quic bool) (*cronet.NaiveClient, error) {
	d := &net.Dialer{}
	network := "tcp"
	if quic {
		network = "udp"
	} else if e.TFO {
		d = fastOpenDialer()
	}
	d.Timeout = 8 * time.Second
	if err := e.source.bind(d, network, peer.String()); err != nil {
		return nil, err
	}
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	// Never search the working directory or the system for an arbitrary ABI.
	if err := cronet.LoadLibrary(exe + ".cronet.so"); err != nil {
		return nil, &cascadeFailure{"cronet_library", err}
	}
	// Supply the same system trust store used by Ubuntu's HTTPS clients.
	if roots == "" {
		pem, readErr := os.ReadFile("/etc/ssl/certs/ca-certificates.crt")
		if readErr != nil || len(pem) == 0 {
			return nil, &cascadeFailure{"cronet_ca", readErr}
		}
		roots = string(pem)
	}
	socket := pinnedDialer{peer: peer, dial: d, quic: quic}
	resolverPeer := peer
	if net.ParseIP(host) == nil {
		resolverPeer = socket.resolverPeer()
	}
	client, err := cronet.NewNaiveClient(cronet.NaiveClientOptions{
		ServerAddress: M.ParseSocksaddr(resolverPeer.String()),
		ServerName:    host,
		QUIC:          quic,
		Username:      e.Username,
		Password:      e.Secret,
		Dialer:        socket,
		// Cronet synthesizes the SNI name's answer from ServerAddress.
		// No other name should trigger an independent DNS lookup.
		DNSResolver: func(_ context.Context, q *dns.Msg) *dns.Msg {
			return new(dns.Msg).SetRcode(q, dns.RcodeRefused)
		},
		TrustedRootCertificates: roots,
	})
	if err != nil {
		return nil, &cascadeFailure{"cronet_init", err}
	}
	if err := client.Start(); err != nil {
		return nil, &cascadeFailure{"cronet_init", err}
	}
	return client, nil
}

// Independent HTTP/2 and HTTP/3 pools per exit. A reload retains unchanged
// exits. Retired engines drain existing streams before releasing native state.
type naivePool struct {
	mu      sync.Mutex
	clients map[netip.AddrPort]*naiveEngine
	retired bool
	lastLog time.Time
}

type naiveEngine struct {
	retryAfter atomic.Int64
	client     *cronet.NaiveClient
	refs       int
	idle       *time.Timer
}

func (p *naivePool) acquireNaive(e *routeExit, peer netip.AddrPort, host string, quic bool) (*naiveEngine, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.retired {
		return nil, noRoute
	}
	if p.clients == nil {
		p.clients = make(map[netip.AddrPort]*naiveEngine)
	}
	engine := p.clients[peer]
	if engine == nil {
		// Bound native resources even if the peer rotates DNS continuously.
		if len(p.clients) >= 4 {
			for ip, old := range p.clients {
				if old.refs == 0 {
					p.remove(ip, old)
					break
				}
			}
			if len(p.clients) >= 4 {
				return nil, noRoute
			}
		}
		client, err := e.startNaive(peer, host, "", quic)
		if err != nil {
			return nil, err
		}
		engine = &naiveEngine{client: client}
		p.clients[peer] = engine
	}
	if engine.idle != nil {
		engine.idle.Stop()
		engine.idle = nil
	}
	engine.refs++
	return engine, nil
}

// Caller holds p.mu. Engine shutdown can wait on Chromium callbacks.
func (p *naivePool) remove(peer netip.AddrPort, engine *naiveEngine) {
	delete(p.clients, peer)
	if engine.idle != nil {
		engine.idle.Stop()
	}
	go engine.client.Close()
}

func (p *naivePool) release(peer netip.AddrPort, engine *naiveEngine) {
	p.mu.Lock()
	defer p.mu.Unlock()
	engine.refs--
	if engine.refs != 0 {
		return
	}
	if p.retired {
		p.remove(peer, engine)
		return
	}
	var timer *time.Timer
	timer = time.AfterFunc(2*time.Minute, func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.clients[peer] == engine && engine.idle == timer && engine.refs == 0 {
			p.remove(peer, engine)
		}
	})
	engine.idle = timer
}

func (p *naivePool) report(code string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if time.Since(p.lastLog) >= 30*time.Second {
		p.lastLog = time.Now()
		log.Printf("naive cascade failed: %s", code)
	}
}

func (p *naivePool) retire() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.retired = true
	for peer, engine := range p.clients {
		if engine.refs == 0 {
			p.remove(peer, engine)
		}
	}
}

type naiveStream struct {
	net.Conn
	peer    netip.AddrPort
	once    sync.Once
	release func()
}

func (s *naiveStream) RemoteAddr() net.Addr { return net.TCPAddrFromAddrPort(s.peer) }

func (s *naiveStream) Close() error {
	var err error
	s.once.Do(func() {
		err = s.Conn.Close()
		s.release()
	})
	return err
}

func (e *routeExit) connectNaive(ctx context.Context, addr, host, network, target string) (net.Conn, error) {
	peer, err := netip.ParseAddrPort(addr)
	dst, dstErr := netip.ParseAddrPort(target)
	if err != nil || peer.Addr().Zone() != "" || dstErr != nil || dst.Port() == 0 || dst.Addr().Zone() != "" ||
		e.Type != "naive" || (network != "tcp" && !(network == "udp" && e.UOT == uot.Version)) {
		return nil, noRoute
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	authority := target
	if network == "udp" {
		authority = uot.MagicAddress + ":0"
	}
	// Retry only before handing out a CONNECT stream. Never replay payloads
	// or a UoT request, and keep both transports pinned to this same peer.
	var stream net.Conn
	var used uint32
	switch e.Transport {
	case "", "h2":
		used = 2
		stream, err = e.openNaiveStream(ctx, peer, host, authority, false)
	case "h3":
		used = 3
		stream, err = e.openNaiveStream(ctx, peer, host, authority, true)
	case "auto":
		budget := 2 * time.Second
		if end, ok := ctx.Deadline(); ok {
			budget = min(budget, time.Until(end)/2)
		}
		attempt, cancel := context.WithTimeout(ctx, budget)
		used = 3
		stream, err = e.openNaiveStream(attempt, peer, host, authority, true)
		cancel()
		if err != nil && ctx.Err() == nil && allowH2Retry(err) {
			used = 2
			stream, err = e.openNaiveStream(ctx, peer, host, authority, false)
		}
	default:
		return nil, noRoute
	}
	if err != nil {
		return nil, err
	}
	if network == "udp" {
		stream, err = e.openUOT(ctx, stream, target)
		if err != nil {
			return nil, err
		}
	}
	e.lastTransport.Store(used)
	return stream, nil
}

var errQUICCooldown = errors.New("QUIC temporarily unavailable")

func allowH2Retry(err error) bool {
	if errors.Is(err, errQUICCooldown) || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	// CONNECT rejections, certificate failures and policy errors are final.
	var native cronet.NetError
	if !errors.As(err, &native) {
		return false
	}
	switch native.Name() {
	case "ERR_QUIC_PROTOCOL_ERROR", "ERR_QUIC_HANDSHAKE_FAILED", "ERR_QUIC_GOAWAY_REQUEST_CAN_BE_RETRIED",
		"ERR_TIMED_OUT", "ERR_CONNECTION_TIMED_OUT", "ERR_CONNECTION_REFUSED", "ERR_CONNECTION_CLOSED",
		"ERR_CONNECTION_RESET", "ERR_CONNECTION_FAILED", "ERR_ADDRESS_UNREACHABLE", "ERR_INTERNET_DISCONNECTED",
		"ERR_NETWORK_CHANGED", "ERR_NETWORK_UNREACHABLE", "ERR_SOCKET_NOT_CONNECTED", "ERR_FAILED":
		return true
	}
	return false
}

func (e *routeExit) openNaiveStream(ctx context.Context, peer netip.AddrPort, host, authority string, quic bool) (net.Conn, error) {
	pool := &e.naive
	if quic {
		pool = &e.quic
	}
	engine, err := pool.acquireNaive(e, peer, host, quic)
	if err != nil {
		return nil, err
	}
	release := func() { pool.release(peer, engine) }
	if quic && e.Transport == "auto" {
		// Avoid a fresh UDP timeout on every connection to a blocked peer.
		if engine.retryAfter.Load() > time.Now().UnixNano() {
			release()
			return nil, errQUICCooldown
		}
		defer func() {
			if err == nil {
				engine.retryAfter.Store(0)
			} else if allowH2Retry(err) {
				engine.retryAfter.Store(time.Now().Add(30 * time.Second).UnixNano())
			}
		}()
	}
	var conn net.Conn
	if e.DisablePadding {
		// The high-level Naive dialer always frames the first eight writes.
		// Use its same Chromium engine for an unframed CONNECT instead.
		raw := engine.client.Engine().StreamEngine().CreateConn(ctx, logger.NOP(), true, false)
		headers := map[string]string{
			"-connect-authority":  authority,
			"proxy-authorization": "Basic " + base64.StdEncoding.EncodeToString([]byte(e.Username+":"+e.Secret)),
		}
		if quic {
			headers["-force-quic"] = "true"
		}
		err = raw.Start("CONNECT", "https://"+e.Endpoint, headers, 0, false)
		if err == nil {
			var reply map[string]string
			reply, err = raw.WaitForHeadersContext(ctx)
			if err == nil && reply[":status"] != "200" {
				err = &cascadeFailure{"cronet_connect", noRoute}
				if reply[":status"] == "407" {
					err = &cascadeFailure{"cronet_auth", noRoute}
				}
			}
		}
		// Unlike DialContext this stream isn't tracked by NaiveClient.
		go func() {
			<-raw.Done()
			release()
		}()
		if err != nil {
			raw.Close()
			return nil, err
		}
		conn = raw
	} else {
		conn, err = engine.client.DialContext(ctx, "tcp", M.ParseSocksaddr(authority))
		if err != nil {
			release()
			return nil, err
		}
	}
	stream := &naiveStream{Conn: conn, peer: peer, release: release}
	if e.DisablePadding {
		stream.release = func() {}
	}
	return stream, nil
}
