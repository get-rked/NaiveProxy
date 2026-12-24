package main

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"sort"
	"strings"
	"time"
)

// Resolve on the panel side. The privileged bridge has loopback-only networking.
func resolveIPs(ctx context.Context, domain string) []string {
	if !validDNSName(domain) {
		return []string{}
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", domain)
	if err != nil {
		return []string{}
	}
	return normalizedAddresses(ips)
}
func normalizedAddresses(ips []netip.Addr) []string {
	seen := map[netip.Addr]bool{}
	for _, ip := range ips {
		if ip.IsValid() {
			seen[ip.Unmap()] = true
		}
	}
	unique := make([]netip.Addr, 0, len(seen))
	for ip := range seen {
		unique = append(unique, ip)
	}
	sort.Slice(unique, func(i, j int) bool { return unique[i].Less(unique[j]) })
	result := make([]string, 0, len(unique))
	for _, ip := range unique {
		result = append(result, ip.String())
	}
	return result
}
func resolvePair(ctx context.Context, domain, probe string) ([]string, []string) {
	ch := make(chan []string, 1)
	go func() { ch <- resolveIPs(ctx, probe) }()
	primary := resolveIPs(ctx, domain)
	return primary, <-ch
}
func tlsHealth(d connectionDiagnostics) (string, string) {
	if !d.TLSValid {
		return "error", d.Domain + " · " + d.Error
	}
	level := "ok"
	if d.DaysRemaining <= 14 {
		level = "warning"
	}
	expiry, err := time.Parse(time.RFC3339, d.NotAfter)
	if err != nil {
		return "error", "Не удалось определить срок действия TLS."
	}
	detail := fmt.Sprintf("%s · до %s UTC · осталось %d дн.", d.Domain, expiry.UTC().Format("02.01.2006 15:04"), d.DaysRemaining)
	if level == "warning" {
		detail += " Проверьте продление и журнал Caddy."
	}
	return level, detail
}

type exitObservation struct {
	Online, Testing bool
	Checked         int64
}

func exitHealth(rows map[string]exitObservation, now int64) (string, string) {
	if len(rows) == 0 {
		return "skipped", "Нет выходов для проверки."
	}
	if direct, ok := rows["direct"]; ok && !direct.Testing && direct.Checked == 0 {
		delete(rows, "direct")
		if len(rows) == 0 {
			return "skipped", "Доступен только Direct. Проверка выхода ещё не запускалась."
		}
	}
	var ok, failed, stale, pending, unknown int
	for _, r := range rows {
		switch {
		case r.Testing:
			pending++
		case r.Checked <= 0:
			unknown++
		case now-r.Checked > 600 || r.Checked > now+60:
			stale++
		case !r.Online:
			failed++
		default:
			ok++
		}
	}
	level := "ok"
	var notes []string
	for _, item := range []struct {
		label string
		n     int
	}{{"успешно", ok}, {"ошибки", failed}, {"устарели", stale}, {"в работе", pending}, {"без проверки", unknown}} {
		if item.n > 0 {
			notes = append(notes, fmt.Sprintf("%s — %d", item.label, item.n))
		}
	}
	if failed+stale > 0 || (unknown > 0 && ok > 0) {
		level = "warning"
		notes = append(notes, "обновите проверку в серверной маршрутизации")
	} else if ok == 0 {
		level = "skipped"
	}
	return level, "Последние 10 минут · " + strings.Join(notes, ", ")
}
