package forwardproxy

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/caddyserver/caddy/v2/modules/caddyhttp"
)

const (
	uotMagicAddressV1 = "sp.udp-over-tcp.arpa"
	uotMagicAddressV2 = "sp.v2.udp-over-tcp.arpa"
	uotMaxPacketSize  = 65507
	uotIdleTimeout    = 5 * time.Minute
	uotMaxFlows       = 64
)

// serveUoTV1 handles legacy UDP-over-TCP v1 streams. Each datagram carries
// its own destination using the v1 address encoding; this is also used by
// Shadowrocket, which does not support UoT v2.
func (h *Handler) serveUoTV1(w http.ResponseWriter, r *http.Request, username string) error {
	if r.ProtoMajor != 2 && r.ProtoMajor != 3 {
		return caddyhttp.Error(http.StatusHTTPVersionNotSupported, errors.New("UDP-over-TCP requires HTTP/2 or HTTP/3"))
	}
	if r.Body == nil {
		return caddyhttp.Error(http.StatusBadRequest, errors.New("missing UDP-over-TCP stream body"))
	}

	body, output, err := preparePaddingStream(w, r)
	if err != nil {
		return fmt.Errorf("prepare UDP-over-TCP v1 padding: %w", err)
	}
	w.WriteHeader(http.StatusOK)
	if err := http.NewResponseController(w).Flush(); err != nil {
		return fmt.Errorf("flush UDP-over-TCP v1 CONNECT response: %w", err)
	}
	defer body.Close()

	uploaded := &atomic.Int64{}
	downloaded := &atomic.Int64{}
	quota := h.quotas[username]
	quotaUserID := ""
	if quota != nil {
		quotaUserID = quota.userID
	}
	stopReporter := startTrafficReporter(h.TrafficLogPath, username, quotaUserID, uploaded, downloaded, h.logger)
	defer stopReporter()

	return h.serveUoTPacketMode(r.Context(), bufio.NewReader(body), output, quota, uploaded, downloaded)
}

// serveUoT handles version 2 UDP-over-TCP streams carried inside an
// authenticated NaiveProxy CONNECT request. The CONNECT itself is protected
// by the regular proxy credentials; each UDP destination is independently
// checked against the proxy ACL before a socket is opened.
func (h *Handler) serveUoT(w http.ResponseWriter, r *http.Request, username string) error {
	if r.ProtoMajor != 2 && r.ProtoMajor != 3 {
		return caddyhttp.Error(http.StatusHTTPVersionNotSupported, errors.New("UDP-over-TCP requires HTTP/2 or HTTP/3"))
	}
	if r.Body == nil {
		return caddyhttp.Error(http.StatusBadRequest, errors.New("missing UDP-over-TCP stream body"))
	}

	body, output, err := preparePaddingStream(w, r)
	if err != nil {
		return fmt.Errorf("prepare UDP-over-TCP padding: %w", err)
	}
	w.WriteHeader(http.StatusOK)
	if err := http.NewResponseController(w).Flush(); err != nil {
		return fmt.Errorf("flush UDP-over-TCP CONNECT response: %w", err)
	}
	defer body.Close()

	reader := bufio.NewReader(body)
	mode, err := reader.ReadByte()
	if err != nil {
		return fmt.Errorf("read UDP-over-TCP request mode: %w", err)
	}
	if mode > 1 {
		return fmt.Errorf("invalid UDP-over-TCP request mode %d", mode)
	}
	host, port, err := readUoTAddressV2(reader)
	if err != nil {
		return fmt.Errorf("read UDP-over-TCP destination: %w", err)
	}

	uploaded := &atomic.Int64{}
	downloaded := &atomic.Int64{}
	quota := h.quotas[username]
	quotaUserID := ""
	if quota != nil {
		quotaUserID = quota.userID
	}
	stopReporter := startTrafficReporter(h.TrafficLogPath, username, quotaUserID, uploaded, downloaded, h.logger)
	defer stopReporter()

	if mode == 1 {
		return h.serveUoTConnected(r.Context(), reader, output, host, port, quota, uploaded, downloaded)
	}
	return h.serveUoTPacketMode(r.Context(), reader, output, quota, uploaded, downloaded)
}

