package forwardproxy

import (
	"context"
	"encoding/base64"
	"net"
	"net/netip"
	"os"
	"sync"
	"time"

	"github.com/miekg/dns"
	"github.com/sagernet/cronet-go"
	"github.com/sagernet/sing/common/logger"
	M "github.com/sagernet/sing/common/metadata"
	"github.com/sagernet/sing/common/uot"
)

// The engine may open additional TCP sockets. Every socket must use the
// exact peer approved by the outer resolver and ACL, even on reconnect.
type pinnedDialer struct {
	peer netip.AddrPort
	dial *net.Dialer
}

func (d pinnedDialer) DialContext(ctx context.Context, network string, dst M.Socksaddr) (net.Conn, error) {
	if network != "tcp" || dst.Fqdn != "" || dst.Addr.Unmap() != d.peer.Addr() || dst.Port != d.peer.Port() {
		return nil, noRoute
	}
	return d.dial.DialContext(ctx, "tcp", d.peer.String())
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
		return nil, err
	}
	client, err := cronet.NewNaiveClient(cronet.NaiveClientOptions{
		ServerAddress: M.ParseSocksaddr(peer.String()),
		ServerName:    host,
		Username:      e.Username,
		Password:      e.Secret,
		Dialer:        pinnedDialer{peer, d},
		// Cronet synthesizes the SNI name's answer from ServerAddress.
		// No other name should trigger an independent DNS lookup.
		DNSResolver: func(_ context.Context, q *dns.Msg) *dns.Msg {
			return new(dns.Msg).SetRcode(q, dns.RcodeRefused)
		},
		TrustedRootCertificates: roots,
	})
	if err != nil {
		return nil, err
	}
	if err := client.Start(); err != nil {
		return nil, err
	}
	return client, nil
}

// One HTTP/2 pool per exit and validated IP. A reload retains unchanged
// exits. Retired engines drain existing streams before releasing native state.
type naivePool struct {
	mu      sync.Mutex
	clients map[netip.AddrPort]*naiveEngine
	retired bool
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
				err = noRoute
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
