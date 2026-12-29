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
	if network != "tcp" || dst.Fqdn != "" || (dst.Addr.Unmap() != d.peer.Addr() && dst.Addr.Unmap() != d.resolverPeer().Addr()) || dst.Port != d.peer.Port() {
		return nil, noRoute
	}
	family := "tcp4"
	if d.peer.Addr().Is6() {
		family = "tcp6"
	}
	return d.dial.DialContext(ctx, family, d.peer.String())
}

func (pinnedDialer) ListenPacket(context.Context, M.Socksaddr) (net.PacketConn, error) {
	return nil, noRoute
}

func (e *routeExit) startNaive(peer netip.AddrPort, host, roots string) (*cronet.NaiveClient, error) {
	d := &net.Dialer{}
	if e.TFO {
		d = fastOpenDialer()
	}
	d.Timeout = 8 * time.Second
	if err := e.source.bind(d, "tcp", peer.String()); err != nil {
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
	socket := pinnedDialer{peer, d}
	resolverPeer := peer
	if net.ParseIP(host) == nil {
		resolverPeer = socket.resolverPeer()
	}
	client, err := cronet.NewNaiveClient(cronet.NaiveClientOptions{
		ServerAddress: M.ParseSocksaddr(resolverPeer.String()),
		ServerName:    host,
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

// One HTTP/2 pool per exit and validated IP. A reload retains unchanged
// exits. Retired engines drain existing streams before releasing native state.
type naivePool struct {
	mu      sync.Mutex
	clients map[netip.AddrPort]*naiveEngine
	retired bool
	lastLog time.Time
}

type naiveEngine struct {
	client *cronet.NaiveClient
	refs   int
	idle   *time.Timer
}

func (e *routeExit) acquireNaive(peer netip.AddrPort, host string) (*naiveEngine, error) {
	p := &e.naive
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
		client, err := e.startNaive(peer, host, "")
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
	engine, err := e.acquireNaive(peer, host)
	if err != nil {
		return nil, err
	}
	release := func() { e.naive.release(peer, engine) }
	var conn net.Conn
	if e.DisablePadding {
		// The high-level Naive dialer always frames the first eight writes.
		// Use its same Chromium engine for an unframed CONNECT instead.
		raw := engine.client.Engine().StreamEngine().CreateConn(ctx, logger.NOP(), true, false)
		headers := map[string]string{
			"-connect-authority":  authority,
			"proxy-authorization": "Basic " + base64.StdEncoding.EncodeToString([]byte(e.Username+":"+e.Secret)),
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
	if network == "udp" {
		return e.openUOT(ctx, stream, target)
	}
	return stream, nil
}