func (h *Handler) resolveUoTTarget(ctx context.Context, host string, port uint16) (*net.UDPConn, error) {
	host = strings.TrimSuffix(strings.TrimSpace(host), ".")
	if host == "" || port == 0 {
		return nil, errors.New("invalid UDP destination")
	}
	for _, rule := range h.aclRules {
		if _, ok := rule.(*aclDomainRule); ok {
			switch rule.tryMatch(nil, host) {
			case aclDecisionDeny:
				return nil, fmt.Errorf("UDP destination host %q is denied by ACL", host)
			}
		}
	}
	ips, err := net.DefaultResolver.LookupIP(ctx, "ip", host)
	if err != nil {
		return nil, fmt.Errorf("resolve UDP destination %q: %w", host, err)
	}
	for _, ip := range ips {
		if !h.hostIsAllowed(host, ip) {
			continue
		}
		addr := &net.UDPAddr{IP: ip, Port: int(port)}
		conn, dialErr := net.DialUDP("udp", nil, addr)
		if dialErr == nil {
			return conn, nil
		}
	}
	return nil, fmt.Errorf("no allowed UDP destination addresses for %q", host)
}

func (h *Handler) serveUoTConnected(ctx context.Context, reader *bufio.Reader, w io.Writer, host string, port uint16, quota *userQuota, uploaded, downloaded *atomic.Int64) error {
	udpConn, err := h.resolveUoTTarget(ctx, host, port)
	if err != nil {
		return err
	}
	defer udpConn.Close()

	stopContext := context.AfterFunc(ctx, func() { _ = udpConn.Close() })
	defer stopContext()

	readErr := make(chan error, 1)
	go func() {
		defer udpConn.Close()
		for {
			var length uint16
			if err := binary.Read(reader, binary.BigEndian, &length); err != nil {
				readErr <- err
				return
			}
			if length > uotMaxPacketSize {
				readErr <- fmt.Errorf("UDP-over-TCP packet too large: %d", length)
				return
			}
			packet := make([]byte, int(length))
			if _, err := io.ReadFull(reader, packet); err != nil {
				readErr <- err
				return
			}
			reserved, tracked := quota.Reserve(int64(len(packet)))
			if reserved == 0 && len(packet) > 0 {
				readErr <- ErrTrafficQuotaExceeded
				return
			}
			if int64(len(packet)) > reserved {
				packet = packet[:reserved]
			}
			_ = udpConn.SetReadDeadline(time.Now().Add(uotIdleTimeout))
			n, writeErr := udpConn.Write(packet)
			quota.Refund(reserved, int64(n), tracked)
			if n > 0 {
				uploaded.Add(int64(n))
			}
			if writeErr != nil {
				readErr <- writeErr
				return
			}
			if quota.Exceeded() {
				readErr <- ErrTrafficQuotaExceeded
				return
			}
		}
	}()

	packet := make([]byte, uotMaxPacketSize)
	for {
		_ = udpConn.SetReadDeadline(time.Now().Add(uotIdleTimeout))
		n, readErrUDP := udpConn.Read(packet)
		if n > 0 {
			reserved, tracked := quota.Reserve(int64(n))
			if reserved == 0 {
				return ErrTrafficQuotaExceeded
			}
			payload := packet[:n]
			if int64(len(payload)) > reserved {
				payload = payload[:reserved]
			}
			var frame [2]byte
			binary.BigEndian.PutUint16(frame[:], uint16(len(payload)))
			if _, err := writeFull(w, frame[:]); err != nil {
				quota.Refund(reserved, 0, tracked)
				return err
			}
			written, err := writeFull(w, payload)
			quota.Refund(reserved, int64(written), tracked)
			if written > 0 {
				downloaded.Add(int64(written))
			}
			if err != nil {
				return err
			}
			if flusher, ok := w.(http.Flusher); ok {
				flusher.Flush()
			}
			if quota.Exceeded() {
				return ErrTrafficQuotaExceeded
			}
		}
		if readErrUDP != nil {
			if ctx.Err() != nil {
				return nil
			}
			select {
			case streamErr := <-readErr:
				if errors.Is(streamErr, io.EOF) || errors.Is(streamErr, context.Canceled) {
					return nil
				}
				return streamErr
			default:
				if ne, ok := readErrUDP.(net.Error); ok && ne.Timeout() {
					return nil
				}
				return readErrUDP
			}
		}
	}
}

