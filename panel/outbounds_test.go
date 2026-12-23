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
	for _, path := range []string{"/api/outbounds", "/api/outbounds/check", "/api/outbounds/warp"} {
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
