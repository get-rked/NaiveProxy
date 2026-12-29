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

	"github.com/sagernet/cronet-go"
	M "github.com/sagernet/sing/common/metadata"
)

func testCascadeServer(t *testing.T, e *routeExit, handler http.Handler) netip.AddrPort {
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
	client, err := e.startNaive(peer, leaf.DNSNames[0], roots)
	if err != nil {
		t.Fatal(err)
	}
	e.naive.clients = map[netip.AddrPort]*naiveEngine{peer: {client: client}}
	t.Cleanup(e.naive.retire)
	return peer
}

func TestOutboundNaiveH2Cascade(t *testing.T) {
	for _, padded := range []bool{true, false} {
		t.Run("padding="+strconv.FormatBool(padded), func(t *testing.T) {
			e := routeExit{exitSpec: exitSpec{Type: "naive", Username: "u", Secret: "p", DisablePadding: !padded}}
			var first atomic.Pointer[string]
			peer := testCascadeServer(t, &e, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Host != "8.8.8.8:443" || r.Method != "CONNECT" || r.ProtoMajor != 2 ||
					r.TLS.ServerName != "exit.example.org" || r.Header.Get("Proxy-Authorization") != "Basic dTpw" ||
					(r.Header.Get("Padding") != "") != padded {
					t.Error("wrong Chromium CONNECT, SNI, credentials or padding")
					w.WriteHeader(400)
					return
				}
				addr := r.RemoteAddr
				if !first.CompareAndSwap(nil, &addr) && *first.Load() != addr {
					t.Error("streams did not share the HTTP/2 session")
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
			e.naive.retire()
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
	_, err := e.startNaive(netip.MustParseAddrPort("[2001:db8::1]:443"), "exit.example.org", "")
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
	e := routeExit{exitSpec: exitSpec{Type: "naive", Username: "u", Secret: "p"}, source: sourcePolicy{v4: "off"}}
	peer := testCascadeServer(t, &e, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		from, err := netip.ParseAddrPort(r.RemoteAddr)
		if err != nil || !from.Addr().Is6() || r.TLS.ServerName != "exit.example.org" ||
			r.ProtoMajor != 2 || r.Host != "1.1.1.1:443" || r.Method != "CONNECT" {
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
