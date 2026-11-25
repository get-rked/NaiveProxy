package tlsmanager
import("database/sql";"encoding/json";"path/filepath";"testing";"time";_ "github.com/mattn/go-sqlite3";"github.com/get-rked/NaiveProxy/internal/database")
func TestAssignCertificateToDomainProfile(t *testing.T){s:=testService(t);cert,key:=testCert(t,[]string{"proxy.example.com","gate.example.com"},false);c,e:=s.Import("shared",cert,key,[]string{"proxy.example.com","gate.example.com"});if e!=nil{t.Fatal(e)}
 exp,_:=json.Marshal([]string{"192.0.2.10"});now:=time.Now().UTC().Format(time.RFC3339Nano);_,e=s.db.Exec("INSERT INTO domain_profiles(id,hostname,probe_domain,expected_ips,resolved_ips,probe_resolved_ips,status,created_at,updated_at) VALUES('domain1','proxy.example.com','gate.example.com',?,?,'[]','ready',?,?)",string(exp),string(exp),now,now);if e!=nil{t.Fatal(e)}
 if e:=s.AssignToDomain("domain1",c.ID);e!=nil{t.Fatal(e)};assigned,e:=s.ForDomain("domain1");if e!=nil{t.Fatal(e)};if assigned.ID!=c.ID||assigned.certPath==""||assigned.keyPath==""{t.Fatalf("%+v",assigned)};if e:=s.UnassignDomain("domain1");e!=nil{t.Fatal(e)};if _,e:=s.ForDomain("domain1");e==nil{t.Fatal("assignment still exists")}
}
func TestRejectCertificateMissingProbeSAN(t *testing.T){s:=testService(t);cert,key:=testCert(t,[]string{"proxy.example.com"},false);c,e:=s.Import("only-proxy",cert,key,[]string{"proxy.example.com"});if e!=nil{t.Fatal(e)}
 now:=time.Now().UTC().Format(time.RFC3339Nano);_,e=s.db.Exec("INSERT INTO domain_profiles(id,hostname,probe_domain,expected_ips,resolved_ips,probe_resolved_ips,status,created_at,updated_at) VALUES('domain2','proxy.example.com','gate.example.com','[]','[]','[]','ready',?,?)",now,now);if e!=nil{t.Fatal(e)}
 if e:=s.AssignToDomain("domain2",c.ID);e==nil{t.Fatal("certificate missing probe SAN accepted")}
}
var _ *sql.DB
var _ = filepath.Separator
