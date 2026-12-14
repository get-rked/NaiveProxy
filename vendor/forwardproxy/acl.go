package forwardproxy

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"
)

// ACLRule describes an ACL rule.
type ACLRule struct {
	Subjects []string `json:"subjects,omitempty"`
	Allow    bool     `json:"allow,omitempty"`
}

type aclDecision uint8

const (
	aclDecisionAllow = iota
	aclDecisionDeny
	aclDecisionNoMatch
)

type aclRule interface {
	tryMatch(ip net.IP, domain string) aclDecision
}

type aclIPRule struct {
	net   net.IPNet
	allow bool
}

func (a *aclIPRule) tryMatch(ip net.IP, domain string) aclDecision {
	if !a.net.Contains(ip) {
		return aclDecisionNoMatch
	}
	if a.allow {
		return aclDecisionAllow
	}
	return aclDecisionDeny
}

type aclDomainRule struct {
	domain            string
	subdomainsAllowed bool
	allow             bool
}

func (a *aclDomainRule) tryMatch(ip net.IP, domain string) aclDecision {
	domain = strings.TrimPrefix(domain, ".")

	if domain == a.domain ||
		a.subdomainsAllowed && strings.HasSuffix(domain, "."+a.domain) {
		if a.allow {
			return aclDecisionAllow
		}
		return aclDecisionDeny
	}
	return aclDecisionNoMatch
}

type aclAllRule struct {
	allow bool
}

func (a *aclAllRule) tryMatch(ip net.IP, domain string) aclDecision {
	if a.allow {
		return aclDecisionAllow
	}
	return aclDecisionDeny
}

func newACLRule(ruleSubject string, allow bool) (aclRule, error) {
	if ruleSubject == "all" {
		return &aclAllRule{allow: allow}, nil
	}
	_, ipNet, err := net.ParseCIDR(ruleSubject)
	if err != nil {
		ip := net.ParseIP(ruleSubject)
		// support specifying just an IP
		if ip.To4() != nil {
			_, ipNet, err = net.ParseCIDR(ruleSubject + "/32")
		} else if ip.To16() != nil {
			_, ipNet, err = net.ParseCIDR(ruleSubject + "/128")
		}
	}
	if err == nil {
		return &aclIPRule{net: *ipNet, allow: allow}, nil
	}

	subdomainsAllowed := false
	if strings.HasPrefix(ruleSubject, `*.`) {
		subdomainsAllowed = true
		ruleSubject = ruleSubject[2:]
	}
	err = isValidDomainLite(ruleSubject)
	if err != nil {
		return nil, errors.New(ruleSubject + " could not be parsed as either IP, IP network, or domain: " + err.Error())
	}
	return &aclDomainRule{domain: ruleSubject, subdomainsAllowed: subdomainsAllowed, allow: allow}, nil
}

// isValidDomainLite shamelessly rejects non-LDH names. returns nil if domains seems valid
func isValidDomainLite(domain string) error {
	for i := 0; i < len(domain); i++ {
		c := domain[i]
		if 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || c == '_' || '0' <= c && c <= '9' ||
			c == '-' || c == '.' {
			continue
		}
		return errors.New("character " + string(c) + " is not allowed")
	}
	sections := strings.Split(domain, ".")
	for _, s := range sections {
		if len(s) == 0 {
			return errors.New("empty section between dots in domain name or trailing dot")
		}
		if len(s) > 63 {
			return errors.New("domain name section is too long")
		}
	}
	return nil
}

 
// Managed forward proxies require an unconditional destination policy before
// administrator ACLs. IPv4-mapped addresses are normalized, not blanket denied.
var hardenedDenyCIDRs = []string{
	"0.0.0.0/8",
	"10.0.0.0/8",
	"100.64.0.0/10",
	"127.0.0.0/8",
	"169.254.0.0/16",
	"172.16.0.0/12",
	"192.0.0.0/24",
	"192.0.2.0/24",
	"192.88.99.0/24",
	"192.168.0.0/16",
	"198.18.0.0/15",
	"198.51.100.0/24",
	"203.0.113.0/24",
	"224.0.0.0/4",
	"240.0.0.0/4",
	"255.255.255.255/32",
	"168.63.129.16/32",
	"::/96",
	"::1/128",
	"64:ff9b::/96",
	"64:ff9b:1::/48",
	"100::/64",
	"100:0:0:1::/64",
	"2001::/32",
	"2001:2::/48",
	"2001:10::/28",
	"2001:db8::/32",
	"2002::/16",
	"3fff::/20",
	"5f00::/16",
	"fc00::/7",
	"fe80::/10",
	"fec0::/10",
	"ff00::/8",
}
// Only documentation/discard/obsolete identity prefixes are optional.
// Private, metadata, benchmark, translation and local addresses remain blocked.
func aclPresetIncludes(preset, cidr string) bool {
	switch cidr {
	case "192.0.2.0/24", "198.51.100.0/24", "203.0.113.0/24", "2001:db8::/32", "3fff::/20":
		return preset != "basic"
	case "100::/64", "100:0:0:1::/64", "2001:10::/28":
		return preset != "basic" && preset != "balanced"
	default:
		return true
	}
}

