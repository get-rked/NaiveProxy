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
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/quic-go/quic-go/http3"
	"github.com/sagernet/cronet-go"
	M "github.com/sagernet/sing/common/metadata"
)

func testCascadeServer(t *testing.T, e *routeExit, handler http.Handler) netip.AddrPort {
	t.Helper()
	return cascadeTestPeer(t, e, handler, e.Transport == "h3" || e.Transport == "auto")
}

func cascadeTestPeer(t *testing.T, e *routeExit, handler http.Handler, serveH3 bool) netip.AddrPort {
	t.Helper()
	path := os.Getenv("CRONET_TEST_LIBRARY")
	if path == "" {
		t.Fatal("set CRONET_TEST_LIBRARY to the output of prepare-cronet.sh")
	}
	if err := cronet.LoadLibrary(path); err != nil {
		t.Fatal(err)
	}
	key := func() *ecdsa.PrivateKey {
		k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	caKey, leafKey := key(), key()
	ca := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Cascade Test Root"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	root, err := x509.CreateCertificate(rand.Reader, ca, ca, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	leaf := &x509.Certificate{
		SerialNumber: big.NewInt(2), DNSNames: []string{"exit.example.org"},
		NotBefore: ca.NotBefore, NotAfter: ca.NotAfter,
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	cert, err := x509.CreateCertificate(rand.Reader, leaf, ca, &leafKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(handler)
	if e.source.v4 == "off" {
		srv.Listener.Close()
		srv.Listener, err = net.Listen("tcp6", "[::1]:0")
		if err != nil {
			t.Fatal(err)
		}
	}
	srv.EnableHTTP2 = true
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{cert}, PrivateKey: leafKey}}}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	peer := srv.Listener.Addr().(*net.TCPAddr).AddrPort()
	e.Endpoint = net.JoinHostPort(leaf.DNSNames[0], strconv.Itoa(int(peer.Port())))
	roots := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: root}))
	start := func(pool *naivePool, quic bool) {
		client, err := e.startNaive(peer, leaf.DNSNames[0], roots, quic)
		if err != nil {
			t.Fatal(err)
		}
		pool.clients = map[netip.AddrPort]*naiveEngine{peer: {client: client}}
		t.Cleanup(pool.retire)
	}
	if e.Transport == "h3" || e.Transport == "auto" {
		network := "udp4"
		if peer.Addr().Is6() {
			network = "udp6"
		}
		udp, err := net.ListenPacket(network, peer.String())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { udp.Close() })
		if serveH3 {
			h3 := &http3.Server{
				Handler:   handler,
				TLSConfig: &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{cert}, PrivateKey: leafKey}}},
			}
			go func() { _ = h3.Serve(udp) }()
			t.Cleanup(func() { h3.Close() })
		}
		start(&e.quic, true)
	}
	if e.Transport != "h3" {
		start(&e.naive, false)
	}
	return peer
}

func TestOutboundNaiveH2Cascade(t *testing.T) {
	testNaiveEcho(t, "", 2)
}

func TestOutboundNaiveH3Cascade(t *testing.T) {
	testNaiveEcho(t, "h3", 3)
	testNaiveEcho(t, "auto", 3)
}

