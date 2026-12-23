package forwardproxy

import (
	"bytes"
	"context"
	"encoding/binary"
	"github.com/caddyserver/caddy/v2"
	M "github.com/sagernet/sing/common/metadata"
	"github.com/sagernet/sing/common/uot"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestUOT(t *testing.T) {
	ctx := context.WithValue(context.Background(), routeUser{}, "alice")
	h := Handler{HardenedACL: true, AllowedPorts: []int{443}, aclRules: []aclRule{&aclAllRule{allow: true}}}
	magic := uot.MagicAddress + ":0"
	if _, err := h.connectTarget(ctx, magic); err == nil {
		t.Fatal("disabled")
	}
	h.UOT = true
	if _, err := h.connectTarget(context.Background(), magic); err == nil {
		t.Fatal("anonymous")
	}
	socket, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer socket.Close()
	go func() {
		b := make([]byte, 128)
		for {
			n, a, e := socket.ReadFrom(b)
			if e != nil {
				return
			}
			socket.WriteTo(b[:n], a)
		}
	}()
	h.dialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if network != "udp" || addr != "8.8.8.8:443" {
			t.Errorf("unexpected dial %s %s", network, addr)
			return nil, noRoute
		}
		return net.Dial(network, socket.LocalAddr().String())
	}
	for _, connected := range []bool{false, true} {
		raw, err := h.connectTarget(ctx, magic)
		if err != nil {
			t.Fatal(err)
		}
		raw.SetDeadline(time.Now().Add(3 * time.Second))
		dest := M.ParseSocksaddr("8.8.8.8:443")
		client, err := (&uot.Client{Version: 2}).DialConn(raw, connected, dest)
		if err != nil {
			t.Fatal(err)
		}
		if !connected {
			for _, bad := range []string{"127.0.0.1:443", "8.8.8.8:53"} {
				if _, err = client.WriteTo([]byte("blocked"), M.ParseSocksaddr(bad)); err != nil {
					t.Fatal(err)
				}
			}
		}
		for _, msg := range []string{"first", "second"} {
			if _, err = client.WriteTo([]byte(msg), dest); err != nil {
				t.Fatal(err)
			}
			b := make([]byte, 100)
			n, _, err := client.ReadFrom(b)
			if err != nil || string(b[:n]) != msg {
				t.Fatalf("%v %q %v", connected, b[:n], err)
			}
		}
		client.Close()
	}
}

func TestUOTAuthenticatedH2Padding(t *testing.T) {
	store, err := newAccountingStore("")
	if err != nil {
		t.Fatal(err)
	}
	h := Handler{UOT: true, HardenedACL: true, accounting: store, AuthCredentials: [][]byte{[]byte("YWxpY2U6cHc=")}, AllowedPorts: []int{443}, aclRules: []aclRule{&aclAllRule{allow: true}}}
	h.dialContext = func(_ context.Context, network, addr string) (net.Conn, error) {
		if network != "udp" || addr != "8.8.8.8:443" {
			return nil, noRoute
		}
		a, b := net.Pipe()
		go func() { defer b.Close(); buf := make([]byte, 64); n, _ := b.Read(buf); b.Write(buf[:n]) }()
		return a, nil
	}
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ProtoMajor != 2 {
			t.Error("expected HTTP/2")
		}
		r = r.WithContext(context.WithValue(r.Context(), caddy.ReplacerCtxKey, caddy.NewReplacer()))
		if err := h.ServeHTTP(w, r, nil); err != nil {
			t.Error(err)
		}
	}))
	s.EnableHTTP2 = true
	s.StartTLS()
	defer s.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	reader, writer := io.Pipe()
	defer writer.Close()
	req, err := http.NewRequestWithContext(ctx, "CONNECT", s.URL, reader)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = uot.MagicAddress + ":0"
	req.Header.Set("Proxy-Authorization", "Basic YWxpY2U6cHc=")
	req.Header.Set("Padding", "test")
	res, err := s.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var frame bytes.Buffer
	if err := uot.WriteRequest(&frame, uot.Request{IsConnect: true, Destination: M.ParseSocksaddr("8.8.8.8:443")}); err != nil {
		t.Fatal(err)
	}
	frame.Write([]byte{0, 3, 'u', 'o', 't'})
	packet := append([]byte{0, byte(frame.Len()), 1}, frame.Bytes()...)
	if _, err = writer.Write(append(packet, 0)); err != nil {
		t.Fatal(err)
	}
	var header [3]byte
	if _, err = io.ReadFull(res.Body, header[:]); err != nil {
		t.Fatal(err)
	}
	data := make([]byte, binary.BigEndian.Uint16(header[:2]))
	if _, err = io.ReadFull(res.Body, data); err != nil || string(data) != "\x00\x03uot" {
		t.Fatalf("reply %x %v", data, err)
	}
	if store.usage("alice").UsedBytes == 0 {
		t.Fatal("missing usage")
	}
}

func TestUOTIncompatibleExitNeverDialsDirect(t *testing.T) {
	h := &Handler{dialContext: func(context.Context, string, string) (net.Conn, error) {
		t.Fatal("unexpected direct fallback")
		return nil, noRoute
	}}
	for _, kind := range []string{"socks5", "naive", "https"} {
		e := routeExit{exitSpec: exitSpec{Type: kind}}
		if _, err := e.connectNetwork(context.Background(), h, "udp", "8.8.8.8:443"); err != noRoute {
			t.Fatal(kind, err)
		}
	}
}