func validACLPreset(preset string) bool {
	return preset == "" || preset == "basic" || preset == "balanced" || preset == "maximum"
}

var hardenedNetworks = func() map[string][]*net.IPNet {
	networks := make(map[string][]*net.IPNet)
	for _, preset := range []string{"basic", "balanced", "maximum"} {
		for _, value := range hardenedDenyCIDRs {
			if !aclPresetIncludes(preset, value) { continue }
			_, network, err := net.ParseCIDR(value)
			if err != nil { panic(err) }
			networks[preset] = append(networks[preset], network)
		}
	}
	return networks
}()

func canonicalACLHost(host string) string {
	return strings.ToLower(strings.TrimSuffix(host, "."))
}

func hardenedDestinationDenied(ip net.IP, preset string) bool {
	if v4 := ip.To4(); v4 != nil { ip = v4 }
	if ip == nil || !ip.IsGlobalUnicast() { return true }
	networks, ok := hardenedNetworks[preset]
	if !ok { networks = hardenedNetworks["maximum"] }
	for _, network := range networks {
		if network.Contains(ip) { return true }
	}
	return false
}

// Interface addresses are checked at provisioning. The OS egress policy also
// checks local routes dynamically. DNS names cover the managed domains and
// their externally visible addresses (including NAT where DNS is available).
func (h *Handler) prepareProtectedDestinations(ctx context.Context) error {
	h.protectedIPs = make(map[string]bool)
	addrs, err := net.InterfaceAddrs()
	if err != nil { return fmt.Errorf("cannot enumerate local addresses: %w", err) }
	for _, addr := range addrs {
		ip, _, err := net.ParseCIDR(addr.String())
		if err != nil { return fmt.Errorf("cannot parse interface address: %w", err) }
		h.protectedIPs[ip.String()] = true
	}
	for _, host := range h.ProtectedHosts {
		if ip := net.ParseIP(host); ip != nil {
			h.protectedIPs[ip.String()] = true
			continue
		}
		if err := isValidDomainLite(canonicalACLHost(host)); err != nil { return err }
		lookupCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		ips, err := net.DefaultResolver.LookupIPAddr(lookupCtx, host)
		cancel()
		if err != nil {
			// A temporary DNS outage must not prevent the HTTPS listener from
			// starting. The hostname and local interface rules remain enforced.
			h.logger.Warn("could not resolve a protected hostname")
			continue
		}
		for _, addr := range ips { h.protectedIPs[addr.IP.String()] = true }
	}
	return nil
}

func (h Handler) protectedHost(host string) bool {
	for _, blocked := range h.ProtectedHosts {
		if canonicalACLHost(host) == canonicalACLHost(blocked) { return true }
	}
	return false
}

func (h Handler) hardenedIPDenied(ip net.IP) bool {
	return hardenedDestinationDenied(ip, h.ACLPreset) || h.protectedIPs[ip.String()]
}
