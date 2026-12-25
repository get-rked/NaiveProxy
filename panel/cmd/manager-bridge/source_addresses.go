package main

import (
	"net"
	"net/netip"
	"sort"
)

type sourceAddress struct {
	IP     string `json:"ip"`
	Device string `json:"device"`
	Family int    `json:"family"`
}

func availableSources() []sourceAddress {
	result := []sourceAddress{}
	seen := map[netip.Addr]bool{}
	interfaces, _ := net.Interfaces()
	for _, iface := range interfaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := iface.Addrs()
		for _, addr := range addrs {
			prefix, err := netip.ParsePrefix(addr.String())
			if err != nil {
				continue
			}
			ip := prefix.Addr().Unmap()
			if seen[ip] || !ip.IsGlobalUnicast() {
				continue
			}
			seen[ip] = true
			family := 6
			if ip.Is4() {
				family = 4
			}
			result = append(result, sourceAddress{ip.String(), iface.Name, family})
		}
	}
	sort.Slice(result, func(i, j int) bool { return netip.MustParseAddr(result[i].IP).Less(netip.MustParseAddr(result[j].IP)) })
	return result
}
