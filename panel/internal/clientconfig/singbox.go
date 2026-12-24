package clientconfig

import (
	"encoding/json"
	"net"
	"strings"
)

// SingBox builds the mobile subscription. Routing policy is supplied by the
// caller, while protocol fields and the refresh exception live here.
func (profile Profile) SingBox(directDNS, proxyDNS, tlsName string, apply func(map[string]any)) (string, error) {
	server, port := profile.Server, profile.Port
	const outboundTag = "naive-out"
	outbound := profile.Outbound(outboundTag, profile.Options != nil && profile.Options.QUIC)
	outbound["domain_resolver"] = "bootstrap-dns"
	// sing-box GUI clients on iOS need a complete VPN configuration, not
	// merely an outbound definition. The TUN inbound is consumed by the
	// app's NetworkExtension; route.final sends all traffic through Naive.
	result := map[string]any{
		"log": map[string]any{"level": "warn", "timestamp": true},
		"dns": map[string]any{
			"servers": []any{
				map[string]any{"type": "local", "tag": "bootstrap-dns"},
				map[string]any{"type": "udp", "tag": "direct-dns", "server": directDNS, "server_port": 53},
				map[string]any{"type": "https", "tag": "remote-dns", "server": proxyDNS, "server_port": 443, "path": "/dns-query", "tls": map[string]any{"enabled": true, "server_name": tlsName}, "detour": outboundTag},
			},
			"final":    "remote-dns",
			"strategy": "prefer_ipv4",
		},
		"inbounds": []any{
			// Apple NetworkExtension supplies the virtual interface itself, but
			// sing-box still needs supported TUN addressing and route options.
			map[string]any{
				"type": "tun", "tag": "tun-in",
				"address":    []string{"172.19.0.1/30", "fdfe:dcba:9876::1/126"},
				"auto_route": true,
				"stack":      "system",
			},
		},
		"outbounds": []any{
			outbound,
			map[string]any{"type": "direct", "tag": "direct", "domain_resolver": "direct-dns"},
		},
		"route": map[string]any{
			"auto_detect_interface": true,
			"rules": []any{
				map[string]any{"port": 53, "action": "hijack-dns"},
			},
			"final": outboundTag,
		},
	}
	if o := profile.Options; o != nil && o.MTU != 0 {
		result["inbounds"].([]any)[0].(map[string]any)["mtu"] = o.MTU
	}
	if !profile.UOT {
		route := result["route"].(map[string]any)
		route["rules"] = append(route["rules"].([]any), map[string]any{"network": "udp", "action": "reject"})
	}
	apply(result)
	// Subscription refresh is an ordinary HTTPS request made by the client
	// while TUN is active. The server's mandatory ACL denies its own address.
	// Keep the control-plane HTTPS connection direct, even with routing off.
	addSubscriptionDirectRoute(result, server, port)
	encoded, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return "", err
	}
	return string(encoded) + "\n", nil
}

// Match only the configured subscription host and HTTPS TCP port. Never
// exempt an entire DNS suffix or the server's IP range from the proxy ACL.
func addSubscriptionDirectRoute(config map[string]any, server string, port int) {
	const tag = "subscription-direct"
	host := strings.ToLower(strings.TrimSuffix(server, "."))
	match := map[string]any{"network": "tcp", "port": port, "action": "route", "outbound": tag}
	if ip := net.ParseIP(host); ip != nil {
		bits := "/128"
		if ip.To4() != nil {
			bits = "/32"
		}
		match["ip_cidr"] = []string{ip.String() + bits}
	} else {
		match["domain"] = []string{host}
		dns := config["dns"].(map[string]any)
		rules, _ := dns["rules"].([]any)
		dns["rules"] = append([]any{map[string]any{"domain": []string{host}, "action": "route", "server": "bootstrap-dns"}}, rules...)
	}
	outbounds := config["outbounds"].([]any)
	config["outbounds"] = append(outbounds, map[string]any{"type": "direct", "tag": tag, "domain_resolver": "bootstrap-dns"})
	route := config["route"].(map[string]any)
	rules := route["rules"].([]any)
	index := len(rules)
	sniffed := false
	for i, raw := range rules {
		rule := raw.(map[string]any)
		if rule["action"] == "sniff" {
			sniffed = true
		}
		// Keep DNS interception and the mandatory BitTorrent reject first.
		// Insert before generic resolution, the administrator table, or the
		// default UDP rejection in a profile with routing disabled.
		if rule["action"] == "resolve" || (rule["action"] == "reject" && rule["network"] == "udp") {
			index = i
			break
		}
	}
	extra := []any{}
	if !sniffed && net.ParseIP(host) == nil {
		// When general sniffing is disabled, identify only TLS on this port.
		extra = append(extra, map[string]any{"network": "tcp", "port": port, "action": "sniff", "sniffer": []string{"tls"}})
	}
	extra = append(extra, match)
	updated := append([]any{}, rules[:index]...)
	updated = append(updated, extra...)
	route["rules"] = append(updated, rules[index:]...)
}
