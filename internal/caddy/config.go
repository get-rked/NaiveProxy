package caddy

import (
	"fmt"
	"net"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

var (
	dnsLabel = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)
	usernamePattern = regexp.MustCompile(`^[a-zA-Z0-9_.@-]{3,64}$`)
)

type Credential struct {
	Username string
	Password string
}

type Config struct {
	Domain      string
	ProbeDomain string
	Port        int
	AdminPort   int
	Users       []Credential
	TLSCertPath string
	TLSKeyPath string
	TrafficLogPath string
}

func Render(cfg Config) (string, error) {
	domain := strings.ToLower(strings.TrimSpace(cfg.Domain))
	if err := validateDomain(domain); err != nil {
		return "", fmt.Errorf("домен подключения: %w", err)
	}
	probe := strings.ToLower(strings.TrimSpace(cfg.ProbeDomain))
	if err := validateDomain(probe); err != nil {
		return "", fmt.Errorf("домен probe resistance: %w", err)
	}
	if cfg.Port < 1 || cfg.Port > 65535 {
		return "", fmt.Errorf("порт подключения должен быть от 1 до 65535")
	}
	if cfg.AdminPort < 1 || cfg.AdminPort > 65535 || cfg.AdminPort == cfg.Port {
		return "", fmt.Errorf("некорректный порт административного API Caddy")
	}
	if len(cfg.Users) == 0 {
		return "", fmt.Errorf("нельзя создавать прокси без пользователей")
	}
	seen := make(map[string]struct{}, len(cfg.Users))
	var b strings.Builder
	fmt.Fprintf(&b, "{\n\tadmin 127.0.0.1:%d\n}\n\n", cfg.AdminPort)
	fmt.Fprintf(&b, ":%d, %s, %s {\n", cfg.Port, domain, probe)
if ((cfg.TLSCertPath == "") != (cfg.TLSKeyPath == "")) { return "", fmt.Errorf("нужно указать оба пути TLS certificate и key") }
if cfg.TLSCertPath != "" {
 if !filepath.IsAbs(cfg.TLSCertPath) || !filepath.IsAbs(cfg.TLSKeyPath) { return "", fmt.Errorf("пути TLS должны быть абсолютными") }
 fmt.Fprintf(&b, "\ttls %s %s\n", strconv.Quote(cfg.TLSCertPath), strconv.Quote(cfg.TLSKeyPath))
}
b.WriteString("\troute {\n\t\tforward_proxy {\n")
	for _, user := range cfg.Users {
		if !usernamePattern.MatchString(user.Username) || strings.Contains(user.Username, ":") {
			return "", fmt.Errorf("недопустимый логин %q", user.Username)
		}
		if _, ok := seen[strings.ToLower(user.Username)]; ok {
			return "", fmt.Errorf("повторяющийся логин %q", user.Username)
		}
		seen[strings.ToLower(user.Username)] = struct{}{}
		if len(user.Password) < 12 || len(user.Password) > 1024 {
			return "", fmt.Errorf("пароль пользователя %q должен содержать от 12 до 1024 байт", user.Username)
		}
		fmt.Fprintf(&b, "\t\t\tbasic_auth %s %s\n", strconv.Quote(user.Username), strconv.Quote(user.Password))
	}
	fmt.Fprintf(&b, "\t\t\tprobe_resistance %s\n", probe)
	if cfg.TrafficLogPath != "" { if !filepath.IsAbs(cfg.TrafficLogPath) { return "", fmt.Errorf("путь traffic log должен быть абсолютным") }; fmt.Fprintf(&b, "\t\t\ttraffic_log %s\n", strconv.Quote(cfg.TrafficLogPath)) }
	b.WriteString("\t\t\thide_ip\n\t\t\thide_via\n\t\t\tports 80 443\n")
	b.WriteString("\t\t}\n\t}\n}\n")
	return b.String(), nil
}

func validateDomain(domain string) error {
	if domain == "" || len(domain) > 253 || net.ParseIP(domain) != nil {
		return fmt.Errorf("ожидалось DNS-имя, а не IP-адрес")
	}
	for _, label := range strings.Split(domain, ".") {
		if !dnsLabel.MatchString(label) {
			return fmt.Errorf("недопустимое DNS-имя")
		}
	}
	return nil
}
