package forwardproxy

import (
	"net"
	"syscall"

	"golang.org/x/sys/unix"
)

// TCP Fast Open is opportunistic. Kernels without support use ordinary TCP.
func fastOpenDialer() *net.Dialer {
	return &net.Dialer{Control: func(_, _ string, raw syscall.RawConn) error {
		return raw.Control(func(fd uintptr) { _ = unix.SetsockoptInt(int(fd), unix.IPPROTO_TCP, unix.TCP_FASTOPEN_CONNECT, 1) })
	}}
}