func testNaiveEcho(t *testing.T, mode string, proto int) {
	t.Helper()
	for _, padded := range []bool{true, false} {
		t.Run(mode+"/padding="+strconv.FormatBool(padded), func(t *testing.T) {
			e := routeExit{exitSpec: exitSpec{Type: "naive", Username: "u", Secret: "p", Transport: mode, DisablePadding: !padded}}
			var first atomic.Pointer[string]
			peer := testCascadeServer(t, &e, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Host != "8.8.8.8:443" || r.Method != "CONNECT" || r.ProtoMajor != proto ||
					r.TLS.ServerName != "exit.example.org" || r.Header.Get("Proxy-Authorization") != "Basic dTpw" ||
					(r.Header.Get("Padding") != "") != padded {
					t.Error("wrong Chromium CONNECT, SNI, credentials or padding")
					w.WriteHeader(400)
					return
				}
				addr := r.RemoteAddr
				if !first.CompareAndSwap(nil, &addr) && *first.Load() != addr {
					t.Error("streams did not share the same session")
				}
				if padded {
					w.Header().Set("Padding", "ok")
				}
				w.WriteHeader(200)
				w.(http.Flusher).Flush()
				x, y := net.Pipe()
				defer x.Close()
				defer y.Close()
				stop := context.AfterFunc(r.Context(), func() { x.Close() })
				defer stop()
				x.SetDeadline(time.Now().Add(15 * time.Second))
				go io.Copy(y, y)
				dualStream(x, r.Body, w, padded)
			}))
			dial := func() (net.Conn, error) {
				ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
				defer cancel()
				return e.connectNaive(ctx, peer.String(), "exit.example.org", "tcp", "8.8.8.8:443")
			}
			c, err := dial()
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			second, err := dial()
			if err != nil {
				t.Fatal(err)
			}
			second.Close()
			if got := e.lastTransport.Load(); got != uint32(proto) {
				t.Fatalf("transport %d, want %d", got, proto)
			}
			e.naive.retire()
			e.quic.retire()
			if _, err := dial(); err == nil {
				t.Fatal("retired exit opened a new stream")
			}
			if c.RemoteAddr().String() != peer.String() {
				t.Fatal("diagnostics lost pinned peer")
			}
			c.SetDeadline(time.Now().Add(6 * time.Second))
			for i := 1; i < 13; i++ {
				payload := bytes.Repeat([]byte{byte(i)}, i*121)
				if _, err = c.Write(payload); err != nil {
					t.Fatal(err)
				}
				buf := make([]byte, len(payload))
				if _, err = io.ReadFull(c, buf); err != nil || !bytes.Equal(buf, payload) {
					t.Fatal(i, err)
				}
			}
		})
	}
}

func TestCronetPin(t *testing.T) {
	d := pinnedDialer{peer: netip.MustParseAddrPort("192.0.2.1:443")}
	for _, dst := range []string{"127.0.0.1:443", "example.org:443", "192.0.2.1:80"} {
		if _, err := d.DialContext(context.Background(), "tcp", M.ParseSocksaddr(dst)); err != noRoute {
			t.Fatal("unexpected socket allowed", dst)
		}
	}
	if _, err := d.DialContext(context.Background(), "udp", M.ParseSocksaddr(d.peer.String())); err != noRoute {
		t.Fatal("unexpected UDP socket")
	}
}

func TestCascadeRejectsUntrustedTLS(t *testing.T) {
	e := routeExit{exitSpec: exitSpec{Type: "naive", Username: "u", Secret: "p"}}
	peer := testCascadeServer(t, &e, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("CONNECT reached an untrusted server")
		w.WriteHeader(http.StatusForbidden)
	}))
	// Same server and SNI, fresh engine with only production trust roots.
	fresh := routeExit{exitSpec: e.exitSpec}
	defer fresh.naive.retire()
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	c, err := fresh.connectNaive(ctx, peer.String(), "exit.example.org", "tcp", "8.8.8.8:443")
	if err == nil {
		c.Close()
		t.Fatal("untrusted TLS accepted")
	}
	if ctx.Err() != nil {
		t.Fatal("TLS verification timed out instead of rejecting the certificate")
	}
}

func TestCascadeSourceFamilyOff(t *testing.T) {
	e := routeExit{exitSpec: exitSpec{Type: "naive", TFO: true}, source: sourcePolicy{v6: "off"}}
	_, err := e.startNaive(netip.MustParseAddrPort("[2001:db8::1]:443"), "exit.example.org", "", false)
	if err != noRoute {
		t.Fatal("disabled IPv6 peer reached Cronet", err)
	}
}

func TestCascadeErrorCode(t *testing.T) {
	if got := cascadeErrorCode(cronet.NetError(-202)); got != "cronet_ERR_CERT_AUTHORITY_INVALID" {
		t.Fatal(got)
	}
	if got := cascadeErrorCode(&cascadeFailure{"cronet_library", os.ErrNotExist}); got != "cronet_library" {
		t.Fatal(got)
	}
}

