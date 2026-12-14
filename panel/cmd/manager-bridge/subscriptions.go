package main

import (
	"bytes"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
 "sync"
	"time"
)

var subscriptionMutex sync.Mutex

type subscriptionTokenDocument struct {
	Version int               `json:"version"`
	Tokens  map[string]string `json:"tokens"`
}

func subscriptionPolicyAllows(policy accountPolicy) bool {
	if policy.Disabled {
		return false
	}
	if policy.ExpiresAt == "" {
		return true
	}
	expiresAt, err := time.Parse(time.RFC3339, policy.ExpiresAt)
	return err == nil && time.Now().Before(expiresAt)
}

func (b bridge) readSubscriptionTokens() (subscriptionTokenDocument, error) {
	doc := subscriptionTokenDocument{Version: 1, Tokens: map[string]string{}}
	if b.subscriptionFile == "" {
		return doc, errors.New("subscription storage is not configured")
	}
	info, err := os.Lstat(b.subscriptionFile)
	if errors.Is(err, os.ErrNotExist) {
		return doc, nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm() != 0600 {
		return doc, errors.New("subscription storage is unsafe")
	}
	fd, err := syscall.Open(b.subscriptionFile, syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return doc, err
	}
	file := os.NewFile(uintptr(fd), b.subscriptionFile)
	if file == nil {
		_ = syscall.Close(fd)
		return doc, errors.New("subscription storage could not be opened")
	}
	defer file.Close()
	st, err := file.Stat()
	if err != nil {
		return doc, err
	}
	stat, ok := st.Sys().(*syscall.Stat_t)
	if !ok || (os.Geteuid() == 0 && stat.Uid != 0) || !st.Mode().IsRegular() || st.Mode().Perm() != 0600 {
		return doc, errors.New("subscription storage ownership or permissions are unsafe")
	}
	decoder := json.NewDecoder(io.LimitReader(file, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&doc); err != nil {
		return doc, err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return doc, errors.New("subscription storage has trailing data")
	}
	if doc.Version != 1 || doc.Tokens == nil || len(doc.Tokens) > 500 {
		return doc, errors.New("subscription storage has an invalid schema")
	}
	for username, token := range doc.Tokens {
		if !usernamePattern.MatchString(username) || len(token) != 43 {
			return doc, errors.New("subscription storage contains an invalid entry")
		}
		if _, err := base64.RawURLEncoding.DecodeString(token); err != nil {
			return doc, errors.New("subscription storage contains an invalid token")
		}
	}
	return doc, nil
}

func (b bridge) writeSubscriptionTokens(doc subscriptionTokenDocument) error {
	if b.subscriptionFile == "" {
		return errors.New("subscription storage is not configured")
	}
	dir := filepath.Dir(b.subscriptionFile)
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0022 != 0 {
		return errors.New("subscription storage directory is unsafe")
	}
	tmp, err := os.CreateTemp(dir, ".subscriptions-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if err := tmp.Chmod(0600); err != nil {
		tmp.Close()
		return err
	}
	if os.Geteuid() == 0 {
		if err := tmp.Chown(0, 0); err != nil {
			tmp.Close()
			return err
		}
	}
	if err := json.NewEncoder(tmp).Encode(doc); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(name, b.subscriptionFile); err != nil {
		return err
	}
	dirFD, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer dirFD.Close()
	return dirFD.Sync()
}

func (b bridge) invalidateSubscription(username string) {
	if !usernamePattern.MatchString(username) || b.subscriptionFile == "" {
		return
	}
	doc, err := b.readSubscriptionTokens()
	if err != nil {
		return
	}
	if _, ok := doc.Tokens[username]; !ok {
		return
	}
	delete(doc.Tokens, username)
	_ = b.writeSubscriptionTokens(doc)
}

func (b bridge) subscriptionForUser(req request) response {
	var payload struct {
		Username string `json:"username"`
	}
	decoder := json.NewDecoder(bytes.NewReader(req.Payload))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&payload) != nil || decoder.Decode(new(any)) != io.EOF || !usernamePattern.MatchString(payload.Username) {
		return response{Error: "invalid subscription request"}
	}
	snapshot, err := b.readSnapshot()
	if err != nil {
		return response{Error: "user metadata is unavailable"}
	}
	found := false
	for _, username := range snapshot.Usernames {
		if username == payload.Username {
			found = true
			break
		}
	}
	if !found {
		return response{Error: "user is unavailable"}
	}
	policy, _, err := b.readUserPolicy(payload.Username)
	if err != nil || !subscriptionPolicyAllows(policy) {
		return response{Error: "user is disabled or unavailable"}
	}
	doc, err := b.readSubscriptionTokens()
	if err != nil {
		return response{Error: "subscription storage is unavailable"}
	}
	token := doc.Tokens[payload.Username]
	if token == "" || req.Operation=="users.subscription.rotate" {
		secret := make([]byte, 32)
		if _, err := rand.Read(secret); err != nil {
			return response{Error: "subscription token could not be generated"}
		}
		token = base64.RawURLEncoding.EncodeToString(secret)
		doc.Tokens[payload.Username] = token
		if err := b.writeSubscriptionTokens(doc); err != nil {
			return response{Error: "subscription token could not be saved"}
		}
	}
	return response{OK: true, Data: map[string]string{"token": token}}
}

func (b bridge) subscriptionContent(req request) response {
	var payload struct {
		Token string `json:"token"`
		Format string `json:"format,omitempty"`
	}
	decoder := json.NewDecoder(bytes.NewReader(req.Payload))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&payload) != nil || decoder.Decode(new(any)) != io.EOF || len(payload.Token) != 43 || (payload.Format != "" && payload.Format != "uri" && payload.Format != "sing-box" && payload.Format != "sing-box-1.14") {
		return response{Error: "invalid subscription token"}
	}
	if _, err := base64.RawURLEncoding.DecodeString(payload.Token); err != nil {
		return response{Error: "invalid subscription token"}
	}
	doc, err := b.readSubscriptionTokens()
	if err != nil {
		return response{Error: "subscription is unavailable"}
	}
	username := ""
	for candidate, token := range doc.Tokens {
		if subtle.ConstantTimeCompare([]byte(token), []byte(payload.Token)) == 1 {
			username = candidate
		}
	}
	if username == "" {
		return response{Error: "subscription is unavailable"}
	}
	snapshot, err := b.readSnapshot()
	if err != nil {
		return response{Error: "subscription is unavailable"}
	}
	found := false
	for _, candidate := range snapshot.Usernames {
		if candidate == username {
			found = true
			break
		}
	}
	if !found {
		return response{Error: "subscription is unavailable"}
	}
	policy, _, err := b.readUserPolicy(username)
	if err != nil || !subscriptionPolicyAllows(policy) {
		return response{Error: "subscription is unavailable"}
	}
	result := b.userClientBundle(request{Operation: "users.clients", Payload: json.RawMessage(`{"username":` + quoteJSON(username) + `}`)})
	if !result.OK {
		return response{Error: "subscription is temporarily unavailable"}
	}
	raw, err := json.Marshal(result.Data)
	if err != nil {
		return response{Error: "subscription is temporarily unavailable"}
	}
	var bundle userClientBundle
	if err := json.Unmarshal(raw, &bundle); err != nil || bundle.NaiveLink == "" || bundle.ShadowrocketLink == "" {
		return response{Error: "subscription is temporarily unavailable"}
	}
	if payload.Format == "sing-box" || payload.Format == "sing-box-1.14" {
		policy, err := b.readClientRouting()
		if err != nil { return response{Error: "routing settings unavailable"} }
		content, err := singBoxSubscriptionWithRouting(bundle.NaiveLink, policy)
		if err != nil {
			return response{Error: "subscription is temporarily unavailable"}
		}
		return response{OK: true, Data: map[string]string{"content": content}}
	}
	return response{OK: true, Data: map[string]string{"content": bundle.NaiveLink + "\n" + bundle.ShadowrocketLink + "\n"}}
}

