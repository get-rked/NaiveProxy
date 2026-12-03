package users
import("database/sql";"encoding/base64";"net/url";"strings";"path/filepath";"testing";"time";_ "github.com/mattn/go-sqlite3";"github.com/get-rked/NaiveProxy/internal/database";"github.com/get-rked/NaiveProxy/internal/secretstore";"github.com/get-rked/NaiveProxy/internal/legacyconfig")
func testService(t *testing.T)*Service{t.Helper();db,e:=sql.Open("sqlite3","file:"+t.Name()+"?mode=memory&cache=shared");if e!=nil{t.Fatal(e)};db.SetMaxOpenConns(1);t.Cleanup(func(){db.Close()});if e:=database.Migrate(db);e!=nil{t.Fatal(e)};sec,e:=secretstore.Open(filepath.Join(t.TempDir(),"key"));if e!=nil{t.Fatal(e)};return New(db,sec)}
func TestCreateListExpiryLimitAndCredentials(t *testing.T){s:=testService(t);expiry:=time.Now().Add(time.Hour).UTC().Format(time.RFC3339);u,e:=s.Create("alice","correct-horse-battery",expiry,1024);if e!=nil{t.Fatal(e)};if u.TrafficLimitBytes!=1024||u.ExpiresAt==""{t.Fatalf("%+v",u)};list,e:=s.List();if e!=nil||len(list)!=1{t.Fatalf("%v %v",list,e)};c,e:=s.Credentials();if e!=nil||len(c)!=1||c[0].Password!="correct-horse-battery"{t.Fatalf("%v %v",c,e)}}
func TestRejectInvalidInput(t *testing.T){s:=testService(t);for _,v:=range []struct{u,p,x string;l int64}{{"ab","correct-horse-battery","",0},{"bad name","correct-horse-battery","",0},{"bad:name","correct-horse-battery","",0},{"alice","short","",0},{"alice$","correct-horse-battery","",0},{"алиса","correct-horse-battery","",0},{"alice","correct-horse-battery","yesterday",0},{"alice","correct-horse-battery","",-1}}{if _,e:=s.Create(v.u,v.p,v.x,v.l);e==nil{t.Fatalf("accepted invalid input %+v",v)}}}
func TestDuplicateStatusPasswordAndDelete(t *testing.T){s:=testService(t);u,e:=s.Create("Alice","correct-horse-battery","",0);if e!=nil{t.Fatal(e)};if _,e=s.Create("alice","another-correct-password","",0);e==nil{t.Fatal("duplicate accepted")};if e=s.SetStatus(u.ID,"disabled");e!=nil{t.Fatal(e)};c,e:=s.Credentials();if e!=nil||len(c)!=0{t.Fatalf("%v %v",c,e)};if e=s.ChangePassword(u.ID,"another-correct-password");e!=nil{t.Fatal(e)};if e=s.Delete(u.ID);e!=nil{t.Fatal(e)};if e=s.Delete(u.ID);e==nil{t.Fatal("missing user accepted")}}

func TestTrafficLimitDisablesAlreadyOverLimitUser(t *testing.T){
 s:=testService(t);u,e:=s.Create("alice","correct-horse-battery","",0);if e!=nil{t.Fatal(e)}
 if _,e=s.db.Exec("UPDATE users SET traffic_used_bytes=200 WHERE id=?",u.ID);e!=nil{t.Fatal(e)}
 if e:=s.SetTrafficLimit(u.ID,100);e!=nil{t.Fatal(e)}
 got,e:=s.Get(u.ID);if e!=nil{t.Fatal(e)};if got.Status!="disabled"{t.Fatalf("status=%s",got.Status)}
}

func TestExpireDueDisablesExpiredUsers(t *testing.T){
 s:=testService(t);expiry:=time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
 u,e:=s.Create("alice","correct-horse-battery",expiry,0);if e!=nil{t.Fatal(e)}
 past:=time.Now().Add(-time.Minute).UTC().Format(time.RFC3339)
 if _,e=s.db.Exec("UPDATE users SET expires_at=? WHERE id=?",past,u.ID);e!=nil{t.Fatal(e)}
 count,e:=s.ExpireDue();if e!=nil||count!=1{t.Fatalf("count=%d err=%v",count,e)}
 got,e:=s.Get(u.ID);if e!=nil{t.Fatal(e)};if got.Status!="disabled"{t.Fatalf("status=%s",got.Status)}
 count,e=s.ExpireDue();if e!=nil||count!=0{t.Fatalf("second run count=%d err=%v",count,e)}
}

func TestProxyURLSafelyEncodesCredentialsAndRejectsDisabledUser(t *testing.T) {
 s:=testService(t)
 password:="long-password:@/with?symbols"
 user,err:=s.Create("alice","long-password:@/with?symbols","",0);if err!=nil{t.Fatal(err)}
 link,err:=s.ProxyURL(user.ID,"proxy.example.com");if err!=nil{t.Fatal(err)}
 parsed,err:=url.Parse(link);if err!=nil{t.Fatal(err)}
 got,ok:=parsed.User.Password()
 if !ok||parsed.Scheme!="naive+https"||parsed.Host!="proxy.example.com:443"||parsed.User.Username()!="alice"||got!=password||parsed.Query().Get("padding")!="true"||parsed.Fragment!="MyServer"{t.Fatalf("unexpected padded NaiveProxy URL: %q",link)}
 if strings.Contains(link,password){t.Fatal("reserved password characters were not URL-escaped")}
 if err:=s.SetStatus(user.ID,"disabled");err!=nil{t.Fatal(err)}
 if _,err:=s.ProxyURL(user.ID,"proxy.example.com");err==nil{t.Fatal("disabled user received a proxy URL")}
}

