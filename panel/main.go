package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

//go:embed web/*
var webAssets embed.FS

var panelUsernamePattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
var panelPasswordPattern = regexp.MustCompile(`^[A-Za-z0-9._~!$()*+,=@%/-]{12,128}$`)
var panelOperationIDPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

type settings struct {
	Server struct {
		Domain string `json:"domain"`
		HTTP3 bool `json:"http3"`
		ListenPort int `json:"listen_port"`
	} `json:"server"`
	UsersConfigured bool `json:"users_configured"`
	UserCount int `json:"user_count"`
	Usernames []string `json:"usernames"`
}

type statusResponse struct {
	Status string `json:"status"`
	Domain string `json:"domain,omitempty"`
	HTTP3 bool `json:"http3"`
	ListenPort int `json:"listen_port,omitempty"`
	UsersConfigured bool `json:"users_configured"`
	UserCount int `json:"user_count"`
	Service string `json:"service"`
}

type panelConnection struct {
	ID string `json:"id"`
	Name string `json:"name"`
	Domain string `json:"domain"`
	Port int `json:"port"`
	Protocols []string `json:"protocols"`
}

type server struct {
	statusFile string
	serviceCheck func(context.Context) string
	auth *authManager
	manager *managerClient
}

func main() {
	listen := flag.String("listen", "127.0.0.1:8787", "loopback address for the panel API")
	statusFile := flag.String("status-file", "/opt/NaiveProxy/panel-data/panel-status.json", "sanitized panel status snapshot")
	authFile := flag.String("auth-file", "/opt/NaiveProxy/panel-data/auth/panel-auth.json", "administrator authentication file")
	initAdmin := flag.Bool("init-admin", false, "create initial administrator credentials and exit")
	generateAdmin := flag.Bool("generate-admin", false, "generate new administrator credentials and exit")
	updateAdmin := flag.Bool("update-admin", false, "update administrator credentials from JSON on stdin and exit")
	setBasePath := flag.String("set-basepath", "", "set the panel base path and exit")
	managerSocket := flag.String("manager-socket", managerSocketDefault, "restricted root manager Unix socket")
	flag.Parse()
	if *initAdmin {
		credentials, err := initializeAdmin(*authFile)
		if err != nil { fmt.Fprintln(os.Stderr, err); os.Exit(1) }
		_ = json.NewEncoder(os.Stdout).Encode(credentials)
		return
	}
	if *generateAdmin {
		credentials, err := generateAdminCredentials(*authFile)
		if err != nil { fmt.Fprintln(os.Stderr, err); os.Exit(1) }
		_ = json.NewEncoder(os.Stdout).Encode(credentials)
		return
	}
	if *updateAdmin {
		var input struct { Username string `json:"username"`; Password string `json:"password"` }
		if err := json.NewDecoder(os.Stdin).Decode(&input); err != nil { fmt.Fprintln(os.Stderr, "invalid administrator update input"); os.Exit(2) }
		if err := updateAdminCredentials(*authFile, input.Username, input.Password); err != nil { fmt.Fprintln(os.Stderr, err); os.Exit(1) }
		return
	}
	if *setBasePath != "" {
		if err := updatePanelBasePath(*authFile, *setBasePath); err != nil { fmt.Fprintln(os.Stderr, err); os.Exit(1) }
		return
	}
	if err := validateListenAddress(*listen); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	auth, err := newAuthManager(*authFile)
	if err != nil { fmt.Fprintln(os.Stderr, "panel authentication is unavailable:", err); os.Exit(1) }
	s := &server{statusFile: *statusFile, serviceCheck: systemdServiceStatus, auth: auth, manager: newManagerClient(*managerSocket)}
	httpServer := &http.Server{
		Addr: *listen, Handler: s.routes(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout: 10 * time.Second,
		WriteTimeout: 15 * time.Second,
		IdleTimeout: 30 * time.Second,
		MaxHeaderBytes: 1 << 20,
	}
	if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func validateListenAddress(address string) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil { return fmt.Errorf("invalid listen address: %w", err) }
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() { return errors.New("panel API must bind to a loopback IP address") }
	return nil
}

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

func (s *server) status(w http.ResponseWriter, r *http.Request) {
	result := statusResponse{Status:"not_configured", Service:"unknown"}
	data, err := os.ReadFile(s.statusFile)
	var cfg settings
	if err == nil {
		if json.Unmarshal(data, &cfg) != nil { http.Error(w, "configuration file is invalid", http.StatusInternalServerError); return }
		result.Domain, result.HTTP3, result.ListenPort, result.Status = cfg.Server.Domain, cfg.Server.HTTP3, cfg.Server.ListenPort, "configured"
	} else if !errors.Is(err, os.ErrNotExist) { http.Error(w, "cannot read configuration", http.StatusInternalServerError); return }
	result.UsersConfigured = cfg.UsersConfigured
	result.UserCount = cfg.UserCount
	if s.serviceCheck != nil { result.Service = s.serviceCheck(r.Context()) }
	writeJSON(w, http.StatusOK, result)
}

func (s *server) users(w http.ResponseWriter, r *http.Request) {
	if s.manager == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "manager bridge unavailable"})
		return
	}
	var result struct {
		Users []string `json:"users"`
	}
	if err := s.manager.call(r.Context(), "users.list", nil, &result); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "user directory is temporarily unavailable"})
		return
	}
	if result.Users == nil {
		result.Users = []string{}
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *server) userClientBundle(w http.ResponseWriter, r *http.Request) {
	username := r.PathValue("username")
	if !panelUsernamePattern.MatchString(username) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid username"})
		return
	}
	if s.manager == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "client exports are unavailable"})
		return
	}
	var result userClientBundleResponse
	if err := s.manager.call(r.Context(), "users.clients", map[string]string{"username": username}, &result); err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "client data is unavailable for this user"})
		return
	}
	if result.NaiveLink == "" || result.ShadowrocketLink == "" || result.NaiveQR == "" || result.ShadowrocketQR == "" {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "client data is incomplete"})
		return
	}
	writeJSON(w, http.StatusOK, result)
}

