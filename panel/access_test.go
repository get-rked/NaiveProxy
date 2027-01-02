package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRetiredAutomationEndpoints(t *testing.T) {
	s, credentials := testServer(t)
	cookie, csrf := loginRequestWithCSRF(t, s, credentials)
	handler := s.routes()
	for _, path := range []string{
		"/api/team", "/api/team/summary", "/api/team/toggle",
		"/api/push", "/push.js", "/api/security/recovery",
		"/api/key/login/start", "/api/key/login/finish",
		"/api/key/register/start", "/api/key/register/finish", "/api/key/remove",
	} {
		for _, method := range []string{"GET", "POST"} {
			req := httptest.NewRequest(method, path, nil)
			req.AddCookie(cookie)
			req.Header.Set("X-CSRF-Token", csrf)
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, req)
			if w.Code != http.StatusNotFound {
				t.Fatalf("%s %s returned %d", method, path, w.Code)
			}
		}
	}

	req := httptest.NewRequest("POST", "/api/users/update", strings.NewReader(`{"username":"alice","constraints":{"Days":10}}`))
	req.AddCookie(cookie)
	req.Header.Set("X-CSRF-Token", csrf)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("unexpected status for retired user settings: %d", w.Code)
	}
}
