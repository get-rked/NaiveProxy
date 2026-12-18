package forwardproxy

import (
    "net"
    "syscall"
)

func rootPeer(conn net.Conn) bool {
    unix,ok:=conn.(*net.UnixConn)
    if !ok { return false }
    raw,err:=unix.SyscallConn()
    if err!=nil { return false }
    root:=false
    err=raw.Control(func(fd uintptr){
        u,e:=syscall.GetsockoptUcred(int(fd),syscall.SOL_SOCKET,syscall.SO_PEERCRED)
        root=e==nil && u.Uid==0
    })
    return err==nil && root
}
