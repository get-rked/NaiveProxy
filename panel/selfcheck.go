package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

type selfCheckItem struct {
	Key       string `json:"key"`
	Label     string `json:"label"`
	Status    string `json:"status"`
	Detail    string `json:"detail"`
	CheckedAt string `json:"checked_at"`
	Duration  int64  `json:"duration_ms"`
}

type checkTask struct {
	key, label string
	run        func() (string, string)
}

var selfCheckSlots = make(chan struct{}, 2)

func runChecks(tasks []checkTask, selection string) ([]selfCheckItem, error) {
	selected := map[string]bool{}
	if selection != "" {
		for _, k := range strings.Split(selection, ",") {
			selected[k] = true
		}
	}
	var jobs []checkTask
	for _, task := range tasks {
		if selection == "" || selected[task.key] {
			jobs = append(jobs, task)
			delete(selected, task.key)
		}
	}
	if len(selected) > 0 {
		return nil, fmt.Errorf("unknown diagnostic")
	}
	checks := make([]selfCheckItem, len(jobs))
	var group sync.WaitGroup
	for i, task := range jobs {
		group.Add(1)
		go func(i int, t checkTask) {
			defer group.Done()
			start := time.Now()
			state, detail := t.run()
			checks[i] = selfCheckItem{Key: t.key, Label: t.label, Status: state, Detail: detail,
				CheckedAt: time.Now().UTC().Format(time.RFC3339), Duration: time.Since(start).Milliseconds()}
		}(i, task)
	}
	group.Wait()
	return checks, nil
}

func (s *server) selfCheck(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
 result,status:=s.diagnose(r.Context(),r.URL.Query().Get("only"))
 if status==429{http.Error(w,"diagnostics busy",status);return}
 if status!=200{http.Error(w,"invalid checks",status);return}
 writeJSON(w,200,result)
}

