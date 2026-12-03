package forwardproxy
import("net";"testing")
func TestDefaultACLBlocksPrivateAndSpecialNetworks(t *testing.T){
 rules,err:=buildACLRules(nil);if err!=nil{t.Fatal(err)}
 h:=Handler{aclRules:rules}
 blocked:=[]string{"0.0.0.1","10.1.2.3","100.64.0.1","127.0.0.1","169.254.169.254","172.20.1.1","192.0.2.1","192.168.1.1","198.18.0.1","198.51.100.1","203.0.113.1","224.0.0.1","240.0.0.1","::","::1","64:ff9b::a9fe:a9fe","100::1","2001:db8::1","2002::1","fc00::1","fe80::1","ff02::1"}
 for _,raw:=range blocked{ip:=net.ParseIP(raw);if ip==nil{t.Fatalf("bad test IP %s",raw)};if h.hostIsAllowed("test.example",ip){t.Errorf("private/special IP allowed: %s",raw)}}
}
func TestUserAllowAllCannotOverridePrivateIPDenies(t *testing.T){
 rules,err:=buildACLRules([]ACLRule{{Subjects:[]string{"all"},Allow:true}});if err!=nil{t.Fatal(err)}
 h:=Handler{aclRules:rules}
 if h.hostIsAllowed("public.example",net.ParseIP("8.8.8.8"))!=true{t.Fatal("public IP should be allowed")}
 for _,raw:=range []string{"127.0.0.1","169.254.169.254","10.0.0.2","fc00::1"}{if h.hostIsAllowed("internal.example",net.ParseIP(raw)){t.Errorf("custom allow bypassed reserved IP block: %s",raw)}}
}
