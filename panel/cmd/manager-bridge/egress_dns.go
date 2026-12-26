package main

import (
	"errors"
	"net/netip"
	"path/filepath"
	"strings"

	"github.com/oschwald/maxminddb-golang"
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

// A proxy source address constrains the next hop, not the remote exit.
// Match literal resolver addresses like routeTable.choose, including forced users.
func (c outboundConfig) cascadeDNS(user, ip, dir string) bool {
	target := c.Users[user]
	if target == "" {
		target = c.Default
		addr, _ := netip.ParseAddr(ip)
		var country string
		for _, r := range c.Rules {
			if r.Disabled {
				continue
			}
			kind, v, _ := strings.Cut(r.Match, ":")
			if kind == "geo" {
				if country == "" {
					db, err := maxminddb.Open(filepath.Join(dir, "outbound-country.mmdb"))
					if err != nil {
						return false
					}
					var rec struct {
						Country struct {
							Code string `maxminddb:"iso_code"`
						} `maxminddb:"country"`
					}
					err = db.Lookup(addr.AsSlice(), &rec)
					db.Close()
					if err != nil || rec.Country.Code == "" {
						return false
					}
					country = strings.ToLower(rec.Country.Code)
				}
				if country == v {
					target = r.Target
					break
				}
			}
			if kind == "cidr" {
				prefix, err := netip.ParsePrefix(v)
				if err == nil && prefix.Contains(addr) {
					target = r.Target
					break
				}
			}
		}
	}
	names := []string{target}
	for _, g := range c.Groups {
		if g.Name == target {
			names = g.Members
			if g.Mode == "manual" && len(names) > 0 {
				names = names[:1]
			}
			break
		}
	}
	for _, e := range c.Exits {
		if e.Disabled || (e.Type != "naive" && e.Type != "https" && e.Type != "socks5") {
			continue
		}
		for _, name := range names {
			if name == e.Name {
				return true
			}
		}
	}
	return false
}

func (b bridge) egressDNS(p clientRouting) (clientRouting, error) { return b.userEgressDNS(p, "") }

// Select endpoints on a copy. Direct DNS runs on the client, independently of server egress.
func (b bridge) userEgressDNS(p clientRouting, user string) (clientRouting, error) {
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
	resolver := p.ProxyDNS
	if p.PreferProxy6 {
		resolver = p.ProxyDNS6
	}
	if c.cascadeDNS(user, resolver, filepath.Dir(b.policyFile)) {
		if p.PreferProxy6 {
			p.ProxyDNS, p.ProxyDNSTLSName = p.ProxyDNS6, p.ProxyDNS6TLSName
		}
		return p, nil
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
