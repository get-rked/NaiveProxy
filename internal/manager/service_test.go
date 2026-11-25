package manager

import(
 "context"
 "database/sql"
 "errors"
 "net"
 "os"
 "path/filepath"
 "testing"
 _ "github.com/mattn/go-sqlite3"
 "github.com/get-rked/NaiveProxy/internal/database"
 "github.com/get-rked/NaiveProxy/internal/domains"
 "github.com/get-rked/NaiveProxy/internal/secretstore"
 "github.com/get-rked/NaiveProxy/internal/tlsmanager"
 "github.com/get-rked/NaiveProxy/internal/users"
)
type resolver struct{}
func(resolver)LookupIP(context.Context,string,string)([]net.IP,error){return []net.IP{net.ParseIP("192.0.2.10")},nil}
type fakeRunner struct{validateErr,reloadErr error;validated,reloaded string}
func(f *fakeRunner)Validate(_ context.Context,p string)error{f.validated=p;return f.validateErr}
func(f *fakeRunner)Reload(_ context.Context,p string)error{f.reloaded=p;return f.reloadErr}
func setup(t *testing.T)(*Service,*fakeRunner){
 t.Helper();dir:=t.TempDir();db,e:=sql.Open("sqlite3","file:"+t.Name()+"?mode=memory&cache=shared");if e!=nil{t.Fatal(e)};db.SetMaxOpenConns(1);t.Cleanup(func(){db.Close()})
 if e:=database.Migrate(db);e!=nil{t.Fatal(e)}
 secret,e:=secretstore.Open(filepath.Join(dir,"master.key"));if e!=nil{t.Fatal(e)}
 us:=users.New(db,secret);if _,e=us.Create("alice","correct-horse-battery","",0);e!=nil{t.Fatal(e)}
 ds:=domains.New(db,resolver{});if _,e=ds.Add(context.Background(),"proxy.example.com","gate.example.com",[]string{"192.0.2.10"});e!=nil{t.Fatal(e)}
 ts,e:=tlsmanager.New(db,filepath.Join(dir,"certs"));if e!=nil{t.Fatal(e)}
 runner:=&fakeRunner{};svc,e:=New(us,ds,ts,runner,filepath.Join(dir,"Caddyfile"),filepath.Join(dir,"traffic.jsonl"),443,2019);if e!=nil{t.Fatal(e)}
 return svc,runner
}
func TestBuildAndValidate(t *testing.T){s,r:=setup(t);config,e:=s.Build();if e!=nil{t.Fatal(e)};if !contains(config,"proxy.example.com")||!contains(config,"basic_auth")||!contains(config,"traffic_log"){t.Fatalf("incomplete config: %s",config)};if e=s.Validate(context.Background());e!=nil{t.Fatal(e)};if r.validated==""{t.Fatal("runner not invoked")}}
func TestApplyWritesPrivateConfigAndReloads(t *testing.T){s,r:=setup(t);if e:=os.Mkdir(filepath.Dir(s.configPath),0700);e!=nil{t.Fatal(e)};if e:=s.Apply(context.Background());e!=nil{t.Fatal(e)};if r.reloaded!=s.configPath{t.Fatalf("reload path %s",r.reloaded)};info,e:=os.Stat(s.configPath);if e!=nil{t.Fatal(e)};if info.Mode().Perm()!=0600{t.Fatalf("mode %o",info.Mode().Perm())}}
func TestApplyRollsBackOnReloadFailure(t *testing.T){s,r:=setup(t);if e:=os.Mkdir(filepath.Dir(s.configPath),0700);e!=nil{t.Fatal(e)};old:=[]byte("old config");if e:=os.WriteFile(s.configPath,old,0600);e!=nil{t.Fatal(e)};r.reloadErr=errors.New("offline");if e:=s.Apply(context.Background());e==nil{t.Fatal("expected reload error")};got,e:=os.ReadFile(s.configPath);if e!=nil{t.Fatal(e)};if string(got)!="old config"{t.Fatalf("rollback failed: %s",got)}}
func TestBuildRejectsNoActiveUsers(t *testing.T){s,_:=setup(t);u,e:=s.users.List();if e!=nil{t.Fatal(e)};if e=s.users.SetStatus(u[0].ID,"disabled");e!=nil{t.Fatal(e)};if _,e=s.Build();e==nil{t.Fatal("expected no active users")}}
func contains(s,sub string)bool{if len(s)<len(sub){return false};for i:=0;i+len(sub)<=len(s);i++{if s[i:i+len(sub)]==sub{return true}};return false}
