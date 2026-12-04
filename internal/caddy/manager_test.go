package caddy
import("context";"fmt";"database/sql";"net";"os";"path/filepath";"strings";"testing";_ "github.com/mattn/go-sqlite3";"github.com/get-rked/NaiveProxy/internal/database";"github.com/get-rked/NaiveProxy/internal/domains";"github.com/get-rked/NaiveProxy/internal/secretstore";"github.com/get-rked/NaiveProxy/internal/tlsmanager";"github.com/get-rked/NaiveProxy/internal/users")
type managerResolver struct{}
func(managerResolver)LookupIP(context.Context,string,string)([]net.IP,error){return []net.IP{net.ParseIP("192.0.2.10")},nil}
type fakeRuntime struct{validated,reloaded string;validateErr,reloadErr,healthErr,stopErr error;reloadCalls,healthCalls,validateCalls,stopCalls int;reloadFailAt,validateFailAt int}
func(f *fakeRuntime)Validate(_ context.Context,path string)error{f.validated=path;f.validateCalls++;if f.validateFailAt==f.validateCalls{return f.validateErr};if f.validateFailAt>0{return nil};return f.validateErr}
func(f *fakeRuntime)Reload(_ context.Context,path string)error{f.reloaded=path;f.reloadCalls++;if f.reloadFailAt==f.reloadCalls{return f.reloadErr};if f.reloadFailAt>0{return nil};return f.reloadErr}
func(f *fakeRuntime)HealthCheck(context.Context)error{f.healthCalls++;return f.healthErr}
func(f *fakeRuntime)Stop(context.Context)error{f.stopCalls++;return f.stopErr}
func setupManager(t *testing.T)(*Manager,*fakeRuntime){t.Helper();db,e:=sql.Open("sqlite3","file:"+t.Name()+"?mode=memory&cache=shared");if e!=nil{t.Fatal(e)};db.SetMaxOpenConns(1);t.Cleanup(func(){db.Close()});if e:=database.Migrate(db);e!=nil{t.Fatal(e)};secret,e:=secretstore.Open(filepath.Join(t.TempDir(),"master.key"));if e!=nil{t.Fatal(e)};us:=users.New(db,secret);if _,e:=us.Create("alice","correct-horse-battery","",0);e!=nil{t.Fatal(e)};ds:=domains.New(db,managerResolver{});if _,e:=ds.Add(context.Background(),"proxy-one.example.com","gate-one.example.com",[]string{"192.0.2.10"});e!=nil{t.Fatal(e)};if _,e:=ds.Add(context.Background(),"proxy-two.example.com","gate-two.example.com",[]string{"192.0.2.10"});e!=nil{t.Fatal(e)};tlsSvc,e:=tlsmanager.New(db,filepath.Join(t.TempDir(),"certs"));if e!=nil{t.Fatal(e)};rt:=&fakeRuntime{};m:=&Manager{Users:us,Domains:ds,TLS:tlsSvc,Runtime:rt,ConfigPath:filepath.Join(t.TempDir(),"config","Caddyfile"),Port:443,AdminPort:2019,PanelBasePath:"/p-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",TrafficLogPath:filepath.Join(t.TempDir(),"traffic","events.jsonl")};return m,rt}
func TestManagerPrepareWritesPrivateMultiDomainConfig(t *testing.T){m,rt:=setupManager(t);path,e:=m.Prepare(context.Background());if e!=nil{t.Fatal(e)};if rt.validated==""||rt.validated==path{t.Fatalf("expected validation of a temporary file, got %q",rt.validated)};info,e:=os.Stat(path);if e!=nil{t.Fatal(e)};if info.Mode().Perm()!=0640{t.Fatalf("Caddyfile mode %o, want 640 for root/service-group access",info.Mode().Perm())};data,e:=os.ReadFile(path);if e!=nil{t.Fatal(e)};content:=string(data);if strings.Count(content,"forward_proxy {")!=2||!strings.Contains(content,"proxy-two.example.com, gate-two.example.com")||!strings.Contains(content,"traffic_log"){t.Fatalf("unexpected Caddyfile: %s",content)};if !strings.Contains(content,filepath.Join(filepath.Dir(filepath.Dir(m.TrafficLogPath)),"sites","site-one"))||!strings.Contains(content,filepath.Join(filepath.Dir(filepath.Dir(m.TrafficLogPath)),"sites","site-two")){t.Fatalf("both managed decoy site roots must be rendered: %s",content)}}
func TestManagerReloadUsesValidatedConfig(t *testing.T){m,rt:=setupManager(t);if e:=m.Reload(context.Background());e!=nil{t.Fatal(e)};if rt.validated==""||rt.reloaded==""||rt.validated==rt.reloaded{t.Fatalf("expected temp validation then live reload; validate=%q reload=%q",rt.validated,rt.reloaded)};if rt.healthCalls!=1{t.Fatalf("expected one post-reload health check, got %d",rt.healthCalls)}}
func TestManagerApplyRollsBackWhenReloadFails(t *testing.T){m,rt:=setupManager(t);if e:=os.MkdirAll(filepath.Dir(m.ConfigPath),0700);e!=nil{t.Fatal(e)};old:=[]byte("old-config");if e:=os.WriteFile(m.ConfigPath,old,0600);e!=nil{t.Fatal(e)};rt.reloadErr=fmt.Errorf("caddy unavailable");if e:=m.Apply(context.Background());e==nil{t.Fatal("expected reload error")};got,e:=os.ReadFile(m.ConfigPath);if e!=nil{t.Fatal(e)};if strings.Contains(string(got),"forward_proxy")||strings.Contains(string(got),"basic_auth"){t.Fatalf("unsafe credential-bearing config remained on disk: %q",got)};if rt.stopCalls!=1{t.Fatalf("expected Caddy stop after lockdown reload failure, got %d",rt.stopCalls)};if rt.reloadCalls!=2{t.Fatalf("expected desired and lockdown reload attempts, got %d",rt.reloadCalls)}}
func TestManagerApplyRollsBackWhenHealthCheckFails(t *testing.T){m,rt:=setupManager(t);if e:=os.MkdirAll(filepath.Dir(m.ConfigPath),0700);e!=nil{t.Fatal(e)};old:=[]byte("old-config");if e:=os.WriteFile(m.ConfigPath,old,0600);e!=nil{t.Fatal(e)};rt.healthErr=fmt.Errorf("admin API unavailable");if e:=m.Apply(context.Background());e==nil{t.Fatal("expected health-check error")};got,e:=os.ReadFile(m.ConfigPath);if e!=nil{t.Fatal(e)};if strings.Contains(string(got),"forward_proxy")||strings.Contains(string(got),"basic_auth"){t.Fatalf("unsafe credential-bearing config remained on disk: %q",got)};if rt.stopCalls!=1{t.Fatalf("expected Caddy stop after fail-closed health-check failure, got %d",rt.stopCalls)};if rt.reloadCalls!=2||rt.healthCalls!=2{t.Fatalf("expected desired and lockdown health checks, reload=%d health=%d",rt.reloadCalls,rt.healthCalls)}}
func TestManagerApplyValidatesBeforeReplacing(t *testing.T){m,rt:=setupManager(t);if e:=os.MkdirAll(filepath.Dir(m.ConfigPath),0700);e!=nil{t.Fatal(e)};old:=[]byte("old-config");if e:=os.WriteFile(m.ConfigPath,old,0600);e!=nil{t.Fatal(e)};rt.validateErr=fmt.Errorf("invalid caddyfile");if e:=m.Apply(context.Background());e==nil{t.Fatal("expected validation error")};got,e:=os.ReadFile(m.ConfigPath);if e!=nil{t.Fatal(e)};if strings.Contains(string(got),"forward_proxy")||strings.Contains(string(got),"basic_auth"){t.Fatalf("credential-bearing config remained after failed validation: %q",got)};if rt.stopCalls!=1{t.Fatalf("expected Caddy stop after fail-closed validation failure, got %d",rt.stopCalls)}}
func TestManagerRendersAdminOnlyWhenNoActiveUsers(t *testing.T){m,_:=setupManager(t);list,e:=m.Users.List();if e!=nil{t.Fatal(e)};if e=m.Users.SetStatus(list[0].ID,"disabled");e!=nil{t.Fatal(e)};got,e:=m.Render();if e!=nil{t.Fatal(e)};if !strings.Contains(got,"admin 127.0.0.1:2019")||!strings.Contains(got,"basic_auth \"np-disabled\"")||!strings.Contains(got,"traffic_limit \"np-disabled\" 1 1"){t.Fatalf("disabled sentinel should revoke old credentials without granting access: %s",got)};if strings.Contains(got,"basic_auth \"alice\""){t.Fatalf("disabled real user remains in runtime config: %s",got)}}

