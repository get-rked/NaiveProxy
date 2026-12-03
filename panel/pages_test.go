package main

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDashboardShellIsAvailableBeforeAuthentication(t *testing.T) {
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	(&server{}).routes().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK { t.Fatalf("dashboard status = %d, want 200", recorder.Code) }
	if !strings.Contains(recorder.Body.String(), "id=\"root\"") { t.Fatal("dashboard shell does not contain the React root") }
	if recorder.Header().Get("Cache-Control") != "no-store, no-cache, must-revalidate, max-age=0" { t.Fatal("dashboard HTML is cacheable") }
}

func TestDashboardAssetsAreAvailableBeforeAuthentication(t *testing.T) {
	entries, err := fs.ReadDir(webAssets, "web/dist/assets")
	if err != nil || len(entries) == 0 { t.Fatalf("embedded assets unavailable: %v", err) }
	server, _ := testServer(t)
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/assets/"+entries[0].Name(), nil)
	server.routes().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK { t.Fatalf("dashboard asset status = %d, want 200", recorder.Code) }
}

func TestLoginPathServesSameReactShell(t *testing.T) {
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/login", nil)
	(&server{}).routes().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), "id=\"root\"") {
		t.Fatalf("login path did not serve React shell: %d", recorder.Code)
	}
}
