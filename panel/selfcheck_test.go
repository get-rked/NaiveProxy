package main

import (
 "context"
 "net"
 "strconv"
 "testing"
)
func TestCheckUpstreamReachableValidatesAllowedTargets(t *testing.T){
 listener,err:=net.Listen("tcp","127.0.0.1:0");if err!=nil{t.Fatal(err)};defer listener.Close()
 _,port,err:=net.SplitHostPort(listener.Addr().String());if err!=nil{t.Fatal(err)}
 for _,scheme:=range []string{"http","socks5"}{if err:=checkUpstreamReachable(context.Background(),scheme+"://127.0.0.1:"+port);err!=nil{t.Errorf("%s loopback upstream failed: %v",scheme,err)}}
 if err:=checkUpstreamReachable(context.Background(),"http://example.com:8080");err==nil{t.Fatal("remote plaintext HTTP upstream was accepted")}
 if err:=checkUpstreamReachable(context.Background(),"socks5://example.com:1080");err==nil{t.Fatal("remote SOCKS5 upstream was accepted")}
 if err:=checkUpstreamReachable(context.Background(),"ftp://127.0.0.1:"+strconv.Itoa(listener.Addr().(*net.TCPAddr).Port));err==nil{t.Fatal("unsupported upstream scheme was accepted")}
}