func TestManagerApplyLocksDownProxyWhenDesiredReloadFails(t *testing.T){
 m,rt:=setupManager(t)
 if err:=os.MkdirAll(filepath.Dir(m.ConfigPath),0700);err!=nil{t.Fatal(err)}
 if err:=os.WriteFile(m.ConfigPath,[]byte("old-config"),0600);err!=nil{t.Fatal(err)}
 rt.reloadErr=fmt.Errorf("temporary Caddy reload failure")
 rt.reloadFailAt=1
 if err:=m.Apply(context.Background());err==nil{t.Fatal("expected desired config apply error")}
 got,err:=os.ReadFile(m.ConfigPath);if err!=nil{t.Fatal(err)}
 content:=string(got)
 if strings.Contains(content,"basic_auth \"alice\"")||strings.Contains(content,"forward_proxy"){t.Fatalf("proxy credentials must be absent in fail-closed config: %s",content)}
 if !strings.Contains(content,"admin 127.0.0.1:2019"){t.Fatalf("admin endpoint should remain available: %s",content)}
 if rt.reloadCalls!=2||rt.healthCalls!=1{t.Fatalf("expected desired reload failure then successful lockdown, reload=%d health=%d",rt.reloadCalls,rt.healthCalls)}
}
func TestManagerApplySkipsReloadWhenConfigIsAlreadyHealthy(t *testing.T){
 m,rt:=setupManager(t)
 if err:=m.Apply(context.Background());err!=nil{t.Fatal(err)}
 if err:=m.Apply(context.Background());err!=nil{t.Fatal(err)}
 if rt.reloadCalls!=1{t.Fatalf("expected one reload for identical config, got %d",rt.reloadCalls)}
 if rt.healthCalls!=2{t.Fatalf("expected health-check on both applies, got %d",rt.healthCalls)}
}

