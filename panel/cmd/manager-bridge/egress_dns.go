package main

import (
	"errors"
	"net/netip"
	"path/filepath"
	"strings"
)

func (p *clientRouting) validateIPv6DNS() error {
	if p.DirectDNS6 == "" {
		p.DirectDNS6 = "2a02:6b8::feed:ff"
	}
	for _, field := range []*string{&p.DirectDNS6, &p.ProxyDNS6} {
		if field == &p.ProxyDNS6 && *field == "" && !p.PreferProxy6 && p.ProxyDNS6TLSName == "" {
			continue
		}
		ip, err := netip.ParseAddr(strings.TrimSpace(*field))
		if err != nil || !ip.Is6() || ip.Is4In6() || ip.Zone() != "" || ip.IsMulticast() || ip.IsUnspecified() {
			return errors.New("invalid IPv6 DNS address")
		}
		if field == &p.ProxyDNS6 && (!ip.IsGlobalUnicast() || ip.IsPrivate()) {
			return errors.New("proxy DNS must be public")
		}
		*field = ip.String()
	}
	p.ProxyDNS6TLSName = strings.ToLower(strings.TrimSpace(p.ProxyDNS6TLSName))
	if name := p.ProxyDNS6TLSName; name != "" && (len(name) > 253 || !routingDomain.MatchString(name)) {
		return errors.New("invalid IPv6 DNS TLS name")
	}
	return nil
}

// Select endpoints on a copy. Direct DNS runs on the client, independently of server egress.
func (b bridge) egressDNS(p clientRouting) (clientRouting, error) {
	if err := p.validateDNS(); err != nil {
		return p, err
	}
	if p.UseDirect6 {
		p.DirectDNS = p.DirectDNS6
	}
	var c outboundConfig
	if b.policyFile != "" {
		draft, _, err := readOutbound(filepath.Join(filepath.Dir(b.policyFile), "outbounds.json"))
		if err != nil {
			return p, err
		}
		c = draft.Config
	}
	p.preferIPv6 = c.SourceIPv4 == "off"
	if p.ProxyDNS6 != "" && (p.preferIPv6 || (p.PreferProxy6 && c.SourceIPv6 != "off")) {
		p.ProxyDNS, p.ProxyDNSTLSName = p.ProxyDNS6, p.ProxyDNS6TLSName
		return p, nil
	}
	if c.SourceIPv4 != "off" && c.SourceIPv6 != "off" {
		return p, nil
	}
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
