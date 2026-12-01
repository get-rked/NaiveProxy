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
	"sync/atomic"
	"time"

	"github.com/caddyserver/caddy/v2/modules/caddyhttp"
)

const (
	uotMagicAddressV1 = "sp.udp-over-tcp.arpa"
	uotMagicAddressV2 = "sp.v2.udp-over-tcp.arpa"
	uotMaxPacketSize  = 65507
	uotIdleTimeout    = 5 * time.Minute
)

// serveUoTV1 handles legacy UDP-over-TCP v1 streams. Each datagram carries
// its own destination using the v1 address encoding; this is also used by
// Shadowrocket, which does not support UoT v2.
func flushUoTResponse(w io.Writer) error {
	if flusher, ok := w.(interface{ FlushError() error }); ok {
		return flusher.FlushError()
	}
	if flusher, ok := w.(http.Flusher); ok {
		flusher.Flush()
		return nil
	}
	if responseWriter, ok := w.(http.ResponseWriter); ok {
		return http.NewResponseController(responseWriter).Flush()
	}
	return http.ErrNotSupported
}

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

	return h.serveUoTPacketMode(r.Context(), bufio.NewReader(body), body, output, quota, uploaded, downloaded)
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
	return h.serveUoTPacketMode(r.Context(), reader, body, output, quota, uploaded, downloaded)
}

func (h *Handler) resolveUoTAddress(ctx context.Context, host string, port uint16) (*net.UDPAddr, error) {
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
		if h.hostIsAllowed(host, ip) {
			return &net.UDPAddr{IP: ip, Port: int(port)}, nil
		}
	}
	return nil, fmt.Errorf("no allowed UDP destination addresses for %q", host)
}

