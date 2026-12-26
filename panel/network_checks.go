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
	DNS4, DNS6      string
	Online, Testing bool
	Checked         int64
}

type diagnosticExit struct {
	Name     string
	Disabled bool
}

func checkEnabledExits(ctx context.Context, exits []diagnosticExit, call func(context.Context, string, any, any) error) (string, string) {
	pending := make(map[string]bool)
	var failed, dns []string
	dnsWarning := false
	for _, e := range exits {
		if e.Disabled || e.Name == "direct" {
			continue
		}
		if ctx.Err() != nil {
			return "error", "Истекло время запуска проверок."
		}
		var accepted bool
		if call(ctx, "outbounds.check", map[string]string{"Name": e.Name}, &accepted) != nil || !accepted {
			failed = append(failed, e.Name)
			continue
		}
		pending[e.Name] = true
	}
	if len(pending)+len(failed) == 0 {
		return "skipped", "Нет включённых внешних подключений."
	}
	passed := 0
	// Caddy marks a probe as testing before acknowledging the command.
	// Never use a previous result while a new probe is in progress.
	tick := time.NewTicker(300 * time.Millisecond)
	defer tick.Stop()
	for len(pending) > 0 {
		var rows map[string]exitObservation
		if call(ctx, "outbounds.status", nil, &rows) != nil {
			return "error", "Не удалось получить результаты проверок от Caddy."
		}
		for name := range pending {
			row := rows[name]
			if row.Testing {
				continue
			}
			delete(pending, name)
			if row.Checked > 0 && row.Online {
				passed++
				if row.DNS4 != "" || row.DNS6 != "" {
					families := []string{}
					if row.DNS4 == "ok" {
						families = append(families, "IPv4")
					}
					if row.DNS6 == "ok" {
						families = append(families, "IPv6")
					}
					if len(families) == 0 {
						dnsWarning = true
						families = append(families, "нет ответа")
					}
					dns = append(dns, name+" — "+strings.Join(families, " и "))
				}
			} else {
				failed = append(failed, name)
			}
		}
		if len(pending) > 0 {
			select {
			case <-ctx.Done():
				return "error", fmt.Sprintf("Истекло время проверки. Без ответа — %d.", len(pending))
			case <-tick.C:
			}
		}
	}
	detail := fmt.Sprintf("Успешно — %d", passed)
	if len(dns) > 0 {
		sort.Strings(dns)
		detail += ". Cloudflare DNS через каскад · " + strings.Join(dns, ", ")
	}
	if len(failed) > 0 {
		return "warning", detail + ". Не прошли проверку — " + strings.Join(failed, ", ")
	}
	if dnsWarning {
		return "warning", detail
	}
	return "ok", detail
}
