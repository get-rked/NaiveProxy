package main

import (
	"net/netip"
	"path/filepath"
)

// Construct an effective policy for the subscription, leaving stored preferences
// and client-side direct/bootstrap resolvers untouched.
func (b bridge) egressDNS(p clientRouting) (clientRouting, error) {
	if err := p.validateDNS(); err != nil {
		return p, err
	}
	if b.policyFile == "" {
		return p, nil
	}
	draft, _, err := readOutbound(filepath.Join(filepath.Dir(b.policyFile), "outbounds.json"))
	if err != nil {
		return p, err
	}
	c := draft.Config
	if c.SourceIPv4 != "off" && c.SourceIPv6 != "off" {
		return p, nil
	}
	p.preferIPv6 = c.SourceIPv4 == "off"
	// Do not infer a provider from a custom TLS name or change its identity.
	for _, pair := range [][2]string{
		{"1.1.1.1", "2606:4700:4700::1111"},
		{"1.0.0.1", "2606:4700:4700::1001"},
		{"8.8.8.8", "2001:4860:4860::8888"},
		{"8.8.4.4", "2001:4860:4860::8844"},
		{"9.9.9.9", "2620:fe::fe"},
		{"149.112.112.112", "2620:fe::9"},
	} {
		if p.ProxyDNS != pair[0] && p.ProxyDNS != pair[1] {
			continue
		}
		if p.ProxyDNSTLSName != "" && p.ProxyDNSTLSName != (clientRouting{ProxyDNS: p.ProxyDNS}).proxyDNSTLSName() {
			break
		}
		p.ProxyDNS = pair[0]
		if p.preferIPv6 {
			p.ProxyDNS = pair[1]
		}
		break
	}
	addr, _ := netip.ParseAddr(p.ProxyDNS)
	p.dnsFamilyMismatch = addr.Is6() != p.preferIPv6
	return p, nil
}
