package main
import (
 "errors"
 "net"
 "os/user"
 "strconv"
 "syscall"
)
func resolvePanelUID(name string)(uint32,error){
 account,err:=user.Lookup(name)
 if err!=nil{return 0,err}
 uid,err:=strconv.ParseUint(account.Uid,10,32)
 if err!=nil||uid==0{return 0,errors.New("panel account must have a non-root UID")}
 return uint32(uid),nil
}
func permittedUID(uid,panelUID uint32)bool{return uid==0||(panelUID!=0&&uid==panelUID)}
func allowedPeer(conn net.Conn,panelUID uint32)bool{
 unix,ok:=conn.(*net.UnixConn);if !ok{return false}
 raw,err:=unix.SyscallConn();if err!=nil{return false}
 var credentials *syscall.Ucred
 var peerErr error
 if err=raw.Control(func(fd uintptr){credentials,peerErr=syscall.GetsockoptUcred(int(fd),syscall.SOL_SOCKET,syscall.SO_PEERCRED)});err!=nil||peerErr!=nil||credentials==nil{return false}
 return permittedUID(credentials.Uid,panelUID)
}
