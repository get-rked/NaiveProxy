package forwardproxy

import (
	"context"
	"io"
	"net"
	"net/netip"
	"time"

	M "github.com/sagernet/sing/common/metadata"
	"github.com/sagernet/sing/common/uot"
)

// The first hop already applied ACL and pinned the destination. Each connected
// UoT stream carries one destination, even for a multi-target inbound stream.
func (e *routeExit) openUOT(ctx context.Context, transport net.Conn, target string) (net.Conn, error) {
	dst, err := netip.ParseAddrPort(target)
	if err != nil || dst.Port() == 0 || dst.Addr().Zone() != "" || e.Type != "naive" || e.UOT != uot.Version {
		transport.Close()
		return nil, noRoute
	}
	stream, err := e.openConnect(ctx, transport, uot.MagicAddress+":0")
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { stream.Close() })
	packets, err := (&uot.Client{Version: uot.Version}).DialConn(stream, true, M.ParseSocksaddr(target))
	if !stop() {
		return nil, ctx.Err()
	}
	if err != nil {
		stream.Close()
		return nil, err
	}
	return &cascadeUDP{Conn: packets, peer: dst}, nil
}

type cascadeUDP struct {
	net.Conn
	peer netip.AddrPort
}

// Return the original remote address to the inbound packet encoder, never
// the TLS endpoint of the second proxy.
func (c *cascadeUDP) RemoteAddr() net.Addr { return net.UDPAddrFromAddrPort(c.peer) }
func (c *cascadeUDP) Write(p []byte) (int, error) {
	if len(p) > 65535 {
		return 0, io.ErrShortBuffer
	}
	// HTTP/2 writes go through a pipe. Bound a stalled writer as well as the socket.
	timer := time.AfterFunc(10*time.Second, func() { c.Close() })
	defer timer.Stop()
	defer c.Conn.SetWriteDeadline(time.Time{})
	_, err := c.Conn.Write(p)
	if err != nil {
		return 0, err
	}
	// sing may include the two-byte frame length in its return value.
	return len(p), nil
}
