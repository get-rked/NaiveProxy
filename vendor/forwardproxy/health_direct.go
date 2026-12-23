package forwardproxy

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"net"
	"net/http"
	"sync"
	"time"
)

const healthHeader = "X-Naiveproxy-Health"

type directHealthKey struct{}

// The root-only control socket issues a short-lived single-use capability.
// The capability changes only egress selection, never authentication or ACLs.
type healthGrant struct {
	mu      sync.Mutex
	entries [16]healthTicket
}
type healthTicket struct {
	token, user string
	until       time.Time
}

func (g *healthGrant) issue(user string) string {
	if user == "" {
		return ""
	}
	var key [32]byte
	if _, err := rand.Read(key[:]); err != nil {
		return ""
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	now := time.Now()
	for i, t := range g.entries {
		if !now.Before(t.until) {
			token := hex.EncodeToString(key[:])
			g.entries[i] = healthTicket{token, user, now.Add(25 * time.Second)}
			return token
		}
	}
	return ""
}
func (g *healthGrant) consume(r *http.Request, target, user, token string) bool {
	if r.Method != http.MethodConnect || r.TLS == nil || target != "example.com:443" || r.Host != target || len(token) != 64 || user == "" {
		return false
	}
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil || !net.ParseIP(ip).IsLoopback() {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	for i, t := range g.entries {
		if user == t.user && time.Now().Before(t.until) && subtle.ConstantTimeCompare([]byte(token), []byte(t.token)) == 1 {
			g.entries[i] = healthTicket{}
			return true
		}
	}
	return false
}
