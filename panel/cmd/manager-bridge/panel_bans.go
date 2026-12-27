package main

import (
	"context"
	"net"
	"os/exec"
	"strings"
	"time"
)

func panelBanRequest(req request) response {
	fail := response{Error: "panel jail unavailable"}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	const client = "/usr/bin/fail2ban-client"
	const jail = "naiveproxy-panel"
	if req.Operation == "panel-bans.unban" {
		var q struct{ IP string }
		if decodeOutbound(req.Payload, &q) != nil || net.ParseIP(q.IP) == nil {
			return fail
		}
		if err := exec.CommandContext(ctx, client, "set", jail, "unbanip", net.ParseIP(q.IP).String()).Run(); err != nil {
			return fail
		}
	} else if req.Operation != "panel-bans.status" {
		return fail
	}
	out, err := exec.CommandContext(ctx, client, "get", jail, "banip").Output()
	if err != nil {
		return fail
	}
	ips := []string{}
	for _, raw := range strings.Fields(string(out)) {
		ip := net.ParseIP(raw)
		if ip == nil {
			return fail
		}
		ips = append(ips, ip.String())
	}
	return response{OK: true, Data: map[string][]string{"IPs": ips}}
}
