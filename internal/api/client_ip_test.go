package api

import (
	"net/http/httptest"
	"testing"
)

func TestRequestClientIP(t *testing.T) {
	tests := []struct {
		name       string
		remoteAddr string
		forwarded  string
		want       string
	}{
		{name: "Caddy forwarded client", remoteAddr: "127.0.0.1:8787", forwarded: "203.0.113.10", want: "203.0.113.10"},
		{name: "IPv6 loopback proxy", remoteAddr: "[::1]:8787", forwarded: "2001:db8::10", want: "2001:db8::10"},
		{name: "last forwarded address", remoteAddr: "127.0.0.1:8787", forwarded: "198.51.100.4, 203.0.113.11", want: "203.0.113.11"},
		{name: "ignore spoofed header from non-loopback peer", remoteAddr: "198.51.100.20:8787", forwarded: "203.0.113.12", want: "198.51.100.20"},
		{name: "invalid forwarded address falls back", remoteAddr: "127.0.0.1:8787", forwarded: "not-an-ip", want: "127.0.0.1"},
		{name: "no forwarded address falls back", remoteAddr: "[::1]:8787", want: "::1"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", "http://manager.local/api/health", nil)
			r.RemoteAddr = tt.remoteAddr
			r.Header.Set("X-Forwarded-For", tt.forwarded)
			if got := requestClientIP(r); got != tt.want {
				t.Fatalf("requestClientIP() = %q, want %q", got, tt.want)
			}
		})
	}
}
