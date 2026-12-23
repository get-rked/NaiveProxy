package main

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOutboundHTTPGuard(t *testing.T) {
	s, creds := testServer(t)
	handler := s.routes()
	cookie, _ := loginRequestWithCSRF(t, s, creds)
	for _, path := range []string{"/api/outbounds", "/api/outbounds/check", "/api/outbounds/wgcf", "/api/outbounds/wireguard", "/api/outbounds/warp"} {
		for _, auth := range []bool{false, true} {
			req := httptest.NewRequest("POST", path, strings.NewReader("{}"))
			want := 401
			if auth {
				req.AddCookie(cookie)
				want = 403
			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, req)
			if w.Code != want {
				t.Fatal(path, w.Code)
			}
		}
	}
	for _, path := range []string{"/api/outbounds", "/api/outbounds/status", "/api/outbounds/warp"} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 401 {
			t.Fatal(path, w.Code)
		}
	}
}

func TestOutboundSessionToken(t *testing.T) {
	s, creds := testServer(t)
	cookie, token := loginRequestWithCSRF(t, s, creds)
	for _, auth := range []bool{false, true} {
		r := httptest.NewRequest("GET", "/api/outbounds", nil)
		want := ""
		if auth {
			r.AddCookie(cookie)
			want = token
		}
		w := httptest.NewRecorder()
		s.routes().ServeHTTP(w, r)
		if w.Header().Get("X-CSRF-Token") != want || auth && (want == "" || w.Header().Get("Cache-Control") != "no-store") {
			t.Fatal("unexpected session response")
		}
	}
}
