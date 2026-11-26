package domains
import("context";"database/sql";"errors";"net";"testing";"strings";_ "github.com/mattn/go-sqlite3";"github.com/get-rked/NaiveProxy/internal/database")
type fakeResolver struct{ips []net.IP;err error;byHost map[string][]net.IP}
func(f fakeResolver)LookupIP(_ context.Context,_ string,host string)([]net.IP,error){if f.err!=nil{return nil,f.err};if f.byHost!=nil{return f.byHost[host],nil};return f.ips,nil}
func testService(t *testing.T,r Resolver)*Service{t.Helper();db,e:=sql.Open("sqlite3","file:"+t.Name()+"?mode=memory&cache=shared");if e!=nil{t.Fatal(e)};db.SetMaxOpenConns(1);t.Cleanup(func(){db.Close()});if e:=database.Migrate(db);e!=nil{t.Fatal(e)};return New(db,r)}
func TestValidateAndAdd(t *testing.T){s:=testService(t,fakeResolver{ips:[]net.IP{net.ParseIP("192.0.2.10")}});p,e:=s.Add(context.Background(),"Proxy.Example.com","gate.example.com",[]string{"192.0.2.10"});if e!=nil{t.Fatal(e)};if p.Status!="ready"||p.Hostname!="proxy.example.com"||p.CarrierMode!="https"||len(p.ProbeResolvedIPs)!=1{t.Fatalf("%+v",p)};list,e:=s.List();if e!=nil||len(list)!=1||list[0].ResolvedIPs[0]!="192.0.2.10"{t.Fatalf("%v %v",list,e)};if e:=s.Delete(p.ID);e!=nil{t.Fatal(e)}}
func TestRejectInvalidDNS(t *testing.T){s:=testService(t,fakeResolver{ips:[]net.IP{net.ParseIP("198.51.100.2")}});if _,e:=s.Validate(context.Background(),"proxy.example.com","gate.example.com",[]string{"192.0.2.1"});e==nil{t.Fatal("DNS mismatch accepted")};if _,e:=s.Validate(context.Background(),"proxy.example.com;respond","gate.example.com",[]string{"192.0.2.1"});e==nil{t.Fatal("bad hostname accepted")};if _,e:=s.Validate(context.Background(),"proxy.example.com","gate.example.com",nil);e==nil{t.Fatal("missing expected IP accepted")};if _,e:=s.Validate(context.Background(),"proxy.example.com","proxy.example.com",[]string{"192.0.2.1"});e==nil{t.Fatal("identical proxy and probe hostnames accepted")};s2:=testService(t,fakeResolver{err:errors.New("dns down")});if _,e:=s2.Validate(context.Background(),"proxy.example.com","gate.example.com",[]string{"192.0.2.1"});e==nil{t.Fatal("resolver error ignored")}}
func TestProbeDomainMustResolveToServer(t *testing.T){r:=fakeResolver{byHost:map[string][]net.IP{"proxy.example.com":{net.ParseIP("192.0.2.10")},"gate.example.com":{net.ParseIP("198.51.100.10")}}};s:=testService(t,r);if _,e:=s.Validate(context.Background(),"proxy.example.com","gate.example.com",[]string{"192.0.2.10"});e==nil{t.Fatal("probe domain mismatch accepted")}}

func TestDomainAndProbeNamesAreUniqueAcrossProfiles(t *testing.T) {
 s:=testService(t,fakeResolver{ips:[]net.IP{net.ParseIP("192.0.2.10")}})
 first,err:=s.Add(context.Background(),"proxy-one.example.com","gate-one.example.com",[]string{"192.0.2.10"});if err!=nil{t.Fatal(err)}
 for _,pair:=range [][2]string{
  {"proxy-two.example.com","gate-one.example.com"},
  {"gate-one.example.com","gate-two.example.com"},
  {"gate-two.example.com","proxy-one.example.com"},
  {"proxy-one.example.com","gate-two.example.com"},
 }{
  if _,err:=s.Add(context.Background(),pair[0],pair[1],[]string{"192.0.2.10"});err==nil{t.Fatalf("duplicate hostname pair accepted: %v",pair)}
 }
 if err:=s.Delete(first.ID);err!=nil{t.Fatal(err)}
 if _,err:=s.Add(context.Background(),"proxy-one.example.com","gate-one.example.com",[]string{"192.0.2.10"});err!=nil{t.Fatalf("deleted profile names were not released: %v",err)}
}

func TestCarrierModesPersistAndValidate(t *testing.T){
 s:=testService(t,fakeResolver{ips:[]net.IP{net.ParseIP("192.0.2.10")}})
 for _,mode:=range []string{"https","quic","both"}{
  p,err:=s.AddWithCarrier(context.Background(),"proxy-"+mode+".example.com","gate-"+mode+".example.com",[]string{"192.0.2.10"},mode)
  if err!=nil{t.Fatal(err)}
  got,err:=s.Get(p.ID);if err!=nil{t.Fatal(err)}
  if got.CarrierMode!=mode{t.Fatalf("carrier mode %q was not persisted: %+v",mode,got)}
 }
 if _,err:=s.ValidateWithCarrier(context.Background(),"proxy-bad.example.com","gate-bad.example.com",[]string{"192.0.2.10"},"websocket");err==nil{t.Fatal("unsupported carrier mode accepted")}
}

func TestEnsureWithCarrierIsIdempotent(t *testing.T) {
 s:=testService(t,fakeResolver{ips:[]net.IP{net.ParseIP("192.0.2.10")}})
 first,err:=s.EnsureWithCarrier(context.Background(),"proxy.example.com","gate.example.com",[]string{"192.0.2.10"},"https")
 if err!=nil{t.Fatal(err)}
 second,err:=s.EnsureWithCarrier(context.Background(),"PROXY.example.com","new-gate.example.com",[]string{"192.0.2.10"},"quic")
 if err!=nil{t.Fatal(err)}
 if second.ID!=first.ID{t.Fatalf("profile ID changed during idempotent provisioning: %s != %s",second.ID,first.ID)}
 if second.ProbeDomain!="new-gate.example.com"||second.CarrierMode!="quic"{t.Fatalf("profile was not updated: %+v",second)}
 list,err:=s.List();if err!=nil{t.Fatal(err)}
 if len(list)!=1{t.Fatalf("expected one profile after repeated install, got %d",len(list))}
 if _,err:=s.Add(context.Background(),"other.example.com","gate.example.com",[]string{"192.0.2.10"});err!=nil{t.Fatalf("previous probe hostname was not released: %v",err)}
}
func TestAddDuplicateHostnameReturnsFriendlyError(t *testing.T) {
 s:=testService(t,fakeResolver{ips:[]net.IP{net.ParseIP("192.0.2.10")}})
 if _,err:=s.Add(context.Background(),"proxy.example.com","gate.example.com",[]string{"192.0.2.10"});err!=nil{t.Fatal(err)}
 if _,err:=s.Add(context.Background(),"PROXY.example.com","other-gate.example.com",[]string{"192.0.2.10"});err==nil||!strings.Contains(err.Error(),"уже добавлен"){t.Fatalf("expected friendly duplicate hostname error, got %v",err)}
}