type userClientBundleResponse struct {
	NaiveLink string `json:"naive_link"`
	ShadowrocketLink string `json:"shadowrocket_link"`
	NaiveQR string `json:"naive_qr"`
	ShadowrocketQR string `json:"shadowrocket_qr"`
}

func (s *server) createUser(w http.ResponseWriter, r *http.Request) {
	s.mutateUser(w, r, "users.create", true)
}

func (s *server) deleteUser(w http.ResponseWriter, r *http.Request) {
	s.mutateUser(w, r, "users.delete", false)
}

func (s *server) rotateUser(w http.ResponseWriter, r *http.Request) {
	s.mutateUser(w, r, "users.rotate", true)
}

func (s *server) mutateUser(w http.ResponseWriter, r *http.Request, operation string, passwordRequired bool) {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	var input struct {
		Username string
		Password *string
	}
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil || decoder.Decode(new(any)) != io.EOF {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request"})
		return
	}
	if !panelUsernamePattern.MatchString(input.Username) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid username"})
		return
	}
	if passwordRequired && (input.Password == nil || !panelPasswordPattern.MatchString(*input.Password)) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid password"})
		return
	}
	if !passwordRequired && input.Password != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "password is not accepted for this operation"})
		return
	}
	if s.manager == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "user management is unavailable"})
		return
	}
	payload := map[string]string{"username": input.Username}
	if passwordRequired {
		payload["password"] = *input.Password
	}
	var result struct {
		OperationID string `json:"operation_id"`
		Status string `json:"status"`
		Username string `json:"username"`
	}
	if err := s.manager.call(r.Context(), operation, payload, &result); err != nil ||
		!panelOperationIDPattern.MatchString(result.OperationID) || result.Status != "accepted" || result.Username != input.Username {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "user change could not be started"})
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{
		"status": result.Status,
		"operation_id": result.OperationID,
		"username": result.Username,
	})
	if flusher, ok := w.(http.Flusher); ok {
		flusher.Flush()
	}
}

func (s *server) operationStatus(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !panelOperationIDPattern.MatchString(id) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid operation identifier"})
		return
	}
	if s.manager == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "operation status is unavailable"})
		return
	}
	var result struct {
		OperationID string `json:"operation_id"`
		Status string `json:"status"`
		Username string `json:"username"`
	}
	if err := s.manager.call(r.Context(), "operation.status", map[string]string{"id": id}, &result); err != nil || result.OperationID != id {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "operation status is unavailable"})
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *server) connections(w http.ResponseWriter, r *http.Request) {
	if s.manager == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "connection inventory is unavailable"})
		return
	}
	var result struct {
		Connections []panelConnection `json:"connections"`
	}
	if err := s.manager.call(r.Context(), "connections.list", nil, &result); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "connection inventory is unavailable"})
		return
	}
	if result.Connections == nil {
		result.Connections = []panelConnection{}
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *server) updateConnection(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	var input struct {
		Domain string `json:"domain"`
		HTTP3 *bool `json:"http3"`
	}
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil || decoder.Decode(new(any)) != io.EOF {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request"})
		return
	}
	input.Domain = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(input.Domain)), ".")
	if input.HTTP3 == nil || len(input.Domain) < 4 || !strings.Contains(input.Domain, ".") || !validDNSName(input.Domain) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid domain"})
		return
	}
	if s.manager == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "connection management is unavailable"})
		return
	}
	var result struct {
		OperationID string `json:"operation_id"`
		Status string `json:"status"`
	}
	if err := s.manager.call(r.Context(), "connection.update", input, &result); err != nil ||
		!panelOperationIDPattern.MatchString(result.OperationID) || result.Status != "accepted" {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "connection change could not be started"})
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{
		"status": result.Status,
		"operation_id": result.OperationID,
	})
}

func (s *server) managerHealth(w http.ResponseWriter, r *http.Request) {
	if s.manager == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status":"unavailable"})
		return
	}
	var result map[string]string
	if err := s.manager.call(r.Context(), "health", nil, &result); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status":"unavailable"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status":"available"})
}

func systemdServiceStatus(ctx context.Context) string {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "systemctl", "is-active", "naiveproxy-caddy.service").Output()
	if err != nil {
		if ctx.Err() != nil { return "unknown" }
		value := strings.TrimSpace(string(out)); if value != "" { return value }; return "inactive"
	}
	value := strings.TrimSpace(string(out)); if value == "" { return "unknown" }; return value
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Strict-Transport-Security", "max-age=31536000")
		w.Header().Set("X-Permitted-Cross-Domain-Policies", "none")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self' data:; frame-ancestors 'none'; form-action 'self'; base-uri 'none'")
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, code int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(value)
}
