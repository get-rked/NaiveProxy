package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestValidateListenAddressRequiresLoopback(t *testing.T) {
	for _, address := range []string{"127.0.0.1:8787", "[::1]:8787"} {
		if err := validateListenAddress(address); err != nil {
			t.Fatalf("%s should be accepted: %v", address, err)
		}
	}
	for _, address := range []string{"0.0.0.0:8787", ":8787", "192.0.2.1:8787", "bad"} {
		if err := validateListenAddress(address); err == nil {
			t.Fatalf("%s should be rejected", address)
		}
	}
}

func TestStatusReturnsOnlyMetadata(t *testing.T) {
	dir := t.TempDir()
	config := `{"server":{"domain":"proxy.example.test","http3":false,"listen_port":443},"privacy":{"probe_secret":"probe.example.test"}}`
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	users := "alice\tsecret-one\nbob\tsecret-two\n"
	if err := os.WriteFile(filepath.Join(dir, "users.tsv"), []byte(users), 0600); err != nil {
		t.Fatal(err)
	}
	s := &server{configDir: dir, serviceCheck: func(context.Context) string { return "active" }}
	req := httptest.NewRequest(http.MethodGet, "/api/status", nil)
	rec := httptest.NewRecorder()
	s.routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("unexpected status: %d %s", rec.Code, rec.Body.String())
	}
	var got statusResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Domain != "proxy.example.test" || got.ProbeDomain != "probe.example.test" || got.UserCount != 2 || got.Service != "active" {
		t.Fatalf("unexpected status payload: %+v", got)
	}
	if contains := rec.Body.String(); contains == "" || filepath.Base(contains) == "secret-one" {
		t.Fatalf("unexpected response body")
	}
	for _, secret := range []string{"secret-one", "secret-two"} {
		if bytesContains(rec.Body.Bytes(), []byte(secret)) {
			t.Fatalf("response leaked a credential")
		}
	}
}

func TestStatusWithoutInstallation(t *testing.T) {
	s := &server{configDir: t.TempDir(), serviceCheck: func(context.Context) string { return "inactive" }}
	rec := httptest.NewRecorder()
	s.routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/status", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("unexpected status: %d", rec.Code)
	}
	var got statusResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Status != "not_configured" || got.Service != "inactive" {
		t.Fatalf("unexpected payload: %+v", got)
	}
}

func bytesContains(data, fragment []byte) bool {
	for i := 0; i+len(fragment) <= len(data); i++ {
		match := true
		for j := range fragment {
			if data[i+j] != fragment[j] { match = false; break }
		}
		if match { return true }
	}
	return false
}

func TestDashboardAssetsAreServedWithSecurityHeaders(t *testing.T) {
	s := &server{configDir: t.TempDir(), serviceCheck: func(context.Context) string { return "inactive" }}
	for _, path := range []string{"/", "/style.css", "/app.js"} {
		rec := httptest.NewRecorder()
		s.routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s returned %d", path, rec.Code)
		}
		if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("%s missing nosniff header", path)
		}
		if rec.Body.Len() == 0 {
			t.Fatalf("%s returned an empty asset", path)
		}
	}
}
