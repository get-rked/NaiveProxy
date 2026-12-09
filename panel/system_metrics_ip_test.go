package main

import (
 "net"
 "testing"
)

func TestFormatServerIPAddressesIncludesIPv4AndIPv6(t *testing.T) {
 addresses:=[]net.Addr{
  &net.IPNet{IP:net.ParseIP("203.0.113.10"),Mask:net.CIDRMask(24,32)},
  &net.IPNet{IP:net.ParseIP("2001:db8::10"),Mask:net.CIDRMask(64,128)},
  &net.IPNet{IP:net.ParseIP("127.0.0.1"),Mask:net.CIDRMask(8,32)},
  &net.IPNet{IP:net.ParseIP("fe80::1"),Mask:net.CIDRMask(64,128)},
 }
 got:=formatServerIPAddresses(addresses)
 want:="203.0.113.10 · 2001:db8::10"
 if got!=want { t.Fatalf("formatServerIPAddresses() = %q, want %q",got,want) }
}

func TestFormatServerIPAddressesReturnsEmptyWithoutUsableAddresses(t *testing.T) {
 addresses:=[]net.Addr{
  &net.IPNet{IP:net.ParseIP("127.0.0.1"),Mask:net.CIDRMask(8,32)},
  &net.IPNet{IP:net.ParseIP("::1"),Mask:net.CIDRMask(128,128)},
  &net.IPNet{IP:net.ParseIP("fe80::1"),Mask:net.CIDRMask(64,128)},
 }
 if got:=formatServerIPAddresses(addresses);got!="" { t.Fatalf("got %q, want empty",got) }
}
