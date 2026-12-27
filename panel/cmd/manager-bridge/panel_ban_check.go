package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const panelJailRepair = " Выполните sudo naiveproxy-manager --repair-fail2ban"

// Keep these in sync with panel_fail2ban_files in the standalone installer.
var panelRuleFiles = []struct{ path, digest string }{
	{"jail.d/naiveproxy-panel.local", "cc47c010b63b07624f5c60158a99d6a3a3aaebd63b5a3e840420f61cfd0822bd"},
	{"filter.d/naiveproxy-panel.conf", "77f06c65c435c3ff9701929093fa67b73165bdf1247c7a62db5d76bb2f7913a4"},
	{"action.d/naiveproxy-panel.conf", "4195a89c2af0e087d01244406133f96adeb64390de0a798c09522cb43a4c8c0d"},
	{"action.d/naiveproxy-panel.py", "39a8fee31fefd6a5ce57c4239322baf072a36c8e5c36803c45ec8780d4128e3e"},
}

func checkPanelJail() (string, string) {
	const client = "/usr/bin/fail2ban-client"
	if _, err := os.Stat(client); err != nil {
		return "error", "Не найден fail2ban-client." + panelJailRepair
	}
	for _, rule := range panelRuleFiles {
		path := filepath.Join("/etc/fail2ban", rule.path)
		fi, err := os.Lstat(path)
		if err != nil || !fi.Mode().IsRegular() || fi.Size() > 65536 {
			return "error", "Отсутствует или недоступен файл " + rule.path + "." + panelJailRepair
		}
		raw, err := os.ReadFile(path)
		if err != nil || fmt.Sprintf("%x", sha256.Sum256(raw)) != rule.digest {
			return "error", "Изменён файл " + rule.path + "." + panelJailRepair
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return verifyPanelRules(func(key string) (string, error) {
		args := []string{"get", "naiveproxy-panel"}
		if strings.HasPrefix(key, "action") && key != "actions" {
			args = append(args, "action", "naiveproxy-panel")
		}
		out, err := exec.CommandContext(ctx, client, append(args, key)...).Output()
		return strings.TrimSpace(string(out)), err
	})
}

func verifyPanelRules(get func(string) (string, error)) (string, string) {
	const action = "/usr/bin/python3 -I /etc/fail2ban/action.d/naiveproxy-panel.py "
	for _, rule := range []struct{ key, want string }{
		{"maxretry", "5"}, {"findtime", "600"}, {"bantime", "3600"},
		{"bantime.increment", "true"}, {"bantime.maxtime", "86400"},
		{"journalmatch", "_SYSTEMD_UNIT=naiveproxy-panel.service _TRANSPORT=stdout"},
		{"failregex", "NP_PANEL_AUTH_FAILED ip="},
		{"actions", "naiveproxy-panel"},
		{"actionban", action + "ban <ip> <bantime>"},
		{"actionprolong", action + "ban <ip> <bantime>"},
		{"actionunban", action + "unban <ip>"},
	} {
		got, err := get(rule.key)
		if err != nil {
			return "error", "Fail2ban не подтвердил параметр " + rule.key + " для naiveproxy-panel." + panelJailRepair
		}
		ok := got == rule.want
		switch rule.key {
		case "actions":
			lines := strings.Split(got, "\n")
			ok = strings.TrimSpace(lines[len(lines)-1]) == rule.want
		case "bantime.increment":
			ok = strings.EqualFold(got, rule.want) || got == "1"
		case "journalmatch", "failregex":
			ok = strings.Contains(got, rule.want)
		}
		if !ok {
			return "error", "В активных правилах naiveproxy-panel отличается " + rule.key + "." + panelJailRepair
		}
	}
	return "ok", "naiveproxy-panel активен. После 5 ошибок за 10 минут вход блокируется на час, при повторных нарушениях — до суток."
}
