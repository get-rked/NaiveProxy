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
	assets, err := fs.Sub(webAssets, "web")
	if err != nil { panic(err) }
	distAssets, err := fs.Sub(webAssets, "web/dist/assets")
	if err != nil { panic(err) }
	// Hashed Vite assets are public so the React login route can load before authentication.
	mux.Handle("GET /assets/", http.StripPrefix("/assets/", http.FileServer(http.FS(distAssets))))
	mux.Handle("GET /style.css", http.FileServer(http.FS(assets)))
	mux.Handle("GET /login.js", http.FileServer(http.FS(assets)))
	mux.Handle("GET /api/status", s.auth.require(http.HandlerFunc(s.status)))
	mux.Handle("GET /api/manager/health", s.auth.require(http.HandlerFunc(s.managerHealth)))
	mux.Handle("GET /api/users", s.auth.require(http.HandlerFunc(s.users)))
	mux.Handle("GET /api/users/{username}/clients", s.auth.require(http.HandlerFunc(s.userClientBundle)))
	mux.Handle("GET /api/connections", s.auth.require(http.HandlerFunc(s.connections)))
	mux.Handle("POST /api/connection/update", s.auth.require(s.auth.csrf(http.HandlerFunc(s.updateConnection))))
	mux.Handle("POST /api/users/create", s.auth.require(s.auth.csrf(http.HandlerFunc(s.createUser))))
	mux.Handle("POST /api/users/delete", s.auth.require(s.auth.csrf(http.HandlerFunc(s.deleteUser))))
	mux.Handle("POST /api/users/rotate", s.auth.require(s.auth.csrf(http.HandlerFunc(s.rotateUser))))
	mux.Handle("GET /api/operations/{id}", s.auth.require(http.HandlerFunc(s.operationStatus)))
	mux.Handle("GET /api/connection/diagnostics", s.auth.require(http.HandlerFunc(s.connectionDiagnostics)))
	mux.Handle("POST /api/logout", s.auth.require(s.auth.csrf(http.HandlerFunc(s.auth.logout))))
	mux.Handle("POST /api/account", s.auth.require(s.auth.csrf(http.HandlerFunc(s.auth.changeCredentials))))
	mux.Handle("/", s.auth.require(http.FileServer(http.FS(assets))))
	return securityHeaders(mux)
}
