package main

import (
	"encoding/json"
	"github.com/oschwald/maxminddb-golang"
	"io"
	"net"
	"net/http"
	"path/filepath"
)

func (s *server) outbounds(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	op := "outbounds.get"
	var payload any
	if r.Method == http.MethodPost {
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 96<<10))
		if err != nil || !json.Valid(raw) {
			http.Error(w, "Некорректный запрос", 400)
			return
		}
		payload = json.RawMessage(raw)
		op = "outbounds.update"
		if r.URL.Path == "/api/outbounds/check" {
			op = "outbounds.check"
		}
	} else if r.URL.Path == "/api/outbounds/status" {
		op = "outbounds.status"
	}
	if r.URL.Path == "/api/outbounds/warp" {
		op = "warp.progress"
		if r.Method == http.MethodPost {
			op = "warp.setup"
		}
	}
	if r.URL.Path == "/api/outbounds/wireguard" {
		op = "outbounds.wireguard"
	}
	if r.URL.Path == "/api/outbounds/wgcf" {
		op = "wgcf.start"
		if r.URL.Query().Get("poll") == "1" {
			op = "wgcf.poll"
		}
	}
	var result json.RawMessage
	if op == "outbounds.get" {
		// A new tab can share the login cookie without sharing sessionStorage.
		if _, session, ok := s.auth.session(r); ok {
			w.Header().Set("X-CSRF-Token", session.CSRF)
		}
	}
	if err := (panelServices{manager: s.manager}).call(r.Context(), op, payload, &result); err != nil {
		if op == "wgcf.start" || op == "wgcf.poll" || op == "outbounds.wireguard" {
			http.Error(w, "Не удалось получить профиль. Проверьте состояние менеджера и актуальность настроек.", 400)
			return
		}
		switch err.Error() {
		case "outbounds.stale":
			http.Error(w, "Настройки уже изменились. Загрузите текущую версию и повторите изменения.", 409)
			return
		case "outbounds.busy":
			http.Error(w, "Менеджер занят. Повторите сохранение позже.", 503)
			return
		case "outbounds.offline":
			http.Error(w, "Caddy не ответил на проверку настроек.", 503)
			return
		case "outbounds.geo":
			http.Error(w, "Для правил geo нужна база стран. Обновите GeoIP.", 400)
			return
		case "outbounds.invalid":
			http.Error(w, "Caddy отклонил конфигурацию. Проверьте адреса, данные доступа, группы и правила.", 400)
			return
		}
		if op == "outbounds.check" {
			http.Error(w, "Проверка не запущена. Проверьте доступность Caddy и сохранённого выхода.", 503)
			return
		}
		if op == "warp.setup" || op == "warp.progress" {
			http.Error(w, "Проверьте имя команды, Service Token и доступность менеджера.", 400)
			return
		}
		http.Error(w, "Проверьте параметры, доступность Caddy и актуальность настроек. Правила geo требуют загруженной базы стран.", 400)
		return
	}
	if op == "outbounds.status" && s.geo != nil {
		var rows map[string]map[string]json.RawMessage
		if json.Unmarshal(result, &rows) == nil {
			if db, err := maxminddb.Open(filepath.Join(s.geo.dir, geoFiles[1])); err == nil {
				defer db.Close()
				for _, row := range rows {
					var ip string
					json.Unmarshal(row["IP"], &ip)
					if ip == "" {
						json.Unmarshal(row["IPv6"], &ip)
					}
					var rec struct {
						ASN uint32 `maxminddb:"autonomous_system_number"`
					}
					if a := net.ParseIP(ip); a != nil && db.Lookup(a, &rec) == nil && rec.ASN != 0 {
						row["ASN"], _ = json.Marshal(rec.ASN)
					}
				}
				writeJSON(w, 200, rows)
				return
			}
		}
	}
	writeJSON(w, 200, result)
}
