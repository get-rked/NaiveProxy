package main

import (
	"context"
	"encoding/json"
	"embed"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

//go:embed web/*
var webAssets embed.FS

type settings struct {
	Server struct {
		Domain string `json:"domain"`
		HTTP3 bool `json:"http3"`
		ListenPort int `json:"listen_port"`
	} `json:"server"`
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

type server struct {
	configDir string
	serviceCheck func(context.Context) string
	auth *authManager
}

func main() {
	listen := flag.String("listen", "127.0.0.1:8787", "loopback address for the panel API")
	configDir := flag.String("config-dir", "/opt/NaiveProxy/config", "NaiveProxy configuration directory")
	authFile := flag.String("auth-file", "/opt/NaiveProxy/config/panel-auth.json", "administrator authentication file")
	initAdmin := flag.Bool("init-admin", false, "create initial administrator credentials and exit")
	flag.Parse()
	if *initAdmin {
		credentials, err := initializeAdmin(*authFile)
		if err != nil { fmt.Fprintln(os.Stderr, err); os.Exit(1) }
		_ = json.NewEncoder(os.Stdout).Encode(credentials)
		return
	}
	if err := validateListenAddress(*listen); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	auth, err := newAuthManager(*authFile)
	if err != nil { fmt.Fprintln(os.Stderr, "panel authentication is unavailable:", err); os.Exit(1) }
	s := &server{configDir: *configDir, serviceCheck: systemdServiceStatus, auth: auth}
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
	assets, err := fs.Sub(webAssets, "web")
	if err != nil { panic(err) }
	mux.Handle("GET /style.css", http.FileServer(http.FS(assets)))
	mux.Handle("GET /login.js", http.FileServer(http.FS(assets)))
	mux.Handle("GET /api/status", s.auth.require(http.HandlerFunc(s.status)))
	mux.Handle("POST /api/logout", s.auth.require(s.auth.csrf(http.HandlerFunc(s.auth.logout))))
	mux.Handle("POST /api/account", s.auth.require(s.auth.csrf(http.HandlerFunc(s.auth.changeCredentials))))
	mux.Handle("/", s.auth.require(http.FileServer(http.FS(assets))))
	return securityHeaders(mux)
}

func (s *server) loginPage(w http.ResponseWriter, r *http.Request) {
	data, err := webAssets.ReadFile("web/login.html")
	if err != nil { http.Error(w, "login page unavailable", http.StatusInternalServerError); return }
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(data)
}

func (s *server) status(w http.ResponseWriter, r *http.Request) {
	result := statusResponse{Status:"not_configured", Service:"unknown"}
	settingsPath := filepath.Join(s.configDir, "settings.json")
	data, err := os.ReadFile(settingsPath)
	if err == nil {
		var cfg settings
		if json.Unmarshal(data, &cfg) != nil { http.Error(w, "configuration file is invalid", http.StatusInternalServerError); return }
		result.Domain, result.HTTP3, result.ListenPort, result.Status = cfg.Server.Domain, cfg.Server.HTTP3, cfg.Server.ListenPort, "configured"
	} else if !errors.Is(err, os.ErrNotExist) { http.Error(w, "cannot read configuration", http.StatusInternalServerError); return }
	usersPath := filepath.Join(s.configDir, "users.tsv")
	if info, statErr := os.Stat(usersPath); statErr == nil && info.Mode().IsRegular() {
		data, err = os.ReadFile(usersPath)
		if err != nil { http.Error(w, "cannot read user metadata", http.StatusInternalServerError); return }
		result.UsersConfigured = true
		for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") { if strings.TrimSpace(line) != "" { result.UserCount++ } }
	} else if statErr != nil && !errors.Is(statErr, os.ErrNotExist) { http.Error(w, "cannot inspect user metadata", http.StatusInternalServerError); return }
	if s.serviceCheck != nil { result.Service = s.serviceCheck(r.Context()) }
	writeJSON(w, http.StatusOK, result)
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
