package main

import (
	"net/http/httptest"
	"testing"
)

func TestLoginPageDisablesHTMLCaching(t *testing.T) {
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest("GET", "/login", nil)

	(&server{}).loginPage(recorder, request)

	if recorder.Code != 200 {
		t.Fatalf("login page status = %d, want 200", recorder.Code)
	}
	for name, want := range map[string]string{
		"Cache-Control": "no-store, no-cache, must-revalidate, max-age=0",
		"Pragma":        "no-cache",
		"Expires":       "0",
	} {
		if got := recorder.Header().Get(name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
}
