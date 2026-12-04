package main

import (
 "io/fs"
 "net/http"
)

func (s *server) routes() http.Handler {
 mux := http.NewServeMux()
 mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
  writeJSON(w, http.StatusOK, map[string]string{"status":"ok"})
 })
 mux.HandleFunc("POST /api/login", s.auth.login)
 mux.HandleFunc("GET /login", s.loginPage)
 mux.HandleFunc("GET /{$}", s.homePage)
 distAssets, err := fs.Sub(webAssets, "web/dist/assets")
 if err != nil { panic(err) }
 // Hashed Vite assets are public so the React login route can load before authentication.
 mux.Handle("GET /assets/", http.StripPrefix("/assets/", http.FileServer(http.FS(distAssets))))
 mux.HandleFunc("GET /api/status", s.auth.require(http.HandlerFunc(s.status)))
 mux.HandleFunc("GET /api/manager/health", s.auth.require(http.HandlerFunc(s.managerHealth)))
 mux.HandleFunc("GET /api/users", s.auth.require(http.HandlerFunc(s.users)))
 mux.HandleFunc("GET /api/users/{username}/clients", s.auth.require(http.HandlerFunc(s.userClientBundle)))
 mux.HandleFunc("GET /api/connections", s.auth.require(http.HandlerFunc(s.connections)))
 mux.HandleFunc("POST /api/connection/update", s.auth.require(s.auth.csrf(http.HandlerFunc(s.updateConnection))))
 mux.HandleFunc("POST /api/users/create", s.auth.require(s.auth.csrf(http.HandlerFunc(s.createUser))))
 mux.HandleFunc("POST /api/users/delete", s.auth.require(s.auth.csrf(http.HandlerFunc(s.deleteUser))))
 mux.HandleFunc("POST /api/users/rotate", s.auth.require(s.auth.csrf(http.HandlerFunc(s.rotateUser))))
 mux.HandleFunc("GET /api/operations/{id}", s.auth.require(http.HandlerFunc(s.operationStatus)))
 mux.HandleFunc("GET /api/connection/diagnostics", s.auth.require(http.HandlerFunc(s.connectionDiagnostics)))
 mux.HandleFunc("POST /api/logout", s.auth.require(s.auth.csrf(http.HandlerFunc(s.auth.logout))))
 mux.HandleFunc("POST /api/account", s.auth.require(s.auth.csrf(http.HandlerFunc(s.auth.changeCredentials))))
 return securityHeaders(mux)
}
