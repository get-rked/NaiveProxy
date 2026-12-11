package main

import (
 "bytes"
 "net/http"
)

func (s *server) homePage(w http.ResponseWriter, r *http.Request) {
 if _, _, ok := s.auth.session(r); !ok {
  w.Header().Set("Location", "login")
  w.WriteHeader(http.StatusSeeOther)
  return
 }
 if s.auth.onLogin!=nil{s.auth.onLogin()}
 s.serveFrontend(w, r)
}

func (s *server) loginPage(w http.ResponseWriter, r *http.Request) {
 s.serveFrontend(w, r)
}

func (s *server) serveFrontend(w http.ResponseWriter, r *http.Request) {
 data, err := webAssets.ReadFile("web/dist/index.html")
 if err != nil {
  http.Error(w, "dashboard unavailable", http.StatusInternalServerError)
  return
 }
 nonce, _ := r.Context().Value(cspNonceContextKey{}).(string)
 data = bytes.ReplaceAll(data, []byte("__CSP_NONCE__"), []byte(nonce))
 w.Header().Set("Content-Type", "text/html; charset=utf-8")
 _, _ = w.Write(data)
}
