package manager

import (
	"naiveproxy-panel/internal/accounts"

	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

var skip = errors.New("skipped")

func run(input string, name string, args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdin = strings.NewReader(input)
	return cmd.Run()
}
func connect(plan, usersPath, policy string) error {
	p, err := readPlan(plan)
	if err != nil {
		return err
	}
	if !domain(p.Server.Domain) || !ValidListenPort(p.Server.Port) {
		return invalid
	}
	users, err := accounts.Read(usersPath)
	if err != nil {
		return err
	}
	var doc struct {
		Users map[string]struct {
			Disabled bool
			Expiry   string `json:"expires_at"`
			Limit    int64  `json:"traffic_limit_bytes"`
		}
	}
	raw, err := os.ReadFile(policy)
	if err != nil {
		return err
	}
	if json.Unmarshal(raw, &doc) != nil || doc.Users == nil {
		return invalid
	}
	for _, u := range users {
		pol := doc.Users[u[0]]
		if pol.Disabled || pol.Limit != 0 {
			continue
		}
		if pol.Expiry != "" {
			t, err := time.Parse(time.RFC3339, pol.Expiry)
			if err != nil || !t.After(time.Now()) {
				continue
			}
		}
		c, err := net.DialTimeout("unix", "/run/naiveproxy-live/users.sock", 3*time.Second)
		if err != nil {
			return fmt.Errorf("Direct: нет связи с Caddy: %w", err)
		}
		defer c.Close()
		if err = c.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
			return err
		}
		cfg, err := directCheckConfig(c, p.Server.Domain, u[0], u[1], p.Server.Port)
		if err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "curl", "-q", "--config", "-", "--noproxy", "", "--connect-timeout", "5", "--max-time", "20", "-fsS", "-o", "/dev/null", "https://example.com/")
		cmd.Stdin = strings.NewReader(cfg)
		cmd.Stderr = os.Stderr
		return cmd.Run()
	}
	return skip
}

