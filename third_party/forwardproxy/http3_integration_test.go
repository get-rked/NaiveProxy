package forwardproxy

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/quic-go/quic-go"
	"github.com/quic-go/quic-go/http3"
)

func TestHTTP3ForwardProxyConnect(t *testing.T) {
	caddyBin := os.Getenv("CADDY_BIN")
	if caddyBin == "" {
		t.Skip("CADDY_BIN is not set; HTTP/3 integration test runs in the Caddy CI job")
	}
	dir := t.TempDir()
	certPath, keyPath := writeHTTP3TestCertificate(t, dir)
	target, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil { t.Fatal(err) }
	defer target.Close()
	targetAddr := target.Addr().String()
	_, targetPort, err := net.SplitHostPort(targetAddr)
	if err != nil { t.Fatal(err) }
	go func() {
		conn, acceptErr := target.Accept()
		if acceptErr != nil { return }
		defer conn.Close()
		_, _ = io.Copy(conn, conn)
	}()

	caddyfile := fmt.Sprintf("{\n\tadmin off\n\thttp_port 18080\n\thttps_port 8443\n\tservers :8443 {\n\t\tprotocols h1 h2 h3\n\t}\n}\n:8443 {\n\ttls %s %s\n\tforward_proxy {\n\t\tbasic_auth ci-user ci-test-password-not-for-production\n\t\tports 80 443 %s\n\t\tacl allow 127.0.0.1\n\t\thide_ip\n\t\thide_via\n\t}\n}\n", certPath, keyPath, targetPort)
	configPath := filepath.Join(dir, "Caddyfile")
	if err := os.WriteFile(configPath, []byte(caddyfile), 0600); err != nil { t.Fatal(err) }

	var caddyLog bytes.Buffer
	cmd := exec.Command(caddyBin, "run", "--config", configPath, "--adapter", "caddyfile")
	cmd.Stdout = &caddyLog
	cmd.Stderr = &caddyLog
	if err := cmd.Start(); err != nil { t.Fatalf("start Caddy: %v", err) }
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	time.Sleep(500 * time.Millisecond)
	transport := &http3.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true, ServerName: "proxy.example.test"},
		Dial: func(ctx context.Context, _ string, tlsConfig *tls.Config, quicConfig *quic.Config) (quic.EarlyConnection, error) {
			clientTLS := tlsConfig.Clone()
			clientTLS.ServerName = "proxy.example.test"
			return quic.DialAddrEarly(ctx, "127.0.0.1:8443", clientTLS, quicConfig)
		},
	}
	defer transport.Close()

	reader, writer := io.Pipe()
	request := &http.Request{
		Method: http.MethodConnect,
		URL: &url.URL{Scheme: "https", Host: targetAddr},
		Host: targetAddr,
		Header: make(http.Header),
		Body: reader,
	}
	request.Header.Set("Proxy-Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte("ci-user:ci-test-password-not-for-production")))
	response, err := transport.RoundTrip(request.WithContext(ctx))
	if err != nil {
		_ = writer.CloseWithError(err)
		t.Fatalf("HTTP/3 CONNECT handshake failed: %v\nCaddy log:\n%s", err, caddyLog.String())
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(response.Body)
		t.Fatalf("HTTP/3 CONNECT returned %d: %s\nCaddy log:\n%s", response.StatusCode, body, caddyLog.String())
	}
	payload := []byte("naiveproxy-http3-connect-smoke")
	if _, err := writer.Write(payload); err != nil { t.Fatal(err) }
	if err := writer.Close(); err != nil { t.Fatal(err) }
	echoed := make([]byte, len(payload))
	if _, err := io.ReadFull(response.Body, echoed); err != nil { t.Fatalf("read tunneled HTTP/3 response: %v\nCaddy log:\n%s", err, caddyLog.String()) }
	if !bytes.Equal(echoed, payload) { t.Fatalf("HTTP/3 tunnel echo mismatch: got %q want %q", echoed, payload) }
}

func writeHTTP3TestCertificate(t *testing.T, dir string) (string, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil { t.Fatal(err) }
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	if err != nil { t.Fatal(err) }
	template := x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{CommonName: "proxy.example.test"},
		DNSNames: []string{"proxy.example.test"},
		NotBefore: time.Now().Add(-time.Minute),
		NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, &template, &template, &key.PublicKey, key)
	if err != nil { t.Fatal(err) }
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil { t.Fatal(err) }
	certPath := filepath.Join(dir, "cert.pem")
	keyPath := filepath.Join(dir, "key.pem")
	if err := os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0600); err != nil { t.Fatal(err) }
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0600); err != nil { t.Fatal(err) }
	return certPath, keyPath
}
