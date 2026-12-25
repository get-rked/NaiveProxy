package forwardproxy

import (
	"net"
	"net/netip"
)

// An empty family uses kernel source selection. "off" forbids dialing it.
type sourcePolicy struct{ v4, v6 string }

func (p sourcePolicy) valid(checkLocal bool) bool {
	if p.v4 == "off" && p.v6 == "off" {
		return false
	}
	for i, s := range []string{p.v4, p.v6} {
		if s == "" || s == "off" {
			continue
		}
		ip, err := netip.ParseAddr(s)
		if err != nil || ip.Zone() != "" || ip.Is4In6() || ip.Is4() != (i == 0) || !ip.IsGlobalUnicast() {
			return false
		}
		// At startup a configured address may still be coming up. Keep the
		// binding in place so missing addresses never turn into automatic mode.
		if checkLocal && !assignedSource(ip) {
			return false
		}
	}
	return true
}

func assignedSource(ip netip.Addr) bool {
	interfaces, err := net.Interfaces()
	if err != nil {
		return false
	}
	for _, iface := range interfaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := iface.Addrs()
		for _, addr := range addrs {
			prefix, err := netip.ParsePrefix(addr.String())
			if err == nil && prefix.Addr().Unmap() == ip {
				return true
			}
		}
	}
	return false
}

// The peer is already resolved and ACL checked. For a cascade this is
// the next proxy, whose address family may differ from the final target.
func (p sourcePolicy) bind(d *net.Dialer, network, peer string) error {
	if p == (sourcePolicy{}) {
		return nil
	}
	dst, err := netip.ParseAddrPort(peer)
	if err != nil {
		return noRoute
	}
	source := p.v6
	if dst.Addr().Unmap().Is4() {
		source = p.v4
	}
	if source == "" {
		return nil
	}
	ip := net.ParseIP(source)
	if ip == nil {
		return noRoute
	}
	if network == "udp" {
		d.LocalAddr = &net.UDPAddr{IP: ip}
	} else {
		d.LocalAddr = &net.TCPAddr{IP: ip}
	}
	return nil
}
