package forwardproxy

import (
	"bytes"
	"context"
	"golang.org/x/net/dns/dnsmessage"
	"io"
	"net"
	"net/http"
)

// Send a real DNS question through this exit only. Never fall back to the
// host resolver or follow redirects. No client names are sent.
func (t *routeTable) probeDoH(ctx context.Context, e *routeExit, ip string) string {
	q := dnsmessage.Question{Name: dnsmessage.MustNewName("example.com."), Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET}
	m := dnsmessage.Message{Header: dnsmessage.Header{RecursionDesired: true}, Questions: []dnsmessage.Question{q}}
	wire, err := m.Pack()
	if err != nil {
		return "failed"
	}
	tr := &http.Transport{DisableKeepAlives: true, DialContext: func(_ context.Context, _, _ string) (net.Conn, error) {
		return e.connect(ctx, t.handler, net.JoinHostPort(ip, "443"))
	}}
	req, err := http.NewRequestWithContext(ctx, "POST", "https://cloudflare-dns.com/dns-query", bytes.NewReader(wire))
	if err != nil {
		return "failed"
	}
	req.Header.Set("Accept", "application/dns-message")
	req.Header.Set("Content-Type", "application/dns-message")
	resp, err := tr.RoundTrip(req)
	if err != nil {
		return "failed"
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 65536))
	if err != nil || resp.StatusCode != 200 || !validDNSAnswer(data, q) {
		return "failed"
	}
	return "ok"
}

func validDNSAnswer(data []byte, q dnsmessage.Question) bool {
	var m dnsmessage.Message
	if len(data) > 65535 || m.Unpack(data) != nil || !m.Response || m.Truncated || m.ID != 0 || m.RCode != dnsmessage.RCodeSuccess || len(m.Questions) != 1 || m.Questions[0] != q {
		return false
	}
	for _, a := range m.Answers {
		if a.Header.Type == q.Type && a.Header.Name == q.Name && a.Header.Class == q.Class {
			return true
		}
	}
	return false
}
