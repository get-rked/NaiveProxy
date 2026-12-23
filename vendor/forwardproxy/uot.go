package forwardproxy

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/sagernet/sing/common/uot"
)

// Keep Naive padding, authentication and traffic accounting on the existing CONNECT stream.
type udpStream struct{ net.Conn }

func (s udpStream) CloseWrite() error { return s.Close() }

func (h Handler) connectTarget(ctx context.Context, address string) (net.Conn, error) {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		host = address
	}
	if !strings.EqualFold(strings.TrimSuffix(host, "."), uot.MagicAddress) {
		return h.dialContextCheckACL(ctx, "tcp", address)
	}
	user, _ := ctx.Value(routeUser{}).(string)
	if !h.UOT || user == "" || !h.HardenedACL || h.upstream != nil || ctx.Value(directHealthKey{}) == true {
		return nil, noRoute
	}
	a, b := net.Pipe()
	go h.serveUOT(ctx, b)
	return udpStream{a}, nil
}

func (h Handler) serveUOT(ctx context.Context, c net.Conn) {
	defer c.Close()
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	refresh := func() { c.SetDeadline(time.Now().Add(2 * time.Minute)) }
	refresh()
	req, err := uot.ReadRequest(c)
	if err != nil {
		return
	}
	replies := uot.NewConn(c, *req)
	var write sync.Mutex
	// Each connected socket accepts replies only from its ACL-checked destination.
	peers := make(map[string]net.Conn)
	defer func() {
		for _, p := range peers {
			p.Close()
		}
	}()
	relay := func(p net.Conn) {
		buf := make([]byte, 65535)
		for {
			n, err := p.Read(buf)
			if err != nil {
				c.Close()
				return
			}
			write.Lock()
			_, err = replies.WriteTo(buf[:n], p.RemoteAddr())
			write.Unlock()
			if err != nil {
				c.Close()
				return
			}
			refresh()
		}
	}
	buf := make([]byte, 65535)
	for {
		dest := req.Destination
		if !req.IsConnect {
			dest, err = uot.AddrParser.ReadAddrPort(c)
			if err != nil {
				return
			}
		}
		var size uint16
		if binary.Read(c, binary.BigEndian, &size) != nil {
			return
		}
		if _, err = io.ReadFull(c, buf[:size]); err != nil {
			return
		}
		if !dest.IsValid() || dest.Port == 0 {
			return
		}
		key := dest.String()
		p := peers[key]
		if p == nil {
			if len(peers) >= 16 {
				return
			}
			attempt, cancel := context.WithTimeout(ctx, 10*time.Second)
			p, err = h.dialContextCheckACL(attempt, "udp", key)
			cancel()
			if err != nil {
				if req.IsConnect {
					return
				}
				continue
			}
			peers[key] = p
			go relay(p)
		}
		p.SetWriteDeadline(time.Now().Add(10 * time.Second))
		if _, err = p.Write(buf[:size]); err != nil {
			return
		}
		refresh()
	}
}
