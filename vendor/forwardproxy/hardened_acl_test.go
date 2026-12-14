package forwardproxy

import (
 "context"
 "net"
 "net/url"
 "testing"

 "github.com/caddyserver/caddy/v2/caddyconfig/caddyfile"
)

func TestHardenedACLAllRangesCannotBeOverridden(t *testing.T) {
 h := Handler{HardenedACL:true, aclRules:[]aclRule{&aclAllRule{allow:true}}}
 for _, value := range hardenedDenyCIDRs {
  ip, _, err := net.ParseCIDR(value)
  if err != nil {t.Fatal(err)}
  if h.hostIsAllowed("public.example", ip) {t.Fatalf("allowed %s", value)}
 }
 for _, value := range []string{"::ffff:127.0.0.1","::ffff:169.254.169.254","::ffff:192.168.1.1","64:ff9b::a00:1","2002:7f00:1::1"} {
  if h.hostIsAllowed("public.example",net.ParseIP(value)) {t.Fatalf("allowed %s",value)}
 }
 for _, value := range []string{"1.1.1.1","8.8.8.8","::ffff:1.1.1.1","2606:4700:4700::1111"} {
  if !h.hostIsAllowed("public.example",net.ParseIP(value)) {t.Fatalf("unexpected block %s",value)}
 }
}

func TestHardenedACLProtectsOwnHostsAndIPs(t *testing.T) {
 h := Handler{HardenedACL:true, ProtectedHosts:[]string{"proxy.example","probe.example"}, protectedIPs:map[string]bool{"8.8.8.8":true,"2606:4700:4700::1111":true}, aclRules:[]aclRule{&aclAllRule{allow:true}}}
 for _, host := range []string{"PROXY.EXAMPLE.","probe.example"} {
  if h.hostIsAllowed(host,net.ParseIP("1.1.1.1")) {t.Fatal("own name accepted")}
 }
 for _, ip := range []string{"8.8.8.8","::ffff:8.8.8.8","2606:4700:4700::1111"} {
  if h.hostIsAllowed("alias.example",net.ParseIP(ip)) {t.Fatal("own IP accepted")}
 }
}

func TestHardenedACLRefusesUpstreamBeforeDial(t *testing.T) {
 upstream,_:=url.Parse("https://upstream.example:443")
 called:=false
 h:=Handler{HardenedACL:true,upstream:upstream,dialContext:func(context.Context,string,string)(net.Conn,error){called=true;return nil,nil}}
 if _,err:=h.dialContextCheckACL(context.Background(),"tcp","1.1.1.1:443");err==nil||called {t.Fatal("upstream bypassed ACL")}
}

func TestHardenedACLDirective(t *testing.T) {
 d:=caddyfile.NewTestDispenser("forward_proxy {\n hardened_acl proxy.example probe.example 2001:db8::1\n}\n")
 var h Handler
 if err:=h.UnmarshalCaddyfile(d);err!=nil {t.Fatal(err)}
 if !h.HardenedACL||len(h.ProtectedHosts)!=3 {t.Fatalf("bad directive: %+v",h.ProtectedHosts)}
}

func TestACLPresetsRetainMandatoryProtection(t *testing.T) {
 for _, preset := range []string{"basic","balanced","maximum"} {
  h := Handler{HardenedACL:true, ACLPreset:preset, aclRules:[]aclRule{&aclAllRule{allow:true}}}
  for _, cidr := range hardenedDenyCIDRs {
   ip, _, err := net.ParseCIDR(cidr)
   if err != nil { t.Fatal(err) }
   if h.hostIsAllowed("public.example",ip) == aclPresetIncludes(preset,cidr) { t.Fatalf("%s: wrong policy for %s",preset,cidr) }
  }
  for _, ip := range []string{"::ffff:127.0.0.1","169.254.169.254","64:ff9b::a00:1","10.0.0.1"} {
   if h.hostIsAllowed("public.example",net.ParseIP(ip)) {t.Fatalf("%s allowed %s",preset,ip)}
  }
 }
}
