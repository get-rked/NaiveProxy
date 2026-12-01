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
	Privacy struct {
		ProbeSecret string `json:"probe_secret"`
	} `json:"privacy"`
}

type statusResponse struct {
	Status string `json:"status"`
	Domain string `json:"domain,omitempty"`
	ProbeDomain string `json:"probe_domain,omitempty"`
	HTTP3 bool `json:"http3"`
	ListenPort int `json:"listen_port,omitempty"`
	UsersConfigured bool `json:"users_configured"`
	UserCount int `json:"user_count"`
	Service string `json:"service"`
}

type server struct {
	configDir string
	serviceCheck func(context.Context) string
}

func main() {
	listen := flag.String("listen", "127.0.0.1:8787", "loopback address for the read-only panel API")
	configDir := flag.String("config-dir", "/opt/NaiveProxy/config", "NaiveProxy configuration directory")
	flag.Parse()
	if err := validateListenAddress(*listen); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	s := &server{configDir: *configDir, serviceCheck: systemdServiceStatus}
	httpServer := &http.Server{
		Addr: *listen, Handler: s.routes(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout: 10 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout: 30 * time.Second,
	}
	if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func validateListenAddress(address string) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return fmt.Errorf("invalid listen address: %w", err)
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return errors.New("panel API must bind to a loopback IP address")
	}
	return nil
}

func (s *server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /api/status", s.status)
	assets, err := fs.Sub(webAssets, "web")
	if err != nil {
		panic(err)
	}
	mux.Handle("/", http.FileServer(http.FS(assets)))
	return securityHeaders(mux)
}

func (s *server) status(w http.ResponseWriter, r *http.Request) {
	result := statusResponse{Status: "not_configured", Service: "unknown"}
	settingsPath := filepath.Join(s.configDir, "settings.json")
	data, err := os.ReadFile(settingsPath)
	if err == nil {
		var cfg settings
		if json.Unmarshal(data, &cfg) != nil {
			http.Error(w, "configuration file is invalid", http.StatusInternalServerError)
			return
		}
		result.Domain = cfg.Server.Domain
		result.ProbeDomain = cfg.Privacy.ProbeSecret
		result.HTTP3 = cfg.Server.HTTP3
		result.ListenPort = cfg.Server.ListenPort
		result.Status = "configured"
	} else if !errors.Is(err, os.ErrNotExist) {
		http.Error(w, "cannot read configuration", http.StatusInternalServerError)
		return
	}
	usersPath := filepath.Join(s.configDir, "users.tsv")
	if info, statErr := os.Stat(usersPath); statErr == nil && info.Mode().IsRegular() {
		data, err = os.ReadFile(usersPath)
		if err != nil {
			http.Error(w, "cannot read user metadata", http.StatusInternalServerError)
			return
		}
		result.UsersConfigured = true
		for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
			if strings.TrimSpace(line) != "" {
				result.UserCount++
			}
		}
	} else if statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
		http.Error(w, "cannot inspect user metadata", http.StatusInternalServerError)
		return
	}
	if s.serviceCheck != nil {
		result.Service = s.serviceCheck(r.Context())
	}
	writeJSON(w, http.StatusOK, result)
}

func systemdServiceStatus(ctx context.Context) string {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "systemctl", "is-active", "naiveproxy-caddy.service").Output()
	if err != nil {
		if ctx.Err() != nil {
			return "unknown"
		}
		value := strings.TrimSpace(string(out))
		if value != "" {
			return value
		}
		return "inactive"
	}
	value := strings.TrimSpace(string(out))
	if value == "" {
		return "unknown"
	}
	return value
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self' data:; frame-ancestors 'none'")
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, code int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(value)
}
