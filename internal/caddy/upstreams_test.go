package caddy

import (
	"strings"
	"testing"
)

func TestAppendPublicUpstreamRoutes(t *testing.T) {
	content, err := AppendPublicUpstreamRoutes("{\n admin off\n}\n", []PublicUpstreamRoute{{Hostname:"app.example.com",Port:3000}}, []string{"panel.example.com"})
	if err != nil { t.Fatal(err) }
	if !strings.Contains(content,"app.example.com {") || !strings.Contains(content,"reverse_proxy 127.0.0.1:3000") { t.Fatalf("route missing:\n%s",content) }
}
func TestAppendPublicUpstreamRoutesRejectsCollisionsAndUnsafePorts(t *testing.T) {
	if _,err:=AppendPublicUpstreamRoutes("",[]PublicUpstreamRoute{{Hostname:"panel.example.com",Port:3000}},[]string{"panel.example.com"});err==nil{t.Fatal("panel domain collision accepted")}
	if _,err:=AppendPublicUpstreamRoutes("",[]PublicUpstreamRoute{{Hostname:"app.example.com",Port:22}},nil);err==nil{t.Fatal("reserved port accepted")}
	if _,err:=AppendPublicUpstreamRoutes("",[]PublicUpstreamRoute{{Hostname:"bad/name",Port:3000}},nil);err==nil{t.Fatal("invalid domain accepted")}
}