func TestManagerApplyRestoresOldFileAndRetriesAfterLockdownValidationFails(t *testing.T){
 m,rt:=setupManager(t)
 if err:=os.MkdirAll(filepath.Dir(m.ConfigPath),0700);err!=nil{t.Fatal(err)}
 old:=[]byte("old-config")
 if err:=os.WriteFile(m.ConfigPath,old,0600);err!=nil{t.Fatal(err)}
 rt.reloadErr=fmt.Errorf("desired reload failed");rt.reloadFailAt=1
 rt.validateErr=fmt.Errorf("lockdown validation failed");rt.validateFailAt=2
 if err:=m.Apply(context.Background());err==nil{t.Fatal("expected desired apply failure")}
 got,err:=os.ReadFile(m.ConfigPath);if err!=nil{t.Fatal(err)}
 if strings.Contains(string(got),"forward_proxy")||strings.Contains(string(got),"basic_auth"){t.Fatalf("fail-closed config was not persisted: %q",got)};if rt.stopCalls!=1{t.Fatalf("expected runtime stop after fail-closed validation failure, got %d",rt.stopCalls)}
 if dirty,err:=m.runtimeDirty();err!=nil||!dirty{t.Fatalf("runtime dirty marker missing: dirty=%v err=%v",dirty,err)}
 rt.reloadFailAt=0;rt.reloadErr=nil;rt.validateFailAt=0;rt.validateErr=nil
 if err:=m.Apply(context.Background());err!=nil{t.Fatalf("reconcile retry: %v",err)}
 got,err=os.ReadFile(m.ConfigPath);if err!=nil{t.Fatal(err)}
 if !strings.Contains(string(got),"basic_auth"){t.Fatalf("desired config was not restored: %s",got)}
 if dirty,err:=m.runtimeDirty();err!=nil||dirty{t.Fatalf("dirty marker was not cleared: dirty=%v err=%v",dirty,err)}
}
func TestManagerApplyDoesNotSkipReloadWhenPersistentDirtyMarkerExists(t *testing.T){
 m,rt:=setupManager(t)
 content,err:=m.Render();if err!=nil{t.Fatal(err)}
 if err:=os.MkdirAll(filepath.Dir(m.ConfigPath),0700);err!=nil{t.Fatal(err)}
 if err:=os.WriteFile(m.ConfigPath,[]byte(content),0600);err!=nil{t.Fatal(err)}
 if err:=m.markRuntimeDirty();err!=nil{t.Fatal(err)}
 if err:=m.Apply(context.Background());err!=nil{t.Fatal(err)}
 if rt.reloadCalls!=1{t.Fatalf("dirty state must force reload, got %d",rt.reloadCalls)}
 if dirty,err:=m.runtimeDirty();err!=nil||dirty{t.Fatalf("dirty marker remains after successful reconcile: dirty=%v err=%v",dirty,err)}
}
