package forwardproxy

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"
 "github.com/caddyserver/forwardproxy/sessions"
)

// TestHTTP2ForwardProxyReusesConnectionAcrossConnectStreams verifies that
// independent CONNECT tunnels continue to work over one persistent HTTP/2
// client connection. It intentionally uses a fresh target TCP connection for
// every CONNECT stream, just as a browser does for different destinations.
func TestHTTP2ForwardProxyReusesConnectionAcrossConnectStreams(t *testing.T) {
	caddyBin := os.Getenv("CADDY_BIN")
	if caddyBin == "" {
		t.Skip("CADDY_BIN is not set; HTTP/2 integration test runs in the Caddy CI job")
	}

	// Route CONNECT through a local upstream proxy. This exercises the actual
	// forward-proxy CONNECT implementation without weakening its private-IP ACL.
	upstream, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer upstream.Close()
	go func() {
		for {
			conn, acceptErr := upstream.Accept()
			if acceptErr != nil {
				return
			}
			go func() {
				defer conn.Close()
				reader := bufio.NewReader(conn)
				request, readErr := http.ReadRequest(reader)
				if readErr != nil || request.Method != http.MethodConnect {
					return
				}
				_, _ = io.WriteString(conn, "HTTP/1.1 200 Connection Established\r\n\r\n")
				_, _ = io.Copy(conn, reader)
			}()
		}
	}()
	_, upstreamPort, err := net.SplitHostPort(upstream.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	targetAddr := "echo.example.test:443"
	dir := t.TempDir()
	t.Setenv("NAIVEPROXY_SESSIONS_PATH", filepath.Join(dir, "online-sessions.json"))
	certPath, keyPath := writeHTTP3TestCertificate(t, dir)
	caddyfile := fmt.Sprintf("{\n\tadmin off\n\thttp_port 18080\n\thttps_port 8443\n\tservers :8443 {\n\t\tprotocols h1 h2 h3\n\t}\n}\n:8443 {\n\ttls %s %s\n\tforward_proxy {\n\t\tbasic_auth ci-user ci-test-password-not-for-production\n\t\tupstream http://127.0.0.1:%s\n\t\thide_ip\n\t\thide_via\n\t}\n}\n", certPath, keyPath, upstreamPort)
	configPath := filepath.Join(dir, "Caddyfile")
	if err := os.WriteFile(configPath, []byte(caddyfile), 0600); err != nil {
		t.Fatal(err)
	}

	var caddyLog bytes.Buffer
	cmd := exec.Command(caddyBin, "run", "--config", configPath, "--adapter", "caddyfile")
	cmd.Stdout = &caddyLog
	cmd.Stderr = &caddyLog
	if err := cmd.Start(); err != nil {
		t.Fatalf("start Caddy: %v", err)
	}
	defer func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	ready := false
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		conn, dialErr := net.DialTimeout("tcp", "127.0.0.1:8443", 250*time.Millisecond)
		if dialErr == nil {
			tlsConn := tls.Client(conn, &tls.Config{InsecureSkipVerify: true, ServerName: "proxy.example.test", NextProtos: []string{"h2"}})
			if handshakeErr := tlsConn.Handshake(); handshakeErr == nil && tlsConn.ConnectionState().NegotiatedProtocol == "h2" {
				ready = true
				_ = tlsConn.Close()
				break
			}
			_ = conn.Close()
		}
		select {
		case <-ctx.Done():
			t.Fatalf("Caddy did not become ready: %v\\nCaddy log:\\n%s", ctx.Err(), caddyLog.String())
		case <-time.After(100 * time.Millisecond):
		}
	}
	if !ready {
		t.Fatalf("Caddy did not become ready for HTTP/2\\nCaddy log:\\n%s", caddyLog.String())
	}

	var dialCount atomic.Int32
	transport := &http.Transport{
		ForceAttemptHTTP2: true,
		TLSClientConfig:   &tls.Config{InsecureSkipVerify: true, ServerName: "proxy.example.test"},
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			dialCount.Add(1)
			return (&net.Dialer{}).DialContext(ctx, network, "127.0.0.1:8443")
		},
	}
	defer transport.CloseIdleConnections()

	payloads := [][]byte{
		[]byte("first-http2-connect-stream"),
		[]byte("second-http2-connect-stream"),
		[]byte("third-http2-connect-stream"),
	}
	runStream := func(i int, payload []byte) error {
		reader, writer := io.Pipe()
		request := &http.Request{
			Method:        http.MethodConnect,
			URL:           &url.URL{Scheme: "https", Host: targetAddr},
			Host:          targetAddr,
			Header:        make(http.Header),
			Body:          reader,
			ContentLength: -1,
		}
		request.Header.Set("Proxy-Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte("ci-user:ci-test-password-not-for-production")))
		request.Header.Set("Padding", "ci-padding-capability")
		response, roundTripErr := transport.RoundTrip(request.WithContext(ctx))
		if roundTripErr != nil {
			_ = writer.Close()
			return fmt.Errorf("HTTP/2 CONNECT %d handshake failed: %w", i+1, roundTripErr)
		}
		if response.StatusCode != http.StatusOK {
			body, _ := io.ReadAll(response.Body)
			_ = response.Body.Close()
			_ = writer.Close()
			return fmt.Errorf("HTTP/2 CONNECT %d returned %d: %s", i+1, response.StatusCode, body)
		}
		if response.ProtoMajor != 2 {
			_ = response.Body.Close()
			_ = writer.Close()
			return fmt.Errorf("CONNECT %d used HTTP/%s, want HTTP/2", i+1, strconv.Itoa(response.ProtoMajor))
		}
		if response.Header.Get("Padding") == "" {
			_ = response.Body.Close()
			_ = writer.Close()
			return fmt.Errorf("HTTP/2 CONNECT %d did not advertise NaiveProxy padding support", i+1)
		}
		if !sessions.UserOnline("ci-user") {
			_ = response.Body.Close()
			_ = writer.Close()
			return fmt.Errorf("HTTP/2 CONNECT %d was established but its authenticated session is not tracked", i+1)
		}
		writeDone := make(chan error, 1)
		go func() {
			_, writeErr := newPaddingWriter(writer).Write(payload)
			closeErr := writer.Close()
			if writeErr != nil {
				writeDone <- writeErr
			} else {
				writeDone <- closeErr
			}
		}()
		echoed := make([]byte, len(payload))
		if _, readErr := io.ReadFull(&paddingReader{source: response.Body}, echoed); readErr != nil {
			_ = response.Body.Close()
			return fmt.Errorf("read HTTP/2 CONNECT %d tunnel response: %w", i+1, readErr)
		}
		_ = response.Body.Close()
		if writeErr := <-writeDone; writeErr != nil {
			return fmt.Errorf("write HTTP/2 CONNECT %d request body: %w", i+1, writeErr)
		}
		if !bytes.Equal(echoed, payload) {
			return fmt.Errorf("HTTP/2 CONNECT %d echo mismatch: got %q want %q", i+1, echoed, payload)
		}
		return nil
	}

	// First verify that sequential CONNECT streams reuse the same HTTP/2 TCP
	// connection, preserving the original regression check.
	for i, payload := range payloads {
		if err := runStream(i, payload); err != nil {
			t.Fatalf("%v\nCaddy log:\n%s", err, caddyLog.String())
		}
	}
	if got := dialCount.Load(); got != 1 {
		t.Fatalf("sequential HTTP/2 CONNECT opened %d TCP connections; want one reused connection", got)
	}

	// Then verify that multiple independent CONNECT streams can make progress
	// concurrently. Go's transport may open more than one session for this
	// workload, so this phase intentionally does not assert a single dial.
	var wg sync.WaitGroup
	errCh := make(chan error, len(payloads))
	for i, payload := range payloads {
		wg.Add(1)
		go func(i int, payload []byte) {
			defer wg.Done()
			if err := runStream(i+len(payloads), payload); err != nil {
				errCh <- err
			}
		}(i, payload)
	}
	wg.Wait()
	close(errCh)
	for streamErr := range errCh {
		t.Fatalf("%v\nCaddy log:\n%s", streamErr, caddyLog.String())
	}

	// Verify the version 2 UDP-over-TCP CONNECT preamble and packet framing
	// over HTTP/2, using SOCKS5 address type 0x01 for IPv4.
	udpTarget, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("8.8.8.8")})
	if err != nil {
		t.Fatalf("listen on CI UDP loopback alias 8.8.8.8: %v", err)
	}
	defer udpTarget.Close()
	udpPort := udpTarget.LocalAddr().(*net.UDPAddr).Port
	go func() {
		buffer := make([]byte, 2048)
		n, source, readErr := udpTarget.ReadFromUDP(buffer)
		if readErr == nil {
			_, _ = udpTarget.WriteToUDP(buffer[:n], source)
		}
	}()

	uotReader, uotWriter := io.Pipe()
	defer uotWriter.Close()
	uotHost := net.JoinHostPort(uotMagicAddressV2, "0")
	uotRequest := &http.Request{
		Method:        http.MethodConnect,
		URL:           &url.URL{Scheme: "https", Host: uotHost},
		Host:          uotHost,
		Header:        make(http.Header),
		Body:          uotReader,
		ContentLength: -1,
	}
	uotRequest.Header.Set("Proxy-Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte("ci-user:ci-test-password-not-for-production")))
	uotHeader := []byte{1, 1, 8, 8, 8, 8, byte(udpPort >> 8), byte(udpPort)}
	headerWritten := make(chan error, 1)
	go func() {
		_, writeErr := uotWriter.Write(uotHeader)
		headerWritten <- writeErr
	}()
	uotResponse, err := transport.RoundTrip(uotRequest.WithContext(ctx))
	if err != nil {
		t.Fatalf("HTTP/2 UoT v2 CONNECT failed: %v\nCaddy log:\n%s", err, caddyLog.String())
	}
	defer uotResponse.Body.Close()
	if uotResponse.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(uotResponse.Body)
		t.Fatalf("HTTP/2 UoT v2 CONNECT returned %d: %s", uotResponse.StatusCode, body)
	}
	if err := <-headerWritten; err != nil {
		t.Fatalf("write UoT v2 request preamble: %v", err)
	}
	uotPayload := []byte("http2-uot-v2-udp-echo")
	var uotLength [2]byte
	binary.BigEndian.PutUint16(uotLength[:], uint16(len(uotPayload)))
	if _, err := uotWriter.Write(uotLength[:]); err != nil {
		t.Fatalf("write UoT v2 packet length: %v", err)
	}
	if _, err := uotWriter.Write(uotPayload); err != nil {
		t.Fatalf("write UoT v2 packet: %v", err)
	}
	var echoedLength uint16
	if err := binary.Read(uotResponse.Body, binary.BigEndian, &echoedLength); err != nil {
		t.Fatalf("read UoT v2 response length: %v", err)
	}
	echoedUDP := make([]byte, int(echoedLength))
	if _, err := io.ReadFull(uotResponse.Body, echoedUDP); err != nil {
		t.Fatalf("read UoT v2 UDP response: %v", err)
	}
	if !bytes.Equal(echoedUDP, uotPayload) {
		t.Fatalf("UoT v2 UDP echo mismatch: got %q want %q", echoedUDP, uotPayload)
	}
	_ = uotWriter.Close()
	_ = uotResponse.Body.Close()

	// Shadowrocket-compatible UoT v1 must preserve one UDP source port while
	// sending packets to different destination ports over a single HTTP/2 stream.
	udpTargetV1, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("8.8.8.8")})
	if err != nil {
		t.Fatalf("listen on first UoT v1 UDP target: %v", err)
	}
	defer udpTargetV1.Close()
	udpTargetV1Second, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("8.8.8.8")})
	if err != nil {
		t.Fatalf("listen on second UoT v1 UDP target: %v", err)
	}
	defer udpTargetV1Second.Close()
	v1Ports := []uint16{
		uint16(udpTargetV1.LocalAddr().(*net.UDPAddr).Port),
		uint16(udpTargetV1Second.LocalAddr().(*net.UDPAddr).Port),
	}
	type v1Observation struct {
		payload string
		sourcePort int
		replyError string
	}
	v1Observations := make(chan v1Observation, 8)
	for _, target := range []*net.UDPConn{udpTargetV1, udpTargetV1Second} {
		go func(target *net.UDPConn) {
			buffer := make([]byte, 2048)
			for {
				n, source, readErr := target.ReadFromUDP(buffer)
				if readErr != nil {
					return
				}
				replyN, replyErr := target.WriteToUDP(buffer[:n], source)
				observation := v1Observation{payload: string(buffer[:n]), sourcePort: source.Port}
				if replyErr != nil || replyN != n {
					observation.replyError = fmt.Sprintf("write %d/%d bytes: %v", replyN, n, replyErr)
				}
				v1Observations <- observation
			}
		}(target)
	}

	v1Reader, v1Writer := io.Pipe()
	defer v1Writer.Close()
	v1Host := net.JoinHostPort(uotMagicAddressV1, "0")
	v1Request := &http.Request{
		Method: http.MethodConnect,
		URL: &url.URL{Scheme: "https", Host: v1Host},
		Host: v1Host,
		Header: make(http.Header),
		Body: v1Reader,
		ContentLength: -1,
	}
	v1Request.Header.Set("Proxy-Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte("ci-user:ci-test-password-not-for-production")))
	v1Request.Header.Set("Padding", "ci-padding-capability")
	v1Ctx, cancelV1 := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancelV1()
	v1Response, err := transport.RoundTrip(v1Request.WithContext(v1Ctx))
	if err != nil {
		_ = v1Writer.Close()
		t.Fatalf("HTTP/2 UoT v1 CONNECT failed: %v", err)
	}
	defer v1Response.Body.Close()
	if v1Response.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(v1Response.Body)
		t.Fatalf("HTTP/2 UoT v1 CONNECT returned %d: %s", v1Response.StatusCode, body)
	}
	if v1Response.Header.Get("Padding") == "" {
		t.Fatal("HTTP/2 UoT v1 CONNECT did not advertise padding support")
	}
	v1Payloads := [][]byte{
		[]byte("http2-shadowrocket-uot-v1-first"),
		[]byte("http2-shadowrocket-uot-v1-second"),
		[]byte("http2-shadowrocket-uot-v1-third"),
	}
	v1Output := newPaddingWriter(v1Writer)
	for index, packet := range v1Payloads {
		address, addressErr := appendUoTAddressV1(nil, "8.8.8.8", v1Ports[index%len(v1Ports)])
		if addressErr != nil {
			t.Fatal(addressErr)
		}
		var packetLength [2]byte
		binary.BigEndian.PutUint16(packetLength[:], uint16(len(packet)))
		for _, part := range [][]byte{address, packetLength[:], packet} {
			if _, writeErr := v1Output.Write(part); writeErr != nil {
				t.Fatalf("write HTTP/2 UoT v1 packet %d: %v", index+1, writeErr)
			}
		}
	}
	// Closing the request body half must not tear down the UDP socket before
	// replies have been delivered on the response half of CONNECT.
	if err := v1Writer.Close(); err != nil {
		t.Fatalf("half-close HTTP/2 UoT v1 upload: %v", err)
	}
	observedSourcePorts := make(map[string]int, len(v1Payloads))
	observationDeadline := time.After(3 * time.Second)
	for len(observedSourcePorts) < len(v1Payloads) {
		select {
		case observation := <-v1Observations:
			if observation.replyError != "" {
				t.Fatalf("HTTP/2 UoT v1 echo target could not send reply: %s", observation.replyError)
			}
			observedSourcePorts[observation.payload] = observation.sourcePort
		case <-observationDeadline:
			t.Fatalf("timed out observing HTTP/2 UoT v1 packets; got %d of %d", len(observedSourcePorts), len(v1Payloads))
		}
	}
	expectedSourcePort := 0
	for _, packet := range v1Payloads {
		port := observedSourcePorts[string(packet)]
		if expectedSourcePort == 0 {
			expectedSourcePort = port
		} else if port != expectedSourcePort {
			t.Fatalf("HTTP/2 UoT v1 changed source port across destinations: got %d want %d", port, expectedSourcePort)
		}
	}

	v1Input := &paddingReader{source: v1Response.Body}
	expectedV1Replies := make(map[string]bool, len(v1Payloads))
	for index, packet := range v1Payloads {
		expectedV1Replies[fmt.Sprintf("%d:%s", v1Ports[index%len(v1Ports)], packet)] = true
	}
	for index := range v1Payloads {
		responseHost, responsePort, readErr := readUoTAddressV1(v1Input)
		if readErr != nil {
			t.Fatalf("read HTTP/2 UoT v1 response address %d: %v\nCaddy log:\n%s", index+1, readErr, caddyLog.String())
		}
		if responseHost != "8.8.8.8" {
			t.Fatalf("HTTP/2 UoT v1 response source host is %s, want 8.8.8.8", responseHost)
		}
		var responseLength uint16
		if readErr := binary.Read(v1Input, binary.BigEndian, &responseLength); readErr != nil {
			t.Fatalf("read HTTP/2 UoT v1 response length %d: %v", index+1, readErr)
		}
		echo := make([]byte, int(responseLength))
		if _, readErr := io.ReadFull(v1Input, echo); readErr != nil {
			t.Fatalf("read HTTP/2 UoT v1 response payload %d: %v", index+1, readErr)
		}
		replyKey := fmt.Sprintf("%d:%s", responsePort, echo)
		if !expectedV1Replies[replyKey] {
			t.Fatalf("unexpected or duplicate HTTP/2 UoT v1 reply from %s:%d with payload %q", responseHost, responsePort, echo)
		}
		delete(expectedV1Replies, replyKey)
	}
	if len(expectedV1Replies) != 0 {
		t.Fatalf("missing HTTP/2 UoT v1 replies: %v", expectedV1Replies)
	}
	_ = v1Writer.Close()

}
