package main

import (
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

const panelBanDir = "/run/naiveproxy-panel-bans"

func panelLoginFailure(raw string) {
	if ip := net.ParseIP(raw); ip != nil {
		fmt.Fprintln(os.Stderr, "NP_PANEL_AUTH_FAILED ip="+ip.String())
	}
}

func panelIPBanned(dir, raw string, now time.Time) bool {
	ip := net.ParseIP(raw)
	if ip == nil {
		return false
	}
	data, err := os.ReadFile(filepath.Join(dir, ip.String()))
	if err != nil {
		return false
	}
	until, err := strconv.ParseInt(string(data), 10, 64)
	return err == nil && until > now.Unix()
}

func (s *server) panelBans(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	op := "panel-bans.status"
	var req struct{ IP string }
	if r.Method == http.MethodPost {
		if !strictSecurityJSON(w, r, &req) {
			return
		}
		ip := net.ParseIP(req.IP)
		if ip == nil {
			http.Error(w, "Некорректный IP", 400)
			return
		}
		req.IP = ip.String()
		op = "panel-bans.unban"
	}
	var result struct{ IPs []string }
	if err := (panelServices{manager: s.manager}).call(r.Context(), op, req, &result); err != nil {
		http.Error(w, "Защита Fail2ban недоступна", 503)
		return
	}
	if op == "panel-bans.unban" {
		s.auth.mu.Lock()
		delete(s.auth.attempts, req.IP)
		s.auth.mu.Unlock()
	}
	writeJSON(w, 200, result)
}
