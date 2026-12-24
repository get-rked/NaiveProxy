//go:build !linux

package forwardproxy

import "net"

func fastOpenDialer() *net.Dialer { return &net.Dialer{} }
