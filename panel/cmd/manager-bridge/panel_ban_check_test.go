package main

import (
	"errors"
	"strings"
	"testing"
)

func TestPanelJailDiagnostics(t *testing.T) {
	const prefix = "/usr/bin/python3 -I /etc/fail2ban/action.d/naiveproxy-panel.py "
	values := map[string]string{
		"maxretry": "5", "findtime": "600", "bantime": "3600",
		"bantime.increment": "True", "bantime.maxtime": "86400",
		"actions": "The jail naiveproxy-panel has the following actions:\nnaiveproxy-panel",
		"actionban": prefix + "ban <ip> <bantime>",
		"actionprolong": prefix + "ban <ip> <bantime>",
		"actionunban": prefix + "unban <ip>",
		"journalmatch": "Current match filter:\n_SYSTEMD_UNIT=naiveproxy-panel.service _TRANSPORT=stdout",
		"failregex": "NP_PANEL_AUTH_FAILED ip=(?P<ip4>...)",
	}
	read := func(key string) (string, error) { return values[key], nil }
	if status, detail := verifyPanelRules(read); status != "ok" {
		t.Fatal(detail)
	}
	for key, saved := range values {
		values[key] = "unexpected private content"
		status, detail := verifyPanelRules(read)
		if status != "error" || !strings.Contains(detail, key) || strings.Contains(detail, "private") {
			t.Fatal(key, detail)
		}
		values[key] = saved
	}
	if status, _ := verifyPanelRules(func(string) (string, error) {
		return "", errors.New("offline")
	}); status != "error" {
		t.Fatal("inactive jail accepted")
	}
}
