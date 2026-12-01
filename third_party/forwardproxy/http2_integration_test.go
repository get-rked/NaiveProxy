package forwardproxy

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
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
	for i, payload := range payloads {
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

		type result struct {
			response *http.Response
			err      error
		}
		resultCh := make(chan result, 1)
		go func() {
			response, roundTripErr := transport.RoundTrip(request.WithContext(ctx))
			resultCh <- result{response: response, err: roundTripErr}
		}()

		var response *http.Response
		select {
		case got := <-resultCh:
			if got.err != nil {
				_ = writer.Close()
				t.Fatalf("HTTP/2 CONNECT %d handshake failed: %v\nCaddy log:\n%s", i+1, got.err, caddyLog.String())
			}
			response = got.response
		case <-ctx.Done():
			_ = writer.Close()
			t.Fatalf("HTTP/2 CONNECT %d handshake timed out: %v\nCaddy log:\n%s", i+1, ctx.Err(), caddyLog.String())
		}
		if response.StatusCode != http.StatusOK {
			body, _ := io.ReadAll(response.Body)
			_ = response.Body.Close()
			_ = writer.Close()
			t.Fatalf("HTTP/2 CONNECT %d returned %d: %s\nCaddy log:\n%s", i+1, response.StatusCode, body, caddyLog.String())
		}

		if !sessions.UserOnline("ci-user") { t.Fatalf("HTTP/2 CONNECT %d was established but its authenticated session is not tracked", i+1) }
		writeDone := make(chan error, 1)
		go func() {
			_, writeErr := writer.Write(payload)
			closeErr := writer.Close()
			if writeErr != nil {
				writeDone <- writeErr
				return
			}
			writeDone <- closeErr
		}()
		echoed := make([]byte, len(payload))
		if _, err := io.ReadFull(response.Body, echoed); err != nil {
			_ = response.Body.Close()
			t.Fatalf("read HTTP/2 CONNECT %d tunnel response: %v\nCaddy log:\n%s", i+1, err, caddyLog.String())
		}
		_ = response.Body.Close()
		if err := <-writeDone; err != nil {
			t.Fatalf("write HTTP/2 CONNECT %d request body: %v", i+1, err)
		}
		if string(echoed) != string(payload) {
			t.Fatalf("HTTP/2 CONNECT %d echo mismatch: got %q want %q", i+1, echoed, payload)
		}
		if got := response.ProtoMajor; got != 2 {
			t.Fatalf("CONNECT %d used HTTP/%s, want HTTP/2", i+1, strconv.Itoa(got))
		}
	}

	if got := dialCount.Load(); got != 1 {
		t.Fatalf("HTTP/2 client opened %d TCP connections; want one reused connection", got)
	}
}