func singBoxSubscription(rawLink string) (string, error) {
	return singBoxSubscriptionWithRouting(rawLink, defaultClientRouting())
}

func singBoxSubscriptionWithRouting(rawLink string, routing clientRouting) (string, error) {
	if err:=routing.validateDNS();err!=nil{return "",err}
	parsed, err := url.Parse(strings.TrimSpace(rawLink))
	if err != nil || parsed.Scheme != "naive+https" || parsed.User == nil || parsed.Hostname() == "" {
		return "", errors.New("invalid NaiveProxy URI")
	}
	username := parsed.User.Username()
	password, ok := parsed.User.Password()
	if !ok || username == "" || password == "" || parsed.RawQuery != "" {
		return "", errors.New("invalid NaiveProxy credentials")
	}
	port := 443
	if value := parsed.Port(); value != "" {
		port, err = strconv.Atoi(value)
		if err != nil || port < 1 || port > 65535 {
			return "", errors.New("invalid NaiveProxy port")
		}
	}
	server := parsed.Hostname()
	const outboundTag = "naive-out"
	outbound := map[string]any{
		"type": "naive",
		"tag": outboundTag,
		"server": server,
		"server_port": port,
		"username": username,
		"password": password,
		"insecure_concurrency": 0,
		"extra_headers": map[string]string{"User-Agent": "sing-box"},
		"quic": false,
		"domain_resolver": "bootstrap-dns",
		"tls": map[string]any{"enabled": true, "server_name": server},
	}
	// sing-box GUI clients on iOS need a complete VPN configuration, not
	// merely an outbound definition. The TUN inbound is consumed by the
	// app's NetworkExtension; route.final sends all traffic through Naive.
	result := map[string]any{
		"log": map[string]any{"level": "warn", "timestamp": true},
		"dns": map[string]any{
			"servers": []any{
				map[string]any{"type": "local", "tag": "bootstrap-dns"},
                map[string]any{"type": "udp", "tag": "direct-dns", "server": routing.DirectDNS, "server_port": 53},
				map[string]any{"type": "https", "tag": "remote-dns", "server": routing.ProxyDNS, "server_port": 443, "path": "/dns-query", "tls": map[string]any{"enabled": true, "server_name": routing.proxyDNSTLSName()}, "detour": outboundTag},
			},
			"final": "remote-dns",
			"strategy": "prefer_ipv4",
		},
		"inbounds": []any{
			// Apple NetworkExtension supplies the virtual interface itself, but
			// sing-box still needs supported TUN addressing and route options.
			map[string]any{
				"type": "tun", "tag": "tun-in",
				"address": []string{"172.19.0.1/30", "fdfe:dcba:9876::1/126"},
				"auto_route": true,
				"stack": "system",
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
				map[string]any{"network": "udp", "action": "reject"},
			},
			"final": outboundTag,
		},
	}
	applyClientRouting(result, routing)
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
		if ip.To4() != nil { bits = "/32" }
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
		if rule["action"] == "sniff" { sniffed = true }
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

func quoteJSON(value string) string {
	encoded, _ := json.Marshal(value)
	return string(encoded)
}
