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
	mux.Handle("GET /style.css", http.FileServer(http.FS(assets)))
	mux.Handle("GET /login.js", http.FileServer(http.FS(assets)))
	distAssets, err := fs.Sub(webAssets, "web/dist/assets")
	if err != nil { panic(err) }
	mux.Handle("GET /assets/", s.auth.require(http.StripPrefix("/assets/", http.FileServer(http.FS(distAssets)))))

	// Legacy routes remain available while the frontend moves to the versioned API.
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

	// Versioned API: resource-oriented routes with the same session and CSRF boundary.
	mux.HandleFunc("POST /api/v1/session", s.auth.login)
	mux.Handle("POST /api/v1/session/logout", s.auth.require(s.auth.csrf(http.HandlerFunc(s.auth.logout))))
	mux.Handle("GET /api/v1/status", s.auth.require(http.HandlerFunc(s.status)))
	mux.Handle("GET /api/v1/manager/health", s.auth.require(http.HandlerFunc(s.managerHealth)))
	mux.Handle("GET /api/v1/users", s.auth.require(http.HandlerFunc(s.users)))
	mux.Handle("POST /api/v1/users", s.auth.require(s.auth.csrf(http.HandlerFunc(s.createUser))))
	mux.Handle("DELETE /api/v1/users/{username}", s.auth.require(s.auth.csrf(http.HandlerFunc(s.deleteUser))))
	mux.Handle("PUT /api/v1/users/{username}/password", s.auth.require(s.auth.csrf(http.HandlerFunc(s.rotateUser))))
	mux.Handle("GET /api/v1/users/{username}/clients", s.auth.require(http.HandlerFunc(s.userClientBundle)))
	mux.Handle("GET /api/v1/connections", s.auth.require(http.HandlerFunc(s.connections)))
	mux.Handle("PUT /api/v1/connections/primary", s.auth.require(s.auth.csrf(http.HandlerFunc(s.updateConnection))))
	mux.Handle("GET /api/v1/connections/primary/tls", s.auth.require(http.HandlerFunc(s.connectionDiagnostics)))
	mux.Handle("GET /api/v1/operations/{id}", s.auth.require(http.HandlerFunc(s.operationStatus)))
	mux.Handle("POST /api/v1/account", s.auth.require(s.auth.csrf(http.HandlerFunc(s.auth.changeCredentials))))

	mux.Handle("/", s.auth.require(http.FileServer(http.FS(assets))))
	return securityHeaders(mux)
}
