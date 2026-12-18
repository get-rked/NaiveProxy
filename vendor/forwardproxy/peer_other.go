//go:build !linux

package forwardproxy

import "net"

func rootPeer(net.Conn) bool { return false }
