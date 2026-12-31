package manager

import (
	"naiveproxy-panel/internal/accounts"
	"naiveproxy-panel/internal/clientconfig"

	"encoding/json"
	"fmt"
	"net/netip"
	"os"
	"regexp"
	"strconv"
	"strings"
)

func basePath(path string) error {
	base, err := currentBasePath(path)
	if err == nil {
		fmt.Println(base)
	}
	return err
}

func currentBasePath(path string) (string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	matches := regexp.MustCompile(`(?m)^\s*handle_path "/([A-Za-z0-9_-]{32,64})/\*" \{\s*$`).FindAllSubmatch(raw, 2)
	if len(matches) != 1 {
		return "", invalid
	}
	return string(matches[0][1]), nil
}

// Preserve unrelated settings (including extensions from a newer release).
// Port 80 belongs to HTTP redirects and ACME, 8787 to the loopback panel.
func ValidListenPort(port int) bool {
	return port > 0 && port <= 65535 && port != 80 && port != 8787
}

func connectionPlan(a []string) error {
	if (len(a) != 6 && len(a) != 8 && len(a) != 9 && len(a) != 10) || !domain(a[2]) || !domain(a[3]) || a[2] == a[3] {
		return invalid
	}
	h3, err := strconv.ParseBool(a[4])
	if err != nil {
		return invalid
	}
	raw, err := os.ReadFile(a[0])
	if err != nil {
		return err
	}
	var doc, server, privacy map[string]json.RawMessage
	if json.Unmarshal(raw, &doc) != nil || json.Unmarshal(doc["server"], &server) != nil || json.Unmarshal(doc["privacy"], &privacy) != nil || server == nil || privacy == nil {
		return invalid
	}
	addrs := strings.Fields(a[5])
	if len(addrs) > 2 {
		return invalid
	}
	for _, addr := range addrs {
		ip, err := netip.ParseAddr(addr)
		if err != nil || ip.Zone() != "" {
			return invalid
		}
	}
	server["domain"], _ = json.Marshal(a[2])
	server["http3"], _ = json.Marshal(h3)
	if len(a) == 10 {
		port, err := strconv.Atoi(a[9])
		if err != nil || !ValidListenPort(port) {
			return invalid
		}
		server["listen_port"], _ = json.Marshal(port)
	}
	if len(a) >= 9 && a[8] != "" {
		client, err := clientconfig.ParseOptions(a[8], h3)
		if err != nil {
			return invalid
		}
		server["client"], _ = json.Marshal(client)
	} else if !h3 && server["client"] != nil && string(server["client"]) != "null" {
		var client clientconfig.Options
		if json.Unmarshal(server["client"], &client) != nil {
			return invalid
		}
		client.QUIC = false
		server["client"], _ = json.Marshal(client)
	}
	if len(a) >= 8 {
		for i, key := range []string{"uot", "tfo"} {
			if a[i+6] != "true" && a[i+6] != "false" {
				return invalid
			}
			server[key] = json.RawMessage(a[i+6])
		}
	}
	server["protected_addresses"], _ = json.Marshal(addrs)
	privacy["probe_secret"], _ = json.Marshal(a[3])
	doc["server"], err = json.Marshal(server)
	if err != nil {
		return err
	}
	doc["privacy"], err = json.Marshal(privacy)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(a[1], append(data, '\n'), 0600)
}

func panelStatus(plan, users, path string) error {
	p, err := readPlan(plan)
	if err != nil {
		return err
	}
	records, err := accounts.Read(users)
	if err != nil {
		return err
	}
	names := make([]string, 0, len(records))
	for _, record := range records {
		names = append(names, record[0])
	}
	protocols := []string{"http2"}
	if p.Server.HTTP3 {
		protocols = append(protocols, "http3")
	}
	data := fields{
		"server":           fields{"domain": p.Server.Domain, "http3": p.Server.HTTP3, "uot": p.Server.UOT, "client": p.Server.Client, "tfo": p.Server.TFO == nil || *p.Server.TFO, "listen_port": p.Server.Port},
		"connections":      []fields{{"id": "primary", "name": "Основное подключение", "domain": p.Server.Domain, "probe_domain": p.Privacy.Probe, "port": p.Server.Port, "protocols": protocols}},
		"users_configured": len(names) > 0, "user_count": len(names), "usernames": names,
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(raw, '\n'), 0600)
}
