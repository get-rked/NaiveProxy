package forwardproxy

import (
	"bytes"
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/caddyserver/caddy/v2"
	M "github.com/sagernet/sing/common/metadata"
	"github.com/sagernet/sing/common/uot"
)

func TestCascadeUOTTwoHops(t *testing.T) {
	socket, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer socket.Close()
	go func() {
		buf := make([]byte, 4096)
		for {
			n, from, e := socket.ReadFrom(buf)
			if e != nil {
				return
			}
			socket.WriteTo(buf[:n], from)
		}
	}()
	store, err := newAccountingStore("")
	if err != nil {
		t.Fatal(err)
	}
	second := Handler{UOT: true, HardenedACL: true, accounting: store, AuthCredentials: [][]byte{[]byte("YWxpY2U6cHc=")}, AllowedPorts: []int{443}, aclRules: []aclRule{&aclAllRule{allow: true}}}
	second.dialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if network != "udp" || (addr != "8.8.8.8:443" && addr != "[2606:4700:4700::1111]:443") {
			t.Errorf("unexpected egress %s %s", network, addr)
			return nil, noRoute
		}
		return net.Dial("udp4", socket.LocalAddr().String())
	}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "CONNECT" || r.ProtoMajor != 2 || r.Host != uot.MagicAddress+":0" || r.Header.Get("Padding") == "" {
			t.Error("wrong cascade transport")
			w.WriteHeader(400)
			return
		}
		r = r.WithContext(context.WithValue(r.Context(), caddy.ReplacerCtxKey, caddy.NewReplacer()))
		_ = second.ServeHTTP(w, r, nil)
	}))
	srv.EnableHTTP2 = true
	srv.StartTLS()
	defer srv.Close()
	first := Handler{UOT: true, HardenedACL: true, AllowedPorts: []int{443}, aclRules: []aclRule{&aclAllRule{allow: true}}}
	exit := routeExit{exitSpec: exitSpec{Type: "naive", Username: "alice", Secret: "pw", UOT: 2}}
	first.dialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if network != "udp" {
			t.Error(network)
			return nil, noRoute
		}
		config := srv.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
		config.NextProtos = []string{"h2"}
		conn, err := (&tls.Dialer{Config: config}).DialContext(ctx, "tcp", srv.Listener.Addr().String())
		if err != nil {
			t.Error(err)
			return nil, err
		}
		return exit.openUOT(ctx, conn, addr)
	}
	ctx, cancel := context.WithTimeout(context.WithValue(context.Background(), routeUser{}, "first-user"), 8*time.Second)
	defer cancel()
	for _, connected := range []bool{false, true} {
		raw, err := first.connectTarget(ctx, uot.MagicAddress+":0")
		if err != nil {
			t.Fatal(err)
		}
		dst := M.ParseSocksaddr("8.8.8.8:443")
		client, err := (&uot.Client{Version: 2}).DialConn(raw, connected, dst)
		if err != nil {
			t.Fatal(err)
		}
		for i := 1; i <= 16; i++ {
			target := dst
			if !connected && i%2 == 0 {
				target = M.ParseSocksaddr("[2606:4700:4700::1111]:443")
			}
			payload := bytes.Repeat([]byte{byte(i)}, i*79)
			if _, err = client.WriteTo(payload, target); err != nil {
				t.Fatal(err)
			}
			buf := make([]byte, 2048)
			n, from, err := client.ReadFrom(buf)
			if err != nil || from.String() != target.String() || !bytes.Equal(buf[:n], payload) {
				t.Fatalf("connected=%t packet %d from %v, n=%d err=%v", connected, i, from, n, err)
			}
		}
		client.Close()
	}
	if store.usage("alice").UsedBytes == 0 {
		t.Fatal("no upstream accounting")
	}
}
func TestCascadeFlags(t *testing.T) {
	spec := exitSpec{Endpoint: "example.org:443", Type: "naive", Username: "a", Secret: "b", UOT: 2, TFO: true}
	if !spec.valid(&Handler{}) {
		t.Fatal("valid cascade rejected")
	}
	spec.UOT = 1
	if spec.valid(&Handler{}) {
		t.Fatal("accepted UoT v1")
	}
	spec.UOT = 2
	spec.Type = "https"
	if spec.valid(&Handler{}) {
		t.Fatal("accepted UoT for plain HTTPS")
	}
}