func (s *server) diagnose(parent context.Context,selection string)(map[string]any,int){
 select{
 case selfCheckSlots<-struct{}{}:defer func(){<-selfCheckSlots}()
 default:return nil,429
 }
	ctx, cancel := context.WithTimeout(parent, 15*time.Second)
	defer cancel()
	started := time.Now()
	svc := panelServices{manager: s.manager}
	data, err := os.ReadFile(s.statusFile)
	var cfg settings
	valid := err == nil && json.Unmarshal(data, &cfg) == nil && validDNSName(cfg.Server.Domain) && cfg.Server.ListenPort > 0 && cfg.Server.ListenPort <= 65535
	var snapshot struct {
		Connections []struct {
			Probe string `json:"probe_domain"`
		}
	}
	probe := strings.TrimSpace(cfg.Privacy.ProbeSecret)
	if json.Unmarshal(data, &snapshot) == nil && len(snapshot.Connections) > 0 && snapshot.Connections[0].Probe != "" {
		probe = strings.TrimSpace(snapshot.Connections[0].Probe)
	}
	domain, port := cfg.Server.Domain, cfg.Server.ListenPort
	var tasks []checkTask
	add := func(key, label string, run func() (string, string)) {
		tasks = append(tasks, checkTask{key, label, run})
	}
	add("manager", "Manager Bridge", func() (string, string) {
		if svc.Health(ctx) != nil {
			return "error", "Проверьте службу Manager Bridge и права сокета."
		}
		return "ok", "Локальный API отвечает."
	})
	for _, unit := range []struct{ key, label, name string }{
		{"panel", "Панель", "naiveproxy-panel.service"}, {"bridge", "Служба Manager Bridge", "naiveproxy-manager-bridge.service"}, {"caddy", "Caddy", "naiveproxy-caddy.service"},
	} {
		add(unit.key, unit.label, func() (string, string) {
			state := systemdUnitState(ctx, unit.name)
			if state == "unknown" {
				return "warning", "Не удалось получить состояние systemd."
			}
			if state == "active" {
				return "ok", "Служба активна."
			}
			return "error", "Проверьте " + unit.name + " в systemd. Состояние — " + state
		})
	}
	add("fail2ban", "Служба Fail2ban", func() (string, string) {
		switch systemdUnitState(ctx, "fail2ban.service") {
		case "active":
			return "ok", "Служба активна."
		case "unknown":
			return "warning", "Не удалось запросить состояние Fail2ban у systemd."
		default:
			return "error", "Служба не запущена или не установлена. Выполните sudo naiveproxy-manager --repair-fail2ban"
		}
	})
	add("config", "Параметры подключения", func() (string, string) {
		if !valid {
			return "error", "Проверьте файл состояния панели, домен и порт."
		}
		return "ok", "Домен и порт заданы корректно."
	})
	add("caddy_config", "Конфигурация Caddy", func() (string, string) {
		if svc.ValidateCaddyConfig(ctx) != nil {
			return "error", "Не удалось подтвердить конфигурацию. Запустите диагностику из консоли."
		}
		return "ok", "Caddy успешно проверил конфигурацию."
	})
	for _, local := range []struct{ key, label string }{
		{"panel_jail", "Правила защиты входа в панель"}, {"integrity", "Целостность файлов подключения"}, {"renewal", "Автопродление TLS"}, {"profile", "Сборка подписки sing-box"}, {"control", "Управление пользователями"}, {"storage", "Диск сервера"}, {"traffic", "Учёт трафика"},
		{"policies", "Сроки и квоты"}, {"subscriptions", "Хранилище подписок"}, {"backups", "Резервные копии"},
	} {
		add(local.key, local.label, func() (string, string) {
			var v struct{ Status, Detail string }
			if svc.call(ctx, "diagnostics.local", map[string]string{"key": local.key}, &v) != nil || v.Status == "" {
				return "error", "Нет результата проверки. Проверьте Manager Bridge."
			}
			return v.Status, v.Detail
		})
	}
	add("outbounds", "Исходящие подключения", func() (string, string) {
		var inventory struct {
			Draft struct {
				Config struct {
					Exits []diagnosticExit
				}
			}
		}
		if svc.call(ctx, "outbounds.get", nil, &inventory) != nil {
			return "error", "Не удалось прочитать конфигурацию серверной маршрутизации."
		}
		return checkEnabledExits(ctx, inventory.Draft.Config.Exits, svc.call)
	})
	add("routing", "Маршрутизация sing-box", func() (string, string) {
		var raw json.RawMessage
		if svc.call(ctx, "routing.get", nil, &raw) != nil {
			return "error", "Не удалось прочитать правила и настройки DNS."
		}
		var p struct{ Enabled bool }
		if json.Unmarshal(raw, &p) != nil {
			return "error", "Настройки повреждены."
		}
		if !p.Enabled {
			return "skipped", "Клиентская маршрутизация выключена."
		}
		if validateGeoASNSettings(raw, s.geo) != nil {
			return "error", "Для активных правил не хватает данных. Обновите базы GeoIP и ASN."
		}
		return "ok", "Правила и параметры DNS прошли проверку."
	})
	add("geo", "Географические базы", func() (string, string) {
		if s.geo == nil {
			return "warning", "Кеш GeoIP недоступен."
		}
		s.geo.mu.RLock()
		defer s.geo.mu.RUnlock()
		for _, name := range geoFiles {
			db := s.geo.db[name]
			if len(db.prefixes) == 0 || db.err != "" || time.Since(db.updated) > 48*time.Hour {
				return "warning", "Проверьте " + name + " в разделе «Маршрутизация» и обновите базы."
			}
		}
		return "ok", "Обе базы доступны и обновлялись за последние 48 часов."
	})
	network := func(key, label string, run func() (string, string)) {
		add(key, label, func() (string, string) {
			if !valid {
				return "skipped", "Параметры подключения недоступны."
			}
			return run()
		})
	}
	if cfg.Egress.Upstream != "" {
		network("upstream", "Дополнительный прокси (upstream)", func() (string, string) {
			if checkUpstreamReachable(ctx, cfg.Egress.Upstream) != nil {
				return "error", "Проверьте доступность внешнего прокси."
			}
			return "ok", "TCP-соединение установлено."
		})
	}
	var primary, secondary connectionDiagnostics
	addresses := sync.OnceValues(func() ([]string, []string) { return resolvePair(ctx, domain, probe) })
	for _, target := range []struct{ key, label, host string }{
		{"domain", "подключение", domain}, {"probe", "Self-SNI", probe},
	} {
		network(target.key, "DNS · "+target.label, func() (string, string) {
			if !validDNSName(target.host) || target.key == "probe" && strings.EqualFold(domain, probe) {
				return "error", "Проверьте имя домена."
			}
			ips, other := addresses()
			if target.key == "probe" {
				ips, other = other, ips
			}
			if len(ips) == 0 {
				return "error", target.host + " · нет ответа DNS. Проверьте записи A и AAAA."
			}
			detail := target.host + " · " + strings.Join(ips, ", ")
			if len(other) > 0 && strings.Join(ips, ",") != strings.Join(other, ",") {
				return "warning", detail + " · адреса двух доменов различаются. Проверьте A и AAAA."
			}
			return "ok", detail
		})
		network("local_"+target.key, "TLS Caddy · "+target.label, func() (string, string) {
			if !validDNSName(target.host) {
				return "skipped", "Проверьте имя домена."
			}
			return tlsHealth(inspectEndpoint(ctx, target.host, port, true))
		})
	}
	network("tls", "TLS по DNS · оба домена", func() (string, string) {
		if !validDNSName(probe) || strings.EqualFold(domain, probe) {
			return "error", "Проверьте домен Self-SNI."
		}
		primary, secondary = inspectPair(ctx, domain, probe, port)
		if !primary.TLSValid || !secondary.TLSValid {
			return "error", "Проверьте сертификаты по DNS ниже. Если локальный TLS исправен, проверьте DNS, NAT и доступ к публичному адресу с сервера."
		}
		level := "ok"
		if primary.DaysRemaining <= 14 || secondary.DaysRemaining <= 14 {
			level = "warning"
		}
		return level, fmt.Sprintf("До истечения · подключение %d дн., Self-SNI %d дн.", primary.DaysRemaining, secondary.DaysRemaining)
	})
	network("h2", "HTTP/2 ALPN", func() (string, string) {
		if checkHTTP2ALPN(ctx, domain, port) != nil {
			return "error", "Сервер не подтвердил h2. Проверьте TLS и протоколы Caddy."
		}
		return "ok", "Согласован протокол h2."
	})
	network("h3", "Порт UDP для HTTP/3", func() (string, string) {
		if !cfg.Server.HTTP3 {
			return "skipped", "HTTP/3 отключён."
		}
		if !udpPortListening(ctx, port) {
			return "warning", "Не удалось подтвердить прослушивание UDP. Проверьте порт и утилиту ss."
		}
		return "ok", fmt.Sprintf("UDP/%d прослушивается. Соединение QUIC не проверялось.", port)
	})
	items,err:=runChecks(tasks,selection)
 if err!=nil{return nil,400}
 return map[string]any{"checked_at": time.Now().UTC().Format(time.RFC3339), "duration_ms": time.Since(started).Milliseconds(),
		"checks": items, "tls": map[string]any{"connection": primary, "probe": secondary}},200
}
func systemdUnitState(parent context.Context, unit string) string {
	ctx, cancel := context.WithTimeout(parent, 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "systemctl", "is-active", unit).Output()
	if err != nil {
		v := strings.TrimSpace(string(out))
		if v != "" {
			return v
		}
		return "unknown"
	}
	return strings.TrimSpace(string(out))
}
func checkHTTP2ALPN(parent context.Context, domain string, port int) error {
	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	defer cancel()
	d := net.Dialer{Timeout: 4 * time.Second}
	conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(domain, strconv.Itoa(port)))
	if err != nil {
		return err
	}
	defer conn.Close()
	tc := tls.Client(conn, &tls.Config{ServerName: domain, MinVersion: tls.VersionTLS12, NextProtos: []string{"h2"}})
	if err = tc.HandshakeContext(ctx); err != nil {
		return err
	}
	if tc.ConnectionState().NegotiatedProtocol != "h2" {
		return fmt.Errorf("HTTP/2 ALPN was not negotiated")
	}
	return nil
}
func udpPortListening(parent context.Context, port int) bool {
	ctx, cancel := context.WithTimeout(parent, 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "ss", "-H", "-lun").Output()
	if err != nil {
		return false
	}
	needle := ":" + strconv.Itoa(port)
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 5 && strings.HasSuffix(fields[len(fields)-2], needle) {
			return true
		}
	}
	return false
}

func checkUpstreamReachable(parent context.Context, raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return fmt.Errorf("invalid upstream URL")
	}
	scheme := strings.ToLower(u.Scheme)
	port := u.Port()
	switch scheme {
	case "https":
		if port == "" {
			port = "443"
		}
	case "http":
		if u.Hostname() != "127.0.0.1" {
			return fmt.Errorf("plain HTTP upstream must use loopback")
		}
		if port == "" {
			port = "80"
		}
	case "socks5":
		if u.Hostname() != "127.0.0.1" {
			return fmt.Errorf("SOCKS5 upstream must use loopback")
		}
		if port == "" {
			port = "1080"
		}
	default:
		return fmt.Errorf("unsupported upstream scheme")
	}
	portNumber, err := strconv.Atoi(port)
	if err != nil || portNumber < 1 || portNumber > 65535 {
		return fmt.Errorf("invalid upstream port")
	}
	ctx, cancel := context.WithTimeout(parent, 4*time.Second)
	defer cancel()
	conn, err := (&net.Dialer{Timeout: 3 * time.Second}).DialContext(ctx, "tcp", net.JoinHostPort(u.Hostname(), strconv.Itoa(portNumber)))
	if err != nil {
		return err
	}
	return conn.Close()
}
