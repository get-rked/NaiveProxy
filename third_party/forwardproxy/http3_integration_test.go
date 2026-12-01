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
	"encoding/binary"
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
	target, err := net.Listen("tcp", "8.8.8.8:0")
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

	caddyfile := fmt.Sprintf("{\n\tadmin off\n\thttp_port 18080\n\thttps_port 8443\n\tservers :8443 {\n\t\tprotocols h1 h2 h3\n\t}\n}\n:8443 {\n\ttls %s %s\n\tforward_proxy {\n\t\tbasic_auth ci-user ci-test-password-not-for-production\n\t\tports 80 443 %s\n\t\thide_ip\n\t\thide_via\n\t}\n}\n", certPath, keyPath, targetPort)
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

	payload := []byte("naiveproxy-http3-connect-smoke")
	request := &http.Request{
		Method: http.MethodConnect,
		URL: &url.URL{Scheme: "https", Host: targetAddr},
		Host: targetAddr,
		Header: make(http.Header),
		Body: io.NopCloser(bytes.NewReader(payload)),
		ContentLength: int64(len(payload)),
	}
	request.Header.Set("Proxy-Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte("ci-user:ci-test-password-not-for-production")))
	response, err := transport.RoundTrip(request.WithContext(ctx))
	if err != nil {
		t.Fatalf("HTTP/3 CONNECT handshake failed: %v\nCaddy log:\n%s", err, caddyLog.String())
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(response.Body)
		t.Fatalf("HTTP/3 CONNECT returned %d: %s\nCaddy log:\n%s", response.StatusCode, body, caddyLog.String())
	}
	echoed := make([]byte, len(payload))
	if _, err := io.ReadFull(response.Body, echoed); err != nil { t.Fatalf("read tunneled HTTP/3 response: %v\nCaddy log:\n%s", err, caddyLog.String()) }
	if !bytes.Equal(echoed, payload) { t.Fatalf("HTTP/3 tunnel echo mismatch: got %q want %q", echoed, payload) }

	// Exercise the UDP-over-TCP v2 path over the same authenticated
	// HTTP/3 CONNECT session used by the Naive QUIC carrier.
	udpTarget, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("8.8.8.8")})
	if err != nil { t.Fatal(err) }
	defer udpTarget.Close()
	udpPort := udpTarget.LocalAddr().(*net.UDPAddr).Port
	type udpObservation struct { payload string; sourcePort int }
	udpObservations := make(chan udpObservation, 16)
	go func() {
		buffer := make([]byte, 2048)
		for {
			n, source, readErr := udpTarget.ReadFromUDP(buffer)
			if readErr != nil {
				return
			}
			udpObservations <- udpObservation{payload: string(buffer[:n]), sourcePort: source.Port}
			_, _ = udpTarget.WriteToUDP(buffer[:n], source)
		}
	}()

	pipeReader, pipeWriter := io.Pipe()
	defer pipeWriter.Close()
	uotHost := net.JoinHostPort(uotMagicAddressV2, "0")
	uotRequest := &http.Request{
		Method: http.MethodConnect,
		URL: &url.URL{Scheme: "https", Host: uotHost},
		Host: uotHost,
		Header: make(http.Header),
		Body: pipeReader,
		ContentLength: -1,
	}
	uotRequest.Header.Set("Proxy-Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte("ci-user:ci-test-password-not-for-production")))
	uotRequest.Header.Set("Padding", "ci-padding-capability")
	type roundTripResult struct { response *http.Response; err error }
	uotResponseCh := make(chan roundTripResult, 1)
	go func() {
		response, roundTripErr := transport.RoundTrip(uotRequest.WithContext(ctx))
		uotResponseCh <- roundTripResult{response: response, err: roundTripErr}
	}()
	var uotResponse *http.Response
	select {
	case result := <-uotResponseCh:
		if result.err != nil { t.Fatalf("HTTP/3 UoT CONNECT handshake failed: %v\\nCaddy log:\\n%s", result.err, caddyLog.String()) }
		uotResponse = result.response
	case <-ctx.Done():
		t.Fatalf("HTTP/3 UoT CONNECT handshake timed out: %v\\nCaddy log:\\n%s", ctx.Err(), caddyLog.String())
	}
	defer uotResponse.Body.Close()
	if uotResponse.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(uotResponse.Body)
		t.Fatalf("HTTP/3 UoT CONNECT returned %d: %s\\nCaddy log:\\n%s", uotResponse.StatusCode, body, caddyLog.String())
	}
	uotPayload := []byte("naiveproxy-uot-v2-udp-smoke")
	uotHeader := []byte{1, 1, 8, 8, 8, 8, byte(udpPort >> 8), byte(udpPort)}
	var uotLength [2]byte
	binary.BigEndian.PutUint16(uotLength[:], uint16(len(uotPayload)))
	uotOutput := newPaddingWriter(pipeWriter)
	if _, err := uotOutput.Write(uotHeader); err != nil { t.Fatalf("write UoT request header: %v", err) }
	uotPayloads := [][]byte{uotPayload, []byte("second-uot-packet"), []byte("third-uot-packet")}
	for _, packet := range uotPayloads {
		var packetLength [2]byte
		binary.BigEndian.PutUint16(packetLength[:], uint16(len(packet)))
		if _, err := uotOutput.Write(packetLength[:]); err != nil { t.Fatalf("write UoT packet length: %v", err) }
		if _, err := uotOutput.Write(packet); err != nil { t.Fatalf("write UoT packet: %v", err) }
	}
	uotInput := &paddingReader{source: uotResponse.Body}
	for index, packet := range uotPayloads {
		var responseLength uint16
		if err := binary.Read(uotInput, binary.BigEndian, &responseLength); err != nil {
			t.Fatalf("read UoT response length %d: %v\\nCaddy log:\\n%s", index+1, err, caddyLog.String())
		}
		uotEcho := make([]byte, int(responseLength))
		if _, err := io.ReadFull(uotInput, uotEcho); err != nil {
			t.Fatalf("read UoT UDP echo %d: %v\\nCaddy log:\\n%s", index+1, err, caddyLog.String())
		}
		if !bytes.Equal(uotEcho, packet) {
			t.Fatalf("UoT UDP echo %d mismatch: got %q want %q", index+1, uotEcho, packet)
		}
	}

	// Shadowrocket currently supports UoT v1, not v2. Verify its legacy
	// per-packet address framing through the same authenticated HTTP/3 proxy.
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
	v1Response, err := transport.RoundTrip(v1Request.WithContext(ctx))
	if err != nil {
		_ = v1Writer.Close()
		t.Fatalf("HTTP/3 UoT v1 CONNECT failed: %v\\nCaddy log:\\n%s", err, caddyLog.String())
	}
	defer v1Response.Body.Close()
	if v1Response.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(v1Response.Body)
		_ = v1Writer.Close()
		t.Fatalf("HTTP/3 UoT v1 CONNECT returned %d: %s", v1Response.StatusCode, body)
	}
	v1Output := newPaddingWriter(v1Writer)
	v1Payloads := [][]byte{[]byte("shadowrocket-uot-v1-udp-smoke"), []byte("shadowrocket-second-udp-packet"), []byte("shadowrocket-third-udp-packet")}
	for _, packet := range v1Payloads {
		v1Frame, frameErr := appendUoTAddressV1(nil, "8.8.8.8", uint16(udpPort))
		if frameErr != nil { t.Fatal(frameErr) }
		var v1Length [2]byte
		binary.BigEndian.PutUint16(v1Length[:], uint16(len(packet)))
		if _, err := v1Output.Write(v1Frame); err != nil { t.Fatalf("write UoT v1 destination: %v", err) }
		if _, err := v1Output.Write(v1Length[:]); err != nil { t.Fatalf("write UoT v1 packet length: %v", err) }
		if _, err := v1Output.Write(packet); err != nil { t.Fatalf("write UoT v1 packet: %v", err) }
	}
	v1Input := &paddingReader{source: v1Response.Body}
	for index, packet := range v1Payloads {
		v1EchoHost, v1EchoPort, err := readUoTAddressV1(v1Input)
		if err != nil { t.Fatalf("read UoT v1 response destination %d: %v", index+1, err) }
		if v1EchoHost != "8.8.8.8" || v1EchoPort != uint16(udpPort) {
			t.Fatalf("UoT v1 response destination is %s:%d, want 8.8.8.8:%d", v1EchoHost, v1EchoPort, udpPort)
		}
		var v1ResponseLength uint16
		if err := binary.Read(v1Input, binary.BigEndian, &v1ResponseLength); err != nil { t.Fatalf("read UoT v1 response length %d: %v", index+1, err) }
		v1Echo := make([]byte, int(v1ResponseLength))
		if _, err := io.ReadFull(v1Input, v1Echo); err != nil { t.Fatalf("read UoT v1 UDP echo %d: %v", index+1, err) }
		if !bytes.Equal(v1Echo, packet) { t.Fatalf("UoT v1 UDP echo %d mismatch: got %q want %q", index+1, v1Echo, packet) }
	}


	// UoT v1 response frames must carry the numeric source address selected
	// by DNS resolution, not the hostname from the request frame.
	domainTarget, domainListenErr := net.ListenUDP("udp6", &net.UDPAddr{IP: net.IPv6unspecified})
	if domainListenErr != nil {
		t.Logf("skipping hostname-source-address subtest: IPv6 UDP listener unavailable: %v", domainListenErr)
	} else {
		defer domainTarget.Close()
		domainPort := domainTarget.LocalAddr().(*net.UDPAddr).Port
		go func() {
			buffer := make([]byte, 2048)
			for {
				n, source, readErr := domainTarget.ReadFromUDP(buffer)
				if readErr != nil {
					return
				}
				_, _ = domainTarget.WriteToUDP(buffer[:n], source)
			}
		}()
		domainReader, domainWriter := io.Pipe()
		defer domainWriter.Close()
		domainHost := net.JoinHostPort(uotMagicAddressV1, "0")
		domainRequest := &http.Request{
			Method: http.MethodConnect,
			URL: &url.URL{Scheme: "https", Host: domainHost},
			Host: domainHost,
			Header: make(http.Header),
			Body: domainReader,
			ContentLength: -1,
		}
		domainRequest.Header.Set("Proxy-Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte("ci-user:ci-test-password-not-for-production")))
		domainRequest.Header.Set("Padding", "ci-padding-capability")
		domainResponse, domainErr := transport.RoundTrip(domainRequest.WithContext(ctx))
		if domainErr != nil {
			t.Fatalf("HTTP/3 UoT v1 hostname CONNECT failed: %v", domainErr)
		}
		defer domainResponse.Body.Close()
		if domainResponse.StatusCode != http.StatusOK {
			t.Fatalf("HTTP/3 UoT v1 hostname CONNECT returned %d", domainResponse.StatusCode)
		}
		domainOutput := newPaddingWriter(domainWriter)
		domainPayload := []byte("shadowrocket-uot-v1-domain-response-source")
		domainFrame, frameErr := appendUoTAddressV1(nil, "localhost", uint16(domainPort))
		if frameErr != nil {
			t.Fatal(frameErr)
		}
		var domainLength [2]byte
		binary.BigEndian.PutUint16(domainLength[:], uint16(len(domainPayload)))
		for _, part := range [][]byte{domainFrame, domainLength[:], domainPayload} {
			if _, writeErr := domainOutput.Write(part); writeErr != nil {
				t.Fatalf("write UoT v1 hostname packet: %v", writeErr)
			}
		}
		domainInput := &paddingReader{source: domainResponse.Body}
		responseHost, responsePort, readErr := readUoTAddressV1(domainInput)
		if readErr != nil {
			t.Fatalf("read UoT v1 hostname response source: %v", readErr)
		}
		if net.ParseIP(responseHost) == nil || responsePort != uint16(domainPort) {
			t.Fatalf("UoT v1 hostname response source is %s:%d, want a resolved IP on port %d", responseHost, responsePort, domainPort)
		}
		var responseLength uint16
		if readErr := binary.Read(domainInput, binary.BigEndian, &responseLength); readErr != nil {
			t.Fatalf("read UoT v1 hostname response length: %v", readErr)
		}
		echo := make([]byte, int(responseLength))
		if _, readErr := io.ReadFull(domainInput, echo); readErr != nil {
			t.Fatalf("read UoT v1 hostname response payload: %v", readErr)
		}
		if !bytes.Equal(echo, domainPayload) {
			t.Fatalf("UoT v1 hostname response mismatch: got %q want %q", echo, domainPayload)
		}
		_ = domainWriter.Close()
	}

	// Every packet to one UDP destination must retain the same source port;
	// otherwise stateful UDP applications cannot keep their session alive.
	observedPorts := make(map[string]int, len(uotPayloads)+len(v1Payloads))
	wantObservations := make(map[string]bool, len(uotPayloads)+len(v1Payloads))
	for _, packet := range uotPayloads { wantObservations[string(packet)] = true }
	for _, packet := range v1Payloads { wantObservations[string(packet)] = true }
	deadline := time.After(3 * time.Second)
	for len(observedPorts) < len(wantObservations) {
		select {
		case observation := <-udpObservations:
			if !wantObservations[observation.payload] { continue }
			if previous, exists := observedPorts[observation.payload]; exists && previous != observation.sourcePort {
				t.Fatalf("UDP packet %q changed source port from %d to %d", observation.payload, previous, observation.sourcePort)
			}
			observedPorts[observation.payload] = observation.sourcePort
		case <-deadline:
			t.Fatalf("timed out observing all UDP packets; got %d of %d", len(observedPorts), len(wantObservations))
		}
	}
	var expectedV2Port, expectedV1Port int
	for _, packet := range uotPayloads {
		port := observedPorts[string(packet)]
		if expectedV2Port == 0 { expectedV2Port = port } else if port != expectedV2Port { t.Fatalf("UDP-over-TCP v2 changed source port: got %d want %d", port, expectedV2Port) }
	}
	_ = v1Writer.Close()
	for _, packet := range v1Payloads {
		port := observedPorts[string(packet)]
		if expectedV1Port == 0 { expectedV1Port = port } else if port != expectedV1Port { t.Fatalf("UDP-over-TCP v1 changed source port: got %d want %d", port, expectedV1Port) }
	}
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