func TestSetExpiryUpdatesAndClearsExpiration(t *testing.T) {
 s:=testService(t)
 u,err:=s.Create("alice","correct-horse-battery","",0);if err!=nil{t.Fatal(err)}
 future:=time.Now().Add(2*time.Hour).UTC().Format(time.RFC3339)
 if err:=s.SetExpiry(u.ID,future);err!=nil{t.Fatal(err)}
 got,err:=s.Get(u.ID);if err!=nil{t.Fatal(err)}
 if got.ExpiresAt!=future{t.Fatalf("expiry=%q want %q",got.ExpiresAt,future)}
 if err:=s.SetExpiry(u.ID,"");err!=nil{t.Fatal(err)}
 got,err=s.Get(u.ID);if err!=nil{t.Fatal(err)}
 if got.ExpiresAt!=""{t.Fatalf("expiry was not cleared: %q",got.ExpiresAt)}
 if err:=s.SetExpiry(u.ID,time.Now().Add(-time.Hour).UTC().Format(time.RFC3339));err==nil{t.Fatal("past expiry accepted")}
 if err:=s.SetExpiry("missing",future);err==nil{t.Fatal("missing user accepted")}
}

func TestProxyURLForCarrier(t *testing.T){
 s:=testService(t)
 u,err:=s.Create("alice","correct-horse-battery","",0);if err!=nil{t.Fatal(err)}
 link,err:=s.ProxyURLForCarrier(u.ID,"proxy.example.com","quic");if err!=nil{t.Fatal(err)}
 parsed,err:=url.Parse(link);if err!=nil{t.Fatal(err)}
 if parsed.Scheme!="naive+quic"||parsed.Host!="proxy.example.com:443"||parsed.User.Username()!="alice"||parsed.Query().Get("padding")!="true"||parsed.Fragment!="MyServer"{t.Fatalf("unexpected padded QUIC URI: %s",link)}
 if _,err:=s.ProxyURLForCarrier(u.ID,"proxy.example.com","websocket");err==nil{t.Fatal("unsupported carrier accepted")}
}

func TestProxyURLForShadowrocketUsesNativeHTTPSShareFormat(t *testing.T){
 s:=testService(t)
 u,err:=s.Create("alice","correct-horse-battery","",0)
 if err!=nil{t.Fatal(err)}
 got,err:=s.ProxyURLForShadowrocket(u.ID,"proxy.example.com")
 if err!=nil{t.Fatal(err)}
 parsed,err:=url.Parse(got)
 if err!=nil{t.Fatal(err)}
 if parsed.Scheme!="https"||parsed.Host==""{t.Fatalf("unexpected Shadowrocket URI: %q",got)}
 if parsed.RawQuery!="padding=1&uot=2&method=auto&tfo=1"||parsed.Fragment!="alice"{t.Fatalf("unexpected Shadowrocket options or label: %q",got)}
 decoded,err:=base64.RawURLEncoding.DecodeString(parsed.Host)
 if err!=nil{t.Fatalf("decode host payload: %v",err)}
 want:="alice:correct-horse-battery@proxy.example.com:443"
 if string(decoded)!=want{t.Fatalf("decoded payload=%q want %q",decoded,want)}
 if strings.Contains(string(decoded),"gate.") { t.Fatalf("Shadowrocket proxy endpoint must not use the probe domain: %q",decoded) }
 if strings.Contains(got,"correct-horse-battery"){t.Fatal("URI must not expose credentials as plaintext")}
}

 
func TestImportLegacyTxEncryptsCredentialsAndRejectsExistingUsers(t *testing.T) {
 s:=testService(t)
 legacy:=[]legacyconfig.User{{Username:"alice",Password:"correct-horse-battery"},{Username:"bob",Password:"another-correct-password"}}
 tx,err:=s.db.Begin();if err!=nil{t.Fatal(err)}
 if err=s.ImportLegacyTx(tx,legacy);err!=nil{tx.Rollback();t.Fatal(err)}
 if err=tx.Commit();err!=nil{t.Fatal(err)}
 creds,err:=s.Credentials();if err!=nil{t.Fatal(err)}
 if len(creds)!=2{t.Fatalf("expected 2 credentials, got %d",len(creds))}
 found:=map[string]string{};for _,c:=range creds{found[c.Username]=c.Password}
 if found["alice"]!=legacy[0].Password||found["bob"]!=legacy[1].Password{t.Fatalf("credentials did not round-trip")}
 tx,err=s.db.Begin();if err!=nil{t.Fatal(err)}
 err=s.ImportLegacyTx(tx,legacy);tx.Rollback()
 if err==nil{t.Fatal("import into non-empty users table was accepted")}
}
