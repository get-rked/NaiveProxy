package main

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPanelBanExpiryAndOrigin(t *testing.T) {
	dir := t.TempDir()
	now := time.Unix(100, 0)
	for _, ip := range []string{"192.0.2.9", "2001:db8::9"} {
		if err := os.WriteFile(filepath.Join(dir, ip), []byte("101"), 0600); err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("POST", "/api/login", nil)
		r.Header.Set("X-Real-IP", ip)
		r.RemoteAddr = "192.0.2.1:1234"
		if panelIPBanned(dir, clientIP(r), now) {
			t.Fatal("trusted external header")
		}
		r.RemoteAddr = "127.0.0.1:8787"
		if !panelIPBanned(dir, clientIP(r), now) || panelIPBanned(dir, ip, now.Add(time.Second)) {
			t.Fatal("wrong ban lifetime", ip)
		}
	}
	if !panelIPBanned(dir, "2001:db8:0::9", now) || panelIPBanned(dir, "../192.0.2.9", now) {
		t.Fatal("address normalization")
	}
}
