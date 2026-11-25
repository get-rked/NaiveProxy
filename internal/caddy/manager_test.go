package caddy
import("context";"fmt";"database/sql";"net";"os";"path/filepath";"strings";"testing";_ "github.com/mattn/go-sqlite3";"github.com/get-rked/NaiveProxy/internal/database";"github.com/get-rked/NaiveProxy/internal/domains";"github.com/get-rked/NaiveProxy/internal/secretstore";"github.com/get-rked/NaiveProxy/internal/tlsmanager";"github.com/get-rked/NaiveProxy/internal/users")
type managerResolver struct{}
func(managerResolver)LookupIP(context.Context,string,string)([]net.IP,error){return []net.IP{net.ParseIP("192.0.2.10")},nil}
type fakeRuntime struct{validated,reloaded string;validateErr,reloadErr error;reloadCalls int}
func(f *fakeRuntime)Validate(_ context.Context,path string)error{f.validated=path;return f.validateErr}
func(f *fakeRuntime)Reload(_ context.Context,path string)error{f.reloaded=path;f.reloadCalls++;return f.reloadErr}
func setupManager(t *testing.T)(*Manager,*fakeRuntime){t.Helper();db,e:=sql.Open("sqlite3","file:"+t.Name()+"?mode=memory&cache=shared");if e!=nil{t.Fatal(e)};db.SetMaxOpenConns(1);t.Cleanup(func(){db.Close()});if e:=database.Migrate(db);e!=nil{t.Fatal(e)};secret,e:=secretstore.Open(filepath.Join(t.TempDir(),"master.key"));if e!=nil{t.Fatal(e)};us:=users.New(db,secret);if _,e:=us.Create("alice","correct-horse-battery","",0);e!=nil{t.Fatal(e)};ds:=domains.New(db,managerResolver{});if _,e:=ds.Add(context.Background(),"proxy-one.example.com","gate-one.example.com",[]string{"192.0.2.10"});e!=nil{t.Fatal(e)};if _,e:=ds.Add(context.Background(),"proxy-two.example.com","gate-two.example.com",[]string{"192.0.2.10"});e!=nil{t.Fatal(e)};tlsSvc,e:=tlsmanager.New(db,filepath.Join(t.TempDir(),"certs"));if e!=nil{t.Fatal(e)};rt:=&fakeRuntime{};m:=&Manager{Users:us,Domains:ds,TLS:tlsSvc,Runtime:rt,ConfigPath:filepath.Join(t.TempDir(),"config","Caddyfile"),Port:443,AdminPort:2019,TrafficLogPath:filepath.Join(t.TempDir(),"traffic","events.jsonl")};return m,rt}
func TestManagerPrepareWritesPrivateMultiDomainConfig(t *testing.T){m,rt:=setupManager(t);path,e:=m.Prepare(context.Background());if e!=nil{t.Fatal(e)};if rt.validated==""||rt.validated==path{t.Fatalf("expected validation of a temporary file, got %q",rt.validated)};info,e:=os.Stat(path);if e!=nil{t.Fatal(e)};if info.Mode().Perm()!=0600{t.Fatalf("Caddyfile mode %o",info.Mode().Perm())};data,e:=os.ReadFile(path);if e!=nil{t.Fatal(e)};content:=string(data);if strings.Count(content,"forward_proxy")!=2||!strings.Contains(content,"proxy-two.example.com, gate-two.example.com")||!strings.Contains(content,"traffic_log"){t.Fatalf("unexpected Caddyfile: %s",content)}}
func TestManagerReloadUsesValidatedConfig(t *testing.T){m,rt:=setupManager(t);if e:=m.Reload(context.Background());e!=nil{t.Fatal(e)};if rt.validated==""||rt.reloaded==""||rt.validated==rt.reloaded{t.Fatalf("expected temp validation then live reload; validate=%q reload=%q",rt.validated,rt.reloaded)}}

func TestManagerApplyRollsBackWhenReloadFails(t *testing.T){
 m,rt:=setupManager(t);if e:=os.MkdirAll(filepath.Dir(m.ConfigPath),0700);e!=nil{t.Fatal(e)};old:=[]byte("old-config");if e:=os.WriteFile(m.ConfigPath,old,0600);e!=nil{t.Fatal(e)}
 rt.reloadErr=fmt.Errorf("caddy unavailable")
 if e:=m.Apply(context.Background());e==nil{t.Fatal("expected reload error")}
 got,e:=os.ReadFile(m.ConfigPath);if e!=nil{t.Fatal(e)}
 if string(got)!="old-config"{t.Fatalf("config was not restored: %q",got)}
 if rt.reloadCalls<2{t.Fatalf("expected failed reload and rollback reload; got %d",rt.reloadCalls)}
}
func TestManagerApplyValidatesBeforeReplacing(t *testing.T){
 m,rt:=setupManager(t);if e:=os.MkdirAll(filepath.Dir(m.ConfigPath),0700);e!=nil{t.Fatal(e)};old:=[]byte("old-config");if e:=os.WriteFile(m.ConfigPath,old,0600);e!=nil{t.Fatal(e)}
 rt.validateErr=fmt.Errorf("invalid caddyfile")
 if e:=m.Apply(context.Background());e==nil{t.Fatal("expected validation error")}
 got,e:=os.ReadFile(m.ConfigPath);if e!=nil{t.Fatal(e)}
 if string(got)!="old-config"{t.Fatalf("invalid config replaced old one: %q",got)}
 if rt.reloadCalls!=0{t.Fatal("reload should not run after validation failure")}
}
func TestManagerRendersAdminOnlyWhenNoActiveUsers(t *testing.T){
 m,_:=setupManager(t);list,e:=m.Users.List();if e!=nil{t.Fatal(e)}
 if e=m.Users.SetStatus(list[0].ID,"disabled");e!=nil{t.Fatal(e)}
 got,e:=m.Render();if e!=nil{t.Fatal(e)}
 if !strings.Contains(got,"admin 127.0.0.1:2019")||!strings.Contains(got,"basic_auth \"np-disabled\"")||!strings.Contains(got,"traffic_limit \"np-disabled\" 1 1"){t.Fatalf("disabled sentinel should revoke old credentials without granting access: %s",got)}
 if strings.Contains(got,"basic_auth \"alice\""){t.Fatalf("disabled real user remains in runtime config: %s",got)}
}