func (h *Handler) resolveUoTTarget(ctx context.Context, host string, port uint16) (*net.UDPConn, error) {
	addr, err := h.resolveUoTAddress(ctx, host, port)
	if err != nil {
		return nil, err
	}
	conn, err := net.DialUDP("udp", nil, addr)
	if err != nil {
		return nil, fmt.Errorf("dial UDP destination %q: %w", net.JoinHostPort(host, strconv.Itoa(int(port))), err)
	}
	return conn, nil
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
			if err := flushUoTResponse(w); err != nil {
				return fmt.Errorf("flush UoT response stream: %w", err)
			}
			h.logger.Info("UoT packet-mode: response frame flushed")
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

// serveUoTPacketMode uses one UDP socket for the entire UoT stream. This mirrors
// the reference PacketConn model: packets to different destinations share one
// stable local endpoint, and replies are addressed by their actual UDP source.
func (h *Handler) serveUoTPacketMode(ctx context.Context, reader *bufio.Reader, body io.ReadCloser, w io.Writer, quota *userQuota, uploaded, downloaded *atomic.Int64) error {
	udpConn, err := net.ListenUDP("udp", nil)
	if err != nil {
		return fmt.Errorf("open UDP socket for UoT stream: %w", err)
	}
	h.logger.Info("UoT packet-mode: opened UDP socket " + udpConn.LocalAddr().String())

	inputErr := make(chan error, 1)
	stopContext := context.AfterFunc(ctx, func() {
		// Closing the request body unblocks the upload reader. Do not close
		// the UDP socket here: HTTP/2 and HTTP/3 CONNECT are bidirectional,
		// and the upload half may finish while replies are still in flight.
		_ = body.Close()
		// Bound cleanup if the peer cancels the CONNECT stream while the
		// response side is waiting for UDP. This leaves a short grace period
		// for packets already in flight without retaining the socket for 5m.
		_ = udpConn.SetReadDeadline(time.Now().Add(5 * time.Second))
	})
	defer func() {
		stopContext()
		_ = body.Close()
		_ = udpConn.Close()
	}()

	go func() {
		for {
			host, port, readErr := readUoTAddressV1(reader)
			if readErr != nil {
				if errors.Is(readErr, io.EOF) {
					h.logger.Info("UoT packet-mode: upload half-closed")
					// The request body is the upload half of the CONNECT stream.
					// EOF must not close the UDP socket: the client may still be
					// waiting for replies on the response half.
					inputErr <- io.EOF
				} else {
					_ = udpConn.Close()
					inputErr <- fmt.Errorf("read UDP-over-TCP packet destination: %w", readErr)
				}
				return
			}
			var length uint16
			if readErr := binary.Read(reader, binary.BigEndian, &length); readErr != nil {
				_ = udpConn.Close()
				inputErr <- fmt.Errorf("read UDP-over-TCP packet length: %w", readErr)
				return
			}
			if length > uotMaxPacketSize {
				_ = udpConn.Close()
				inputErr <- fmt.Errorf("UDP-over-TCP packet too large: %d", length)
				return
			}
			packet := make([]byte, int(length))
			if _, readErr := io.ReadFull(reader, packet); readErr != nil {
				_ = udpConn.Close()
				inputErr <- fmt.Errorf("read UDP-over-TCP packet: %w", readErr)
				return
			}
			if ctx.Err() != nil {
				_ = udpConn.Close()
				inputErr <- ctx.Err()
				return
			}

			target, resolveErr := h.resolveUoTAddress(ctx, host, port)
			if resolveErr != nil {
				_ = udpConn.Close()
				inputErr <- resolveErr
				return
			}
			reserved, tracked := quota.Reserve(int64(len(packet)))
			if reserved == 0 && len(packet) > 0 {
				_ = udpConn.Close()
				inputErr <- ErrTrafficQuotaExceeded
				return
			}
			if int64(len(packet)) > reserved {
				packet = packet[:reserved]
			}
			n, writeErr := udpConn.WriteToUDP(packet, target)
			quota.Refund(reserved, int64(n), tracked)
			if n > 0 {
				uploaded.Add(int64(n))
			}
			if writeErr != nil {
				_ = udpConn.Close()
				inputErr <- fmt.Errorf("write UDP-over-TCP packet: %w", writeErr)
				return
			}
			h.logger.Info("UoT packet-mode: sent UDP packet")
			if quota.Exceeded() {
				_ = udpConn.Close()
				inputErr <- ErrTrafficQuotaExceeded
				return
			}
		}
	}()

	packet := make([]byte, uotMaxPacketSize)
	for {
		_ = udpConn.SetReadDeadline(time.Now().Add(uotIdleTimeout))
		n, source, readErr := udpConn.ReadFromUDP(packet)
		if n > 0 {
			h.logger.Info("UoT packet-mode: received UDP reply")
			reserved, tracked := quota.Reserve(int64(n))
			if reserved == 0 {
				return ErrTrafficQuotaExceeded
			}
			payload := packet[:n]
			if int64(len(payload)) > reserved {
				payload = payload[:reserved]
			}
			frame, frameErr := appendUoTResponseAddress(nil, source)
			if frameErr != nil {
				quota.Refund(reserved, 0, tracked)
				return frameErr
			}
			var size [2]byte
			binary.BigEndian.PutUint16(size[:], uint16(len(payload)))
			frame = append(frame, size[:]...)
			frame = append(frame, payload...)
			written, writeErr := writeFull(w, frame)
			payloadWritten := max(0, written-len(frame)+len(payload))
			quota.Refund(reserved, int64(payloadWritten), tracked)
			if payloadWritten > 0 {
				downloaded.Add(int64(payloadWritten))
			}
			if writeErr != nil {
				h.logger.Info("UoT packet-mode: response stream write failed")
				return writeErr
			}
			if err := flushUoTResponse(w); err != nil {
				return fmt.Errorf("flush UoT response stream: %w", err)
			}
			if quota.Exceeded() {
				return ErrTrafficQuotaExceeded
			}
		}
		if readErr != nil {
			if ctx.Err() != nil {
				return nil
			}
			if ne, ok := readErr.(net.Error); ok && ne.Timeout() {
				select {
				case streamErr := <-inputErr:
					if errors.Is(streamErr, io.EOF) || errors.Is(streamErr, context.Canceled) {
						return nil
					}
					return streamErr
				default:
					return readErr
				}
			}
			select {
			case streamErr := <-inputErr:
				if errors.Is(streamErr, io.EOF) || errors.Is(streamErr, context.Canceled) {
					return nil
				}
				return streamErr
			default:
				return readErr
			}
		}
	}
}

// appendUoTResponseAddress encodes the actual UDP source endpoint in a UoT v1 reply.
func appendUoTResponseAddress(dst []byte, source *net.UDPAddr) ([]byte, error) {
	if source == nil || source.IP == nil || source.Port < 1 || source.Port > 65535 {
		return nil, errors.New("invalid UDP response source address")
	}
	return appendUoTAddressV1(dst, source.IP.String(), uint16(source.Port))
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

