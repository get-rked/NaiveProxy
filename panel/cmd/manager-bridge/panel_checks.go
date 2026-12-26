package main

import (
	"naiveproxy-panel/internal/manager"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Check the deployed managed site rather than inferring renewal from an issuer.
func (b bridge) renewalCheck() (string, string) {
	dir := filepath.Join(b.installRoot, "config")
	var cfg struct {
		Server struct {
			Domain string
			Port   int `json:"listen_port"`
		}
		Privacy struct {
			Probe string `json:"probe_secret"`
		}
		TLS struct{ Mode string }
	}
	if readJSONFile(filepath.Join(dir, "settings.json"), 1<<20, &cfg) != nil {
		return "error", "Не удалось прочитать режим TLS."
	}
	raw, err := os.ReadFile(filepath.Join(dir, "Caddyfile"))
	if err != nil {
		return "error", "Не удалось прочитать конфигурацию Caddy."
	}
	return renewalMode(cfg.TLS.Mode, cfg.Server.Domain, cfg.Privacy.Probe, string(raw), cfg.Server.Port)
}
func renewalMode(mode, domain, probe, config string, port int) (string, string) {
	if !manager.ValidListenPort(port) {
		return "error", "Недопустимый порт TLS."
	}
	portOK := port == 443
	if !validConnectionDomain(domain) || !validConnectionDomain(probe) || strings.EqualFold(domain, probe) {
		return "error", "Не заданы два разных домена для TLS."
	}
	site := false
	for _, line := range strings.Split(config, "\n") {
		line = strings.TrimSpace(line)
		if line == "https_port "+strconv.Itoa(port) {
			portOK = true
		}
		if line == ":"+strconv.Itoa(port)+", "+domain+", "+probe+" {" {
			site = true
		}
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		if f[0] == "auto_https" && (f[1] == "off" || f[1] == "disable_certs") {
			return "error", "Автоматическое управление сертификатами отключено в Caddy."
		}
		if f[0] == "tls" && len(f) >= 3 && mode == "acme" {
			return "error", "Вместо ACME в Caddyfile указаны файлы сертификата. Проверьте режим TLS."
		}
	}
	if !site || !portOK {
		return "error", "Проверьте оба имени в блоке сайта Caddyfile."
	}
	switch mode {
	case "acme":
		return "ok", "Для обоих доменов включено автопродление через ACME. Проверена конфигурация Caddyfile."
	case "existing":
		return "warning", "Подключены файлы сертификата. Проверьте внешнее продление, обновление управляемой копии и перезапуск Caddy."
	default:
		return "warning", "Режим выпуска сертификатов не определён."
	}
}

func (b bridge) profileCheck() (string, string) {
	snapshot, err := b.readSnapshot()
	if err != nil || !snapshot.Server.Client.Valid(snapshot.Server.HTTP3) {
		return "error", "Проверьте параметры HTTP/3, MTU и Keep Alive."
	}
	policy, err := b.readClientRouting()
	if err != nil {
		return "error", "Не удалось прочитать клиентские правила."
	}
	policy, err = b.egressDNS(policy)
	if err != nil {
		return "error", "Не удалось прочитать параметры исходящей сети."
	}
	if policy.dnsFamilyMismatch {
		return "warning", "Семейство адреса Proxy DNS отключено для Direct. Укажите совместимый адрес DNS или проверьте маршрут через туннель."
	}
	_, err = compileSubscription("naive+https://preview:example@proxy.invalid:443", policy, snapshot.Server.UOT, snapshot.Server.TFO, snapshot.Server.Client)
	if err != nil {
		return "error", "Не удалось собрать тестовую подписку. Проверьте DNS и правила."
	}
	transport := "HTTP/2"
	if snapshot.Server.Client != nil && snapshot.Server.Client.QUIC {
		transport = "HTTP/3"
	}
	udp := "UoT выключен"
	if snapshot.Server.UOT {
		udp = "UoT v2 включён"
	}
	return "ok", "Тестовая подписка сформирована · " + transport + " · " + udp + " · Proxy DNS " + policy.ProxyDNS + "."
}
func (b bridge) integrityCheck() (string, string) {
	dir := filepath.Join(b.installRoot, "config")
	if manager.VerifyPanelResources(dir, b.statusFile, b.clientsDir) != nil {
		return "error", "Состояние файлов не совпадает с манифестом или файл недоступен. Запустите консольную диагностику."
	}
	return "ok", "Настройки, пользователи, Caddyfile и статус панели совпадают с манифестом."
}