func (h *Handler) serveUoTPacketMode(ctx context.Context, reader *bufio.Reader, w io.Writer, quota *userQuota, uploaded, downloaded *atomic.Int64) error {
	type packetFlow struct {
		conn *net.UDPConn
		host string
		port uint16
	}
	var flowsMu sync.Mutex
	var writeMu sync.Mutex
	var flowsWG sync.WaitGroup
	flows := make(map[string]*packetFlow)
	flowErrors := make(chan error, 1)

	closeFlows := func() {
		flowsMu.Lock()
		defer flowsMu.Unlock()
		for key, flow := range flows {
			_ = flow.conn.Close()
			delete(flows, key)
		}
	}
	stopClose := context.AfterFunc(ctx, closeFlows)
	defer func() {
		stopClose()
		closeFlows()
		flowsWG.Wait()
	}()

	sendResponse := func(flow *packetFlow, payload []byte) error {
		reserved, tracked := quota.Reserve(int64(len(payload)))
		if reserved == 0 {
			return ErrTrafficQuotaExceeded
		}
		if int64(len(payload)) > reserved {
			payload = payload[:reserved]
		}
		responseHost, responsePort, err := uotResponseAddress(flow.conn)
		if err != nil {
			quota.Refund(reserved, 0, tracked)
			return fmt.Errorf("determine UDP response source: %w", err)
		}
		frame, err := appendUoTAddressV1(nil, responseHost, responsePort)
		if err != nil {
			quota.Refund(reserved, 0, tracked)
			return err
		}
		var size [2]byte
		binary.BigEndian.PutUint16(size[:], uint16(len(payload)))
		frame = append(frame, size[:]...)
		frame = append(frame, payload...)

		writeMu.Lock()
		written, writeErr := writeFull(w, frame)
		if flusher, ok := w.(http.Flusher); ok && writeErr == nil {
			flusher.Flush()
		}
		writeMu.Unlock()

		payloadWritten := max(0, written-len(frame)+len(payload))
		quota.Refund(reserved, int64(payloadWritten), tracked)
		if payloadWritten > 0 {
			downloaded.Add(int64(payloadWritten))
		}
		if writeErr != nil {
			return writeErr
		}
		if quota.Exceeded() {
			return ErrTrafficQuotaExceeded
		}
		return nil
	}

	startFlow := func(flow *packetFlow, key string) {
		flowsWG.Add(1)
		go func() {
			defer flowsWG.Done()
			response := make([]byte, uotMaxPacketSize)
			for {
				_ = flow.conn.SetReadDeadline(time.Now().Add(uotIdleTimeout))
				n, readErr := flow.conn.Read(response)
				if n > 0 {
					if err := sendResponse(flow, response[:n]); err != nil {
						select {
						case flowErrors <- err:
						default:
						}
						break
					}
				}
				if readErr != nil {
					if ctx.Err() == nil {
						if ne, ok := readErr.(net.Error); !ok || !ne.Timeout() {
							select {
							case flowErrors <- readErr:
							default:
							}
						}
					}
					break
				}
			}
			_ = flow.conn.Close()
			flowsMu.Lock()
			if flows[key] == flow {
				delete(flows, key)
			}
			flowsMu.Unlock()
		}()
	}

	for {
		select {
		case err := <-flowErrors:
			return err
		default:
		}

		host, port, err := readUoTAddressV1(reader)
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return fmt.Errorf("read UDP-over-TCP packet destination: %w", err)
		}
		var length uint16
		if err := binary.Read(reader, binary.BigEndian, &length); err != nil {
			return fmt.Errorf("read UDP-over-TCP packet length: %w", err)
		}
		if length > uotMaxPacketSize {
			return fmt.Errorf("UDP-over-TCP packet too large: %d", length)
		}
		packet := make([]byte, int(length))
		if _, err := io.ReadFull(reader, packet); err != nil {
			return fmt.Errorf("read UDP-over-TCP packet: %w", err)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}

		key := net.JoinHostPort(strings.ToLower(host), strconv.Itoa(int(port)))
		flowsMu.Lock()
		flow := flows[key]
		if flow == nil {
			if len(flows) >= uotMaxFlows {
				flowsMu.Unlock()
				return fmt.Errorf("too many active UDP-over-TCP destinations (limit %d)", uotMaxFlows)
			}
			conn, dialErr := h.resolveUoTTarget(ctx, host, port)
			if dialErr != nil {
				flowsMu.Unlock()
				return dialErr
			}
			flow = &packetFlow{conn: conn, host: host, port: port}
			flows[key] = flow
			startFlow(flow, key)
		}
		flowsMu.Unlock()

		reserved, tracked := quota.Reserve(int64(len(packet)))
		if reserved == 0 && len(packet) > 0 {
			return ErrTrafficQuotaExceeded
		}
		if int64(len(packet)) > reserved {
			packet = packet[:reserved]
		}
		_ = flow.conn.SetReadDeadline(time.Now().Add(uotIdleTimeout))
		n, writeErr := flow.conn.Write(packet)
		quota.Refund(reserved, int64(n), tracked)
		if n > 0 {
			uploaded.Add(int64(n))
		}
		if writeErr != nil {
			_ = flow.conn.Close()
			flowsMu.Lock()
			if flows[key] == flow {
				delete(flows, key)
			}
			flowsMu.Unlock()
			return writeErr
		}
		if quota.Exceeded() {
			return ErrTrafficQuotaExceeded
		}
	}
}