// Credentials and the short-lived capability travel via stdin only.
func directCheckConfig(c io.ReadWriter, host, user, password string, port int) (string, error) {
	if !ValidListenPort(port) {
		return "", invalid
	}
	if err := json.NewEncoder(c).Encode(map[string]string{"Operation": "health.direct", "Username": user}); err != nil {
		return "", err
	}
	var token string
	if json.NewDecoder(io.LimitReader(c, 256)).Decode(&token) != nil || len(token) != 64 {
		return "", errors.New("Caddy не подтвердил проверку Direct")
	}
	if _, err := hex.DecodeString(token); err != nil {
		return "", invalid
	}
	return fmt.Sprintf(`proxy = "https://%s:%d"
proxy-user = "%s:%s"
resolve = "%s:%d:127.0.0.1"
proxy-header = "X-Naiveproxy-Health: %s"
`, host, port, user, password, host, port, token), nil
}
func diagnose(a []string) error {
	if len(a) != 10 {
		return invalid
	}
	self, plan, users, policy, manifest, caddy, home, sock, base, ufw := a[0], a[1], a[2], a[3], a[4], a[5], a[6], socket(a[7]), a[8], a[9]
	p, err := readPlan(plan)
	if err != nil {
		return err
	}
	host := p.Server.Domain
	if !domain(host) || !ValidListenPort(p.Server.Port) {
		return invalid
	}
	endpoint := fmt.Sprintf("%s:%d", host, p.Server.Port)
	failures := 0
	report := func(label string, err error) {
		status := " OK "
		if err == skip {
			status = "SKIP"
		} else if err != nil {
			status = "FAIL"
			failures++
		}
		fmt.Printf("[%s] %s\n", status, label)
	}
	fmt.Println("Диагностика NaiveProxy")
	for _, unit := range []string{"naiveproxy-caddy.service", "naiveproxy-panel.service", "naiveproxy-manager-bridge.service"} {
		report(unit+": активен", run("", "systemctl", "is-active", "--quiet", unit))
		report(unit+": автозапуск", run("", "systemctl", "is-enabled", "--quiet", unit))
	}
	_, err = os.Stat(manifest)
	report("Наличие manifest.json", err)
	// Reuse the privileged system probes from installation under the parent's lock.
	probe := func(key string) error { return run("", "bash", self, "--internal-system-check", key) }
	report("Целостность управляемых файлов", probe("manifest"))
	report("Модуль forwardproxy", probe("module"))
	report("Защита исходящих соединений Caddy", run("", "/usr/sbin/nft", "list", "table", "inet", "naiveproxy_egress"))
	for _, mode := range []string{"adapt", "validate"} {
		report("Конфигурация Caddy: "+mode, run("", "runuser", "-u", "naiveproxy", "--", "env", "-u", "NAIVEPROXY_LIVE_SOCKET", "HOME="+home, "XDG_DATA_HOME="+home, "XDG_CONFIG_HOME="+home, caddy, mode, "--config", filepath.Join(filepath.Dir(plan), "Caddyfile"), "--adapter", "caddyfile"))
	}
	report("DNS A/AAAA обоих доменов", probe("dns"))
	for _, name := range []string{host, p.Privacy.Probe} {
		if name != "" {
			report("TLS: "+name, run("", "openssl", "s_client", "-connect", fmt.Sprintf("127.0.0.1:%d", p.Server.Port), "-servername", name, "-verify_hostname", name, "-verify_return_error"))
		}
	}
	report("HTTP/2 ALPN", probe("alpn"))
	report("TCP/UDP listeners", probe("listeners"))
	report("Панель: локальный HTTP API", run("", "curl", "-q", "-fsS", "--max-time", "5", "http://127.0.0.1:8787/api/health"))
	report("Manager bridge: Unix socket API", sock.cli("health", nil))
	for _, check := range [][2]string{{"renewal", "Продление TLS для обоих доменов"}, {"profile", "Сборка профиля sing-box"}, {"integrity", "Файлы подключения"}, {"control", "Сокет управления"}, {"storage", "Диск"}, {"traffic", "Учёт трафика"}, {"policies", "Политики"}, {"subscriptions", "Подписки"}, {"backups", "Резервные копии"}} {
		item, err := sock.call("diagnostics.local", fields{"key": check[0]})
		status, _ := item["status"].(string)
		tag, ok := map[string]string{"ok": " OK ", "error": "FAIL", "warning": "WARN", "skipped": "SKIP"}[status]
		if err != nil || !ok {
			report(check[1], invalid)
			continue
		}
		if status == "error" {
			failures++
		}
		fmt.Printf("[%s] %s — %v\n", tag, check[1], item["detail"])
	}
	for _, route := range [][2]string{{"api/health", "200"}, {"api/status", "401"}} {
		out, err := exec.Command("curl", "-q", "-sS", "-o", "/dev/null", "-w", "%{http_code}", "--resolve", endpoint+":127.0.0.1", "--connect-timeout", "3", "--max-time", "8", "https://"+endpoint+"/"+base+"/"+route[0]).Output()
		if string(out) != route[1] {
			err = invalid
		}
		report("Панель: "+route[0]+" "+route[1], err)
	}
	portsOK := p.Egress.Mode == "unrestricted"
	for _, port := range p.Egress.Ports {
		if port == 443 {
			portsOK = true
		}
	}
	err = skip
	if portsOK && (p.Egress.ACL == "hardened" || p.Egress.ACL == "plugin_default") {
		err = connect(plan, users, policy)
	}
	report("Авторизованный HTTPS CONNECT через Direct", err)
	if ufw == "true" && probe("ufw") == nil {
		report(fmt.Sprintf("UFW TCP/%d", p.Server.Port), probe("tcp"))
		if p.Server.HTTP3 {
			report(fmt.Sprintf("UFW UDP/%d", p.Server.Port), probe("udp"))
		}
	}
	if failures != 0 {
		return fmt.Errorf("ошибок: %d. Проверьте journalctl -u naiveproxy-caddy -u naiveproxy-panel -u naiveproxy-manager-bridge", failures)
	}
	fmt.Println("Проверка завершена.")
	return nil
}
