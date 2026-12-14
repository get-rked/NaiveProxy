package main
import (
 "net"
 "os"
 "path/filepath"
 "testing"
)
func TestPermittedUID(t *testing.T){
 if !permittedUID(0,1001)||!permittedUID(1001,1001)||permittedUID(1002,1001)||permittedUID(1002,0){t.Fatal("UID policy")}
 if _,err:=resolvePanelUID("root");err==nil{t.Fatal("root allowed as panel identity")}
}
func TestUnixPeerCredentials(t *testing.T){
 // Keep the pathname below Linux AF_UNIX's limit even with long GOTMPDIR.
 dir,err:=os.MkdirTemp("/tmp","np-peer-");if err!=nil{t.Fatal(err)}
 t.Cleanup(func(){if err:=os.RemoveAll(dir);err!=nil{t.Error(err)}})
 path:=filepath.Join(dir,"peer.sock")
 ln,err:=net.Listen("unix",path);if err!=nil{t.Fatal(err)};defer ln.Close()
 client,err:=net.Dial("unix",path);if err!=nil{t.Fatal(err)};defer client.Close()
 conn,err:=ln.Accept();if err!=nil{t.Fatal(err)};defer conn.Close()
 uid:=uint32(os.Getuid())
 if !allowedPeer(conn,uid){t.Fatal("actual Unix UID denied")}
 if uid!=0&&allowedPeer(conn,uid+1){t.Fatal("foreign UID accepted")}
 a,b:=net.Pipe();defer a.Close();defer b.Close()
 if allowedPeer(a,uid){t.Fatal("non-Unix transport accepted")}
}