// uotResponseAddress returns the actual numeric source endpoint of a UDP reply.
 // UoT v1 responses must identify the packet's source address, not the original
 // hostname supplied by the client. The reference packet-connection model does
 // this by serializing the address returned by ReadFrom.
func uotResponseAddress(conn *net.UDPConn) (string, uint16, error) {
	addr, ok := conn.RemoteAddr().(*net.UDPAddr)
	if !ok || addr == nil || addr.IP == nil || addr.Port < 1 || addr.Port > 65535 {
		return "", 0, errors.New("invalid connected UDP remote address")
	}
	return addr.IP.String(), uint16(addr.Port), nil
}

// readUoTAddressV2 parses the request destination from the UoT v2
// CONNECT preamble. Unlike the v1 packet framing, v2 uses SOCKS5 ATYP values.
func readUoTAddressV2(reader io.Reader) (string, uint16, error) {
	var atyp [1]byte
	if _, err := io.ReadFull(reader, atyp[:]); err != nil {
		return "", 0, err
	}
	var host string
	switch atyp[0] {
	case 0x01: // IPv4
		var raw [4]byte
		if _, err := io.ReadFull(reader, raw[:]); err != nil {
			return "", 0, err
		}
		host = net.IP(raw[:]).String()
	case 0x04: // IPv6
		var raw [16]byte
		if _, err := io.ReadFull(reader, raw[:]); err != nil {
			return "", 0, err
		}
		host = net.IP(raw[:]).String()
	case 0x03: // domain
		var size [1]byte
		if _, err := io.ReadFull(reader, size[:]); err != nil {
			return "", 0, err
		}
		if size[0] == 0 {
			return "", 0, errors.New("empty UDP destination hostname")
		}
		raw := make([]byte, int(size[0]))
		if _, err := io.ReadFull(reader, raw); err != nil {
			return "", 0, err
		}
		host = string(raw)
	default:
		return "", 0, fmt.Errorf("unsupported UDP-over-TCP v2 SOCKS address type %d", atyp[0])
	}
	var rawPort [2]byte
	if _, err := io.ReadFull(reader, rawPort[:]); err != nil {
		return "", 0, err
	}
	return host, binary.BigEndian.Uint16(rawPort[:]), nil
}

func readUoTAddressV1(reader io.Reader) (string, uint16, error) {
	var atyp [1]byte
	if _, err := io.ReadFull(reader, atyp[:]); err != nil {
		return "", 0, err
	}
	var host string
	switch atyp[0] {
	case 0:
		var raw [4]byte
		if _, err := io.ReadFull(reader, raw[:]); err != nil { return "", 0, err }
		host = net.IP(raw[:]).String()
	case 1:
		var raw [16]byte
		if _, err := io.ReadFull(reader, raw[:]); err != nil { return "", 0, err }
		host = net.IP(raw[:]).String()
	case 2:
		var size [1]byte
		if _, err := io.ReadFull(reader, size[:]); err != nil { return "", 0, err }
		if size[0] == 0 { return "", 0, errors.New("empty UDP destination hostname") }
		raw := make([]byte, int(size[0]))
		if _, err := io.ReadFull(reader, raw); err != nil { return "", 0, err }
		host = string(raw)
	default:
		return "", 0, fmt.Errorf("unsupported UDP-over-TCP address type %d", atyp[0])
	}
	var rawPort [2]byte
	if _, err := io.ReadFull(reader, rawPort[:]); err != nil { return "", 0, err }
	return host, binary.BigEndian.Uint16(rawPort[:]), nil
}

// appendUoTAddressV1 writes the address format used by UoT v1 and the
// non-CONNECT packet framing of UoT v2.
func appendUoTAddressV1(dst []byte, host string, port uint16) ([]byte, error) {
	ip := net.ParseIP(host)
	if ip4 := ip.To4(); ip4 != nil {
		dst = append(dst, 0)
		dst = append(dst, ip4...)
	} else if ip != nil {
		dst = append(dst, 1)
		dst = append(dst, ip.To16()...)
	} else {
		if len(host) == 0 || len(host) > 255 {
			return nil, errors.New("invalid UDP destination hostname")
		}
		dst = append(dst, 2, byte(len(host)))
		dst = append(dst, host...)
	}
	var rawPort [2]byte
	binary.BigEndian.PutUint16(rawPort[:], port)
	return append(dst, rawPort[:]...), nil
}

