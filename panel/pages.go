package main

import "net/http"

func setHTMLNoCacheHeaders(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate, max-age=0")
	w.Header().Set("Pragma", "no-cache")
	w.Header().Set("Expires", "0")
}

// The React shell must be reachable before authentication so it can render the
// login form. All data APIs remain protected by the session middleware.
func (s *server) homePage(w http.ResponseWriter, r *http.Request) {
	s.dashboardPage(w, r)
}

func (s *server) loginPage(w http.ResponseWriter, r *http.Request) {
	s.dashboardPage(w, r)
}

func (s *server) dashboardPage(w http.ResponseWriter, _ *http.Request) {
	data, err := webAssets.ReadFile("web/dist/index.html")
	if err != nil {
		http.Error(w, "dashboard unavailable", http.StatusInternalServerError)
		return
	}
	setHTMLNoCacheHeaders(w)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(data)
}
