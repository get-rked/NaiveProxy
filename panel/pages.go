package main

import "net/http"

func (s *server) homePage(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := s.auth.session(r); !ok {
		w.Header().Set("Location", "login")
		w.WriteHeader(http.StatusSeeOther)
		return
	}
	data, err := webAssets.ReadFile("web/dist/index.html")
	if err != nil {
		http.Error(w, "dashboard unavailable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(data)
}

func (s *server) loginPage(w http.ResponseWriter, r *http.Request) {
	data, err := webAssets.ReadFile("web/login.html")
	if err != nil { http.Error(w, "login page unavailable", http.StatusInternalServerError); return }
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(data)
}
