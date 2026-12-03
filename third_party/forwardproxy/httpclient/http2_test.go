package httpclient

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestHTTP2ConnectReuseSurvivesRejectedStream(t *testing.T) {
	var connections atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect {
			http.Error(w, "CONNECT required", http.StatusMethodNotAllowed)
			return
		}
		if r.Host == "reject.example:443" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		_, _ = io.Copy(w, r.Body)
	})

	server := httptest.NewUnstartedServer(handler)
	server.EnableHTTP2 = true
	server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			connections.Add(1)
		}
	}
	server.StartTLS()
	defer server.Close()

	dialer, err := NewHTTPConnectDialer("https://" + server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	dialer.DialTLS = func(network, address string) (net.Conn, string, error) {
		conn, err := tls.Dial(network, address, &tls.Config{
			InsecureSkipVerify: true, // test server uses an ephemeral certificate
			NextProtos:         []string{"h2"},
		})
		if err != nil {
			return nil, "", err
		}
		return conn, conn.ConnectionState().NegotiatedProtocol, nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// Establish and cache the first HTTP/2 connection before testing a
	// rejected stream. A failed first request is not eligible for reuse.
	first, err := dialer.DialContext(ctx, "tcp", "echo.example:443")
	if err != nil {
		t.Fatalf("initial CONNECT failed: %v", err)
	}
	if err := first.Close(); err != nil {
		t.Fatalf("close initial CONNECT stream: %v", err)
	}

	if _, err := dialer.DialContext(ctx, "tcp", "reject.example:443"); err == nil {
		t.Fatal("expected rejected CONNECT request to fail")
	}

	conn, err := dialer.DialContext(ctx, "tcp", "echo.example:443")
	if err != nil {
		t.Fatalf("CONNECT after rejected stream failed: %v", err)
	}
	defer conn.Close()

	payload := []byte("http2-multiplexed-connect")
	if _, err := conn.Write(payload); err != nil {
		t.Fatalf("write CONNECT payload: %v", err)
	}
	if closeWriter, ok := conn.(interface{ CloseWrite() error }); ok {
		if err := closeWriter.CloseWrite(); err != nil {
			t.Fatalf("close CONNECT request stream: %v", err)
		}
	}

	echoed, err := io.ReadAll(conn)
	if err != nil {
		t.Fatalf("read CONNECT echo: %v", err)
	}
	if !bytes.Equal(echoed, payload) {
		t.Fatalf("CONNECT echo mismatch: got %q, want %q", echoed, payload)
	}
	if got := connections.Load(); got != 1 {
		t.Fatalf("opened %d HTTP/2 connections, want one reused connection", got)
	}

}


func TestHTTPConnectDialerTLSHandshakeHonorsContext(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	accepted := make(chan net.Conn, 1)
	go func() {
		conn, acceptErr := listener.Accept()
		if acceptErr == nil {
			accepted <- conn
		}
	}()

	dialer, err := NewHTTPConnectDialer("https://" + listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()

	started := time.Now()
	_, err = dialer.DialContext(ctx, "tcp", "target.example:443")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("DialContext error = %v, want context deadline exceeded", err)
	}
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("TLS dial ignored context deadline; returned after %v", elapsed)
	}

	select {
	case conn := <-accepted:
		_ = conn.Close()
	default:
	}
}