func TestCascadeIPv6OnlyPeer(t *testing.T) {
	testIPv6Transport(t, "h2", 2)
	testIPv6Transport(t, "h3", 3)
}

func testIPv6Transport(t *testing.T, mode string, proto int) {
	t.Helper()
	e := routeExit{exitSpec: exitSpec{Type: "naive", Username: "u", Secret: "p", Transport: mode}, source: sourcePolicy{v4: "off", v6: "::1"}}
	peer := testCascadeServer(t, &e, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		from, err := netip.ParseAddrPort(r.RemoteAddr)
		if err != nil || !from.Addr().Is6() || r.TLS.ServerName != "exit.example.org" ||
			r.ProtoMajor != proto || r.Host != "1.1.1.1:443" || r.Method != "CONNECT" {
			t.Error("expected IPv6 socket, DNS SNI and IPv4 CONNECT")
			w.WriteHeader(400)
			return
		}
		w.Header().Set("Padding", "ok")
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	}))
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	c, err := e.connectNaive(ctx, peer.String(), "exit.example.org", "tcp", "1.1.1.1:443")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if c.RemoteAddr().String() != peer.String() || !peer.Addr().Is6() {
		t.Fatal("lost real IPv6 peer")
	}
}

func TestCascadeBlockedQUIC(t *testing.T) {
	// Bind UDP without answering and offer a working HTTPS listener on
	// exactly the same host and port. Only auto is allowed to use that listener.
	for _, mode := range []string{"auto", "h3"} {
		t.Run(mode, func(t *testing.T) {
			e := routeExit{exitSpec: exitSpec{Type: "naive", Transport: mode, Username: "u", Secret: "p"}}
			var requests atomic.Int32
			peer := cascadeTestPeer(t, &e, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				if r.ProtoMajor != 2 || r.TLS.ServerName != "exit.example.org" || mode != "auto" {
					t.Error("unexpected HTTPS fallback")
				}
				w.Header().Set("Padding", "ok")
				w.WriteHeader(200)
				w.(http.Flusher).Flush()
			}), false)
			timeout := 5 * time.Second
			if mode == "h3" {
				timeout = 500 * time.Millisecond
			}
			ctx, cancel := context.WithTimeout(context.Background(), timeout)
			defer cancel()
			conn, err := e.connectNaive(ctx, peer.String(), "exit.example.org", "tcp", "1.1.1.1:443")
			if conn != nil {
				conn.Close()
			}
			if mode == "h3" {
				if err == nil || requests.Load() != 0 || e.lastTransport.Load() != 0 {
					t.Fatal("strict HTTP/3 silently switched transport")
				}
			} else if err != nil || requests.Load() != 1 || e.lastTransport.Load() != 2 {
				t.Fatal("auto failed to fall back to HTTP/2", err)
			}
		})
	}
}

func TestCascadeQUICGuards(t *testing.T) {
	d := pinnedDialer{peer: netip.MustParseAddrPort("[2001:db8::1]:443"), quic: true}
	for _, req := range [][2]string{{"tcp", d.peer.String()}, {"udp", "[2001:db8::1]:53"}, {"udp", "127.0.0.1:443"}, {"udp", "other.example:443"}} {
		if _, err := d.DialContext(context.Background(), req[0], M.ParseSocksaddr(req[1])); err != noRoute {
			t.Fatalf("pin bypass for %v", req)
		}
	}
	for _, err := range []error{context.Canceled, noRoute, cronet.NetError(-202), &cascadeFailure{"cronet_auth", noRoute}} {
		if allowH2Retry(err) {
			t.Fatal("unexpected fallback", err)
		}
	}
	spec := exitSpec{Type: "naive", Username: "u", Secret: "p", Endpoint: "exit.example.org:443"}
	for _, mode := range []string{"", "h2", "h3", "auto", "invalid"} {
		spec.Transport = mode
		if spec.valid(&Handler{}) != (mode != "invalid") {
			t.Fatal(mode)
		}
	}
	spec.Type, spec.Transport = "https", "h3"
	if spec.valid(&Handler{}) {
		t.Fatal("QUIC on conventional HTTPS")
	}
}
