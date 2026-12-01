package api
import("bytes";"context";"crypto/ecdsa";"crypto/elliptic";"crypto/rand";"crypto/x509";"crypto/x509/pkix";"database/sql";"encoding/json";"fmt";"encoding/pem";"math/big";"net";"net/http";"net/http/httptest";"net/url";"strconv";"os";"path/filepath";"reflect";"sync";"testing";"time";_ "github.com/mattn/go-sqlite3";"github.com/get-rked/NaiveProxy/internal/database";"github.com/get-rked/NaiveProxy/internal/backup";"github.com/get-rked/NaiveProxy/internal/domains";"github.com/get-rked/NaiveProxy/internal/secretstore";"github.com/get-rked/NaiveProxy/internal/users";"github.com/get-rked/NaiveProxy/internal/tlsmanager";"github.com/get-rked/NaiveProxy/internal/upstreams";"github.com/caddyserver/forwardproxy/sessions")
type apiResolver struct{}
func(apiResolver)LookupIP(context.Context,string,string)([]net.IP,error){return []net.IP{net.ParseIP("192.0.2.10")},nil}
type statusRuntime struct{healthErr error}
func(statusRuntime)Apply(context.Context)error{return nil}
func(statusRuntime)Validate(context.Context)error{return nil}
func(statusRuntime)ConfigPreview()(string,error){return "",nil}
func(r statusRuntime)HealthCheck(context.Context)error{return r.healthErr}
func testHandler(t *testing.T,runtime ...RuntimeManager)http.Handler{t.Helper();db,e:=sql.Open("sqlite3","file:"+t.Name()+"?mode=memory&cache=shared");if e!=nil{t.Fatal(e)};db.SetMaxOpenConns(1);t.Cleanup(func(){db.Close()});if e:=database.Migrate(db);e!=nil{t.Fatal(e)};sec,e:=secretstore.Open(filepath.Join(t.TempDir(),"key"));if e!=nil{t.Fatal(e)};d:=domains.New(db,apiResolver{});s,e:=New(users.New(db,sec),"test-admin-token-should-be-at-least-32-bytes");if e!=nil{t.Fatal(e)};tlsSvc,e:=tlsmanager.New(db,filepath.Join(t.TempDir(),"certs"));if e!=nil{t.Fatal(e)};s.WithDomains(d).WithTLS(tlsSvc).WithUpstreams(upstreams.New(db,apiResolver{}));if len(runtime)>0{s.WithRuntime(runtime[0])};return s.Handler()}
func req(h http.Handler,m,p,b,token string)*httptest.ResponseRecorder{r:=httptest.NewRequest(m,p,bytes.NewBufferString(b));if token!=""{r.Header.Set("Authorization","Bearer "+token)};w:=httptest.NewRecorder();h.ServeHTTP(w,r);return w}
func TestAuthAndHealth(t *testing.T){h:=testHandler(t);if req(h,"GET","/api/health","","").Code!=200{t.Fatal("health")};if req(h,"GET","/api/v1/users","","").Code!=401{t.Fatal("auth")}}
func TestUserCRUDAndValidation(t *testing.T){h:=testHandler(t);token:="test-admin-token-should-be-at-least-32-bytes";w:=req(h,"POST","/api/v1/users",`{"username":"alice","password":"correct-horse-battery","traffic_limit_bytes":1000}`,token);if w.Code!=201{t.Fatalf("create %d %s",w.Code,w.Body.String())};if req(h,"GET","/api/v1/users","","bad").Code!=401{t.Fatal("bad token")};if req(h,"GET","/api/v1/users","","test-admin-token-should-be-at-least-32-bytes").Code!=200{t.Fatal("list")};if req(h,"POST","/api/v1/users",`{"username":"bob","password":"long-enough-password","extra":true}`,token).Code!=400{t.Fatal("unknown JSON field accepted")}}
func TestDomainAPI(t *testing.T){h:=testHandler(t);token:="test-admin-token-should-be-at-least-32-bytes";w:=req(h,"POST","/api/v1/domains",`{"hostname":"proxy.example.com","probe_domain":"gate.example.com","expected_ips":["192.0.2.10"]}`,token);if w.Code!=201{t.Fatalf("domain create %d %s",w.Code,w.Body.String())};if req(h,"GET","/api/v1/domains","","test-admin-token-should-be-at-least-32-bytes").Code!=200{t.Fatal("domain list")}}

func TestTLSListAPI(t *testing.T){h:=testHandler(t);w:=req(h,"GET","/api/v1/tls/certificates","","test-admin-token-should-be-at-least-32-bytes");if w.Code!=200{t.Fatalf("TLS list: %d %s",w.Code,w.Body.String())}}

func makeAPICertificate(t *testing.T)(string,string){
 t.Helper();key,e:=ecdsa.GenerateKey(elliptic.P256(),rand.Reader);if e!=nil{t.Fatal(e)}
 now:=time.Now();tmpl:=x509.Certificate{SerialNumber:big.NewInt(99),Subject:pkix.Name{CommonName:"proxy.example.com"},DNSNames:[]string{"proxy.example.com","gate.example.com"},NotBefore:now.Add(-time.Hour),NotAfter:now.Add(24*time.Hour),KeyUsage:x509.KeyUsageDigitalSignature,ExtKeyUsage:[]x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},BasicConstraintsValid:true}
 der,e:=x509.CreateCertificate(rand.Reader,&tmpl,&tmpl,&key.PublicKey,key);if e!=nil{t.Fatal(e)}
 keyDER,e:=x509.MarshalPKCS8PrivateKey(key);if e!=nil{t.Fatal(e)}
 return string(pem.EncodeToMemory(&pem.Block{Type:"CERTIFICATE",Bytes:der})),string(pem.EncodeToMemory(&pem.Block{Type:"PRIVATE KEY",Bytes:keyDER}))
}
func TestAssignCertificateAPI(t *testing.T){
 h:=testHandler(t);token:="test-admin-token-should-be-at-least-32-bytes"
 domainBody:=`{"hostname":"proxy.example.com","probe_domain":"gate.example.com","expected_ips":["192.0.2.10"]}`
 created:=req(h,"POST","/api/v1/domains",domainBody,token);if created.Code!=201{t.Fatalf("domain create: %d %s",created.Code,created.Body.String())}
 var domain map[string]any;if e:=json.Unmarshal(created.Body.Bytes(),&domain);e!=nil{t.Fatal(e)}
 certPEM,keyPEM:=makeAPICertificate(t);payload,_:=json.Marshal(map[string]any{"name":"shared","certificate_pem":certPEM,"private_key_pem":keyPEM,"domains":[]string{"proxy.example.com","gate.example.com"}})
 certResp:=req(h,"POST","/api/v1/tls/certificates",string(payload),token);if certResp.Code!=201{t.Fatalf("cert import: %d %s",certResp.Code,certResp.Body.String())}
 var cert map[string]any;if e:=json.Unmarshal(certResp.Body.Bytes(),&cert);e!=nil{t.Fatal(e)}
 assignBody,_:=json.Marshal(map[string]string{"certificate_id":cert["id"].(string)})
 assigned:=req(h,"PUT","/api/v1/domains/"+domain["id"].(string)+"/tls",string(assignBody),token);if assigned.Code!=200{t.Fatalf("assign: %d %s",assigned.Code,assigned.Body.String())}
 removed:=req(h,"DELETE","/api/v1/domains/"+domain["id"].(string)+"/tls","",token);if removed.Code!=204{t.Fatalf("unassign: %d %s",removed.Code,removed.Body.String())}
}

func TestAuthorizationRequiresBearerScheme(t *testing.T){
 h:=testHandler(t);r:=httptest.NewRequest(http.MethodGet,"/api/v1/users",nil)
 r.Header.Set("Authorization","test-admin-token-should-be-at-least-32-bytes")
 w:=httptest.NewRecorder();h.ServeHTTP(w,r);if w.Code!=http.StatusUnauthorized{t.Fatalf("raw token accepted: %d",w.Code)}
}

func TestBackupAPIListCreateDelete(t *testing.T){
 dir:=t.TempDir();if e:=os.Chmod(dir,0700);e!=nil{t.Fatal(e)}
 dbPath:=filepath.Join(dir,"manager.db");db,e:=sql.Open("sqlite3",dbPath);if e!=nil{t.Fatal(e)};defer db.Close()
 db.SetMaxOpenConns(1);if e:=database.Migrate(db);e!=nil{t.Fatal(e)}
 secrets,e:=secretstore.Open(dbPath+".key");if e!=nil{t.Fatal(e)}
 backups,e:=backup.New(db,dbPath,dir);if e!=nil{t.Fatal(e)};if e=backups.SetEncryptionKey(bytes.Repeat([]byte{0x42},32));e!=nil{t.Fatal(e)}
 token:="backup-api-test-token-at-least-32-bytes"
 server,e:=New(users.New(db,secrets),token);if e!=nil{t.Fatal(e)}
 h:=server.WithBackups(backups).Handler()
 if w:=req(h,"GET","/api/v1/backups","","");w.Code!=401{t.Fatalf("unauthenticated list: %d",w.Code)}
 created:=req(h,"POST","/api/v1/backups","",token);if created.Code!=201{t.Fatalf("create backup: %d %s",created.Code,created.Body.String())}
 var item backup.Archive;if e:=json.Unmarshal(created.Body.Bytes(),&item);e!=nil{t.Fatal(e)};if item.Name==""{t.Fatal("backup name missing")}
 listed:=req(h,"GET","/api/v1/backups","",token);if listed.Code!=200{t.Fatalf("list: %d %s",listed.Code,listed.Body.String())}
 deleted:=req(h,"DELETE","/api/v1/backups/"+item.Name,"",token);if deleted.Code!=204{t.Fatalf("delete: %d %s",deleted.Code,deleted.Body.String())}
 after:=req(h,"GET","/api/v1/backups","",token);if after.Code!=200||after.Body.String()!="[]\n"{t.Fatalf("list after delete: %d %s",after.Code,after.Body.String())}
}

func TestUserNaiveLinkRequiresAuthAndUsesReadyDomain(t *testing.T) {
 h:=testHandler(t)
 token:="test-admin-token-should-be-at-least-32-bytes"
 created:=req(h,http.MethodPost,"/api/v1/users",`{"username":"alice","password":"correct-horse-battery"}`,token)
 if created.Code!=http.StatusCreated{t.Fatalf("create user: %d %s",created.Code,created.Body.String())}
 var user users.User
 if err:=json.Unmarshal(created.Body.Bytes(),&user);err!=nil{t.Fatal(err)}
 expiry:=time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
 expiryBody,_:=json.Marshal(map[string]string{"expires_at":expiry})
 if w:=req(h,http.MethodPut,"/api/v1/users/"+user.ID+"/expiry",string(expiryBody),token);w.Code!=http.StatusOK{t.Fatalf("update expiry: %d %s",w.Code,w.Body.String())}
 domainResponse:=req(h,http.MethodPost,"/api/v1/domains",`{"hostname":"proxy.example.com","probe_domain":"gate.example.com","expected_ips":["192.0.2.10"]}`,token)
 if domainResponse.Code!=http.StatusCreated{t.Fatalf("create domain: %d %s",domainResponse.Code,domainResponse.Body.String())}
 var domain domains.Profile
 if err:=json.Unmarshal(domainResponse.Body.Bytes(),&domain);err!=nil{t.Fatal(err)}
 path:="/api/v1/users/"+user.ID+"/link?domain_id="+domain.ID
 if w:=req(h,http.MethodGet,path,"","");w.Code!=http.StatusUnauthorized{t.Fatalf("unauthenticated link request: %d",w.Code)}
 w:=req(h,http.MethodGet,path,"",token)
 if w.Code!=http.StatusOK{t.Fatalf("link request: %d %s",w.Code,w.Body.String())}
 var result struct{URL string `json:"url"`;Hostname string `json:"hostname"`}
 if err:=json.Unmarshal(w.Body.Bytes(),&result);err!=nil{t.Fatal(err)}
 parsedLink,parseErr:=url.Parse(result.URL)
 if parseErr!=nil{t.Fatalf("parse proxy link: %v",parseErr)}
 linkPassword,_:=parsedLink.User.Password()
 if parsedLink.Scheme!="naive+https"||parsedLink.User.Username()!="alice"||linkPassword!="correct-horse-battery"||parsedLink.Host!="proxy.example.com:443"||parsedLink.Query().Get("padding")!="true"||parsedLink.Fragment!="MyServer"||result.Hostname!="proxy.example.com"{t.Fatalf("unexpected proxy link: %+v",result)}
 if w:=req(h,http.MethodPatch,"/api/v1/users/"+user.ID+"/status",`{"status":"disabled"}`,token);w.Code!=http.StatusOK{t.Fatalf("disable user: %d %s",w.Code,w.Body.String())}
 if w:=req(h,http.MethodGet,path,"",token);w.Code!=http.StatusBadRequest{t.Fatalf("disabled user link must be rejected: %d %s",w.Code,w.Body.String())}
}

func TestRuntimeStatusAPIRequiresAuthAndReportsHealth(t *testing.T){
 rt:=&statusRuntime{}
 h:=testHandler(t,rt)
 if w:=req(h,"GET","/api/v1/runtime/status","","");w.Code!=http.StatusUnauthorized{t.Fatalf("unauthenticated status: %d",w.Code)}
 w:=req(h,"GET","/api/v1/runtime/status","","test-admin-token-should-be-at-least-32-bytes")
 if w.Code!=http.StatusOK||!bytes.Contains(w.Body.Bytes(),[]byte("\"caddy\":\"healthy\"")){t.Fatalf("healthy status: %d %s",w.Code,w.Body.String())}
 rt.healthErr=os.ErrPermission
 w=req(h,"GET","/api/v1/runtime/status","","test-admin-token-should-be-at-least-32-bytes")
 if w.Code!=http.StatusServiceUnavailable{t.Fatalf("unhealthy status: %d %s",w.Code,w.Body.String())}
}

func TestDomainCarrierModeControlsGeneratedLink(t *testing.T){
 h:=testHandler(t);token:="test-admin-token-should-be-at-least-32-bytes"
 domainBody:="{\"hostname\":\"proxy-quic.example.com\",\"probe_domain\":\"gate-quic.example.com\",\"carrier_mode\":\"quic\",\"expected_ips\":[\"192.0.2.10\"]}"
 domainResponse:=req(h,http.MethodPost,"/api/v1/domains",domainBody,token)
 if domainResponse.Code!=http.StatusCreated{t.Fatalf("domain create: %d %s",domainResponse.Code,domainResponse.Body.String())}
 var profile domains.Profile;if err:=json.Unmarshal(domainResponse.Body.Bytes(),&profile);err!=nil{t.Fatal(err)}
 userBody:="{\"username\":\"quic-user\",\"password\":\"correct-horse-battery\"}"
 userResponse:=req(h,http.MethodPost,"/api/v1/users",userBody,token)
 if userResponse.Code!=http.StatusCreated{t.Fatalf("user create: %d %s",userResponse.Code,userResponse.Body.String())}
 var user users.User;if err:=json.Unmarshal(userResponse.Body.Bytes(),&user);err!=nil{t.Fatal(err)}
 linkResponse:=req(h,http.MethodGet,"/api/v1/users/"+user.ID+"/link?domain_id="+profile.ID,"",token)
 if linkResponse.Code!=http.StatusOK{t.Fatalf("link: %d %s",linkResponse.Code,linkResponse.Body.String())}
 var link struct{URL string `json:"url"`;Carrier string `json:"carrier_mode"`}
 if err:=json.Unmarshal(linkResponse.Body.Bytes(),&link);err!=nil{t.Fatal(err)}
 parsed,err:=url.Parse(link.URL);if err!=nil{t.Fatal(err)}
 linkPassword,_:=parsed.User.Password()
 if parsed.Scheme!="naive+quic"||parsed.User.Username()!="quic-user"||linkPassword!="correct-horse-battery"||parsed.Host!="proxy-quic.example.com:443"||parsed.Query().Get("padding")!="true"||parsed.Fragment!="MyServer"||link.Carrier!="quic"{t.Fatalf("unexpected carrier link: %+v",link)}
 invalid:=req(h,http.MethodGet,"/api/v1/users/"+user.ID+"/link?domain_id="+profile.ID+"&carrier=https","",token)
 if invalid.Code!=http.StatusBadRequest{t.Fatalf("disallowed carrier returned %d: %s",invalid.Code,invalid.Body.String())}
}

func TestPublicUpstreamAPICRUD(t *testing.T){
 h:=testHandler(t);token:="test-admin-token-should-be-at-least-32-bytes"
 server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){w.WriteHeader(http.StatusNoContent)}));defer server.Close()
 _,portText,_:=net.SplitHostPort(server.Listener.Addr().String());port,err:=strconv.Atoi(portText);if err!=nil{t.Fatal(err)}
 body:=fmt.Sprintf("{\"hostname\":\"app.example.com\",\"port\":%d,\"expected_ips\":[\"192.0.2.10\"]}",port)
 created:=req(h,http.MethodPost,"/api/v1/upstreams",body,token)
 if created.Code!=http.StatusCreated{t.Fatalf("create upstream: %d %s",created.Code,created.Body.String())}
 var item upstreams.Upstream;if err:=json.Unmarshal(created.Body.Bytes(),&item);err!=nil{t.Fatal(err)}
 if item.Hostname!="app.example.com"||item.HTTPStatus!=http.StatusNoContent{t.Fatalf("unexpected upstream: %+v",item)}
 listed:=req(h,http.MethodGet,"/api/v1/upstreams","",token)
 if listed.Code!=http.StatusOK||!bytes.Contains(listed.Body.Bytes(),[]byte("app.example.com")){t.Fatalf("list upstreams: %d %s",listed.Code,listed.Body.String())}
 deleted:=req(h,http.MethodDelete,"/api/v1/upstreams/"+item.ID,"",token)
 if deleted.Code!=http.StatusNoContent{t.Fatalf("delete upstream: %d %s",deleted.Code,deleted.Body.String())}
}


type failOnceApplyRuntime struct{ calls int }
func(r *failOnceApplyRuntime)Apply(context.Context)error{r.calls++;if r.calls==1{return fmt.Errorf("simulated Caddy reload failure")};return nil}
func(*failOnceApplyRuntime)Validate(context.Context)error{return nil}
func(*failOnceApplyRuntime)ConfigPreview()(string,error){return "",nil}
func(*failOnceApplyRuntime)HealthCheck(context.Context)error{return nil}

func setupMutationServer(t *testing.T,rt RuntimeManager)(*Server,*users.Service){
 t.Helper()
 db,err:=sql.Open("sqlite3","file:"+t.Name()+"-mutation?mode=memory&cache=shared")
 if err!=nil{t.Fatal(err)}
 db.SetMaxOpenConns(1)
 t.Cleanup(func(){_ = db.Close()})
 if err:=database.Migrate(db);err!=nil{t.Fatal(err)}
 secret,err:=secretstore.Open(filepath.Join(t.TempDir(),"mutation.key"));if err!=nil{t.Fatal(err)}
 svc:=users.New(db,secret)
 server,err:=New(svc,"test-admin-token-should-be-at-least-32-bytes");if err!=nil{t.Fatal(err)}
 mu:=&sync.Mutex{}
 server.WithRuntime(rt).WithMutationLock(mu)
 return server,svc
}

func TestUserMutationsRollbackWhenCaddyApplyFails(t *testing.T){
 token:="test-admin-token-should-be-at-least-32-bytes"
 cases:=[]struct{name,method,path,body string;check func(*testing.T,*users.Service,string)}{
  {name:"disable",method:http.MethodPatch,path:"/status",body:`{"status":"disabled"}`,check:func(t *testing.T,svc *users.Service,id string){u,err:=svc.Get(id);if err!=nil{t.Fatal(err)};if u.Status!="active"{t.Fatalf("status not rolled back: %s",u.Status)}}},
  {name:"password",method:http.MethodPut,path:"/password",body:`{"password":"new-correct-horse-battery"}`,check:func(t *testing.T,svc *users.Service,id string){creds,err:=svc.Credentials();if err!=nil{t.Fatal(err)};if len(creds)!=1||creds[0].Password!="correct-horse-battery"{t.Fatalf("old password was not restored: %+v",creds)}}},
  {name:"traffic-limit",method:http.MethodPut,path:"/traffic-limit",body:`{"limit_bytes":1}`,check:func(t *testing.T,svc *users.Service,id string){u,err:=svc.Get(id);if err!=nil{t.Fatal(err)};if u.TrafficLimitBytes!=0||u.Status!="active"{t.Fatalf("traffic limit mutation was not rolled back: %+v",u)}}},
  {name:"expiry",method:http.MethodPut,path:"/expiry",body:`{"expires_at":"2099-01-01T00:00:00Z"}`,check:func(t *testing.T,svc *users.Service,id string){u,err:=svc.Get(id);if err!=nil{t.Fatal(err)};if u.ExpiresAt!=""{t.Fatalf("expiry mutation was not rolled back: %s",u.ExpiresAt)}}},
  {name:"delete",method:http.MethodDelete,path:"",body:"",check:func(t *testing.T,svc *users.Service,id string){if _,err:=svc.Snapshot(id);err!=nil{t.Fatalf("deleted user was not restored: %v",err)}}},
 }
 for _,tc:=range cases{t.Run(tc.name,func(t *testing.T){
  rt:=&failOnceApplyRuntime{}
  server,svc:=setupMutationServer(t,rt)
  created,err:=svc.Create("alice","correct-horse-battery","",0);if err!=nil{t.Fatal(err)}
  response:=req(server.Handler(),tc.method,"/api/v1/users/"+created.ID+tc.path,tc.body,token)
  if response.Code!=http.StatusServiceUnavailable{t.Fatalf("expected 503 after failed runtime apply, got %d: %s",response.Code,response.Body.String())}
  if rt.calls!=2{t.Fatalf("expected failed apply plus old-state reconciliation, got %d calls",rt.calls)}
  tc.check(t,svc,created.ID)
 })}
}

func TestCreateUserIsRemovedWhenCaddyApplyFails(t *testing.T){
 rt:=&failOnceApplyRuntime{}
 server,svc:=setupMutationServer(t,rt)
 response:=req(server.Handler(),http.MethodPost,"/api/v1/users",`{"username":"alice","password":"correct-horse-battery"}`,"test-admin-token-should-be-at-least-32-bytes")
 if response.Code!=http.StatusServiceUnavailable{t.Fatalf("expected 503, got %d: %s",response.Code,response.Body.String())}
 list,err:=svc.List();if err!=nil{t.Fatal(err)}
 if len(list)!=0{t.Fatalf("new user remained after failed Caddy apply: %+v",list)}
 if rt.calls!=2{t.Fatalf("expected runtime reconciliation after rollback, got %d calls",rt.calls)}
}

func TestUserSnapshotRestorePreservesEncryptedCredentialAndCounters(t *testing.T){
 server,svc:=setupMutationServer(t,&statusRuntime{})
 _=server
 user,err:=svc.Create("alice","correct-horse-battery","",0);if err!=nil{t.Fatal(err)}
 before,err:=svc.Snapshot(user.ID);if err!=nil{t.Fatal(err)}
 if err:=svc.SetTrafficLimit(user.ID,1024);err!=nil{t.Fatal(err)}
 if err:=svc.ChangePassword(user.ID,"different-correct-horse");err!=nil{t.Fatal(err)}
 if err:=svc.Restore(before);err!=nil{t.Fatal(err)}
 after,err:=svc.Snapshot(user.ID);if err!=nil{t.Fatal(err)}
 if !reflect.DeepEqual(before,after){t.Fatalf("snapshot mismatch after restore: before=%+v after=%+v",before,after)}
}

func TestUserListReportsActiveProxySession(t *testing.T) {
 t.Setenv("NAIVEPROXY_SESSIONS_PATH",filepath.Join(t.TempDir(),"sessions.json"))
 h:=testHandler(t)
 token:="test-admin-token-should-be-at-least-32-bytes"
 created:=req(h,http.MethodPost,"/api/v1/users",`{"username":"Alice","password":"correct-horse-battery"}`,token)
 if created.Code!=http.StatusCreated { t.Fatalf("create user: %d %s",created.Code,created.Body.String()) }
 release:=sessions.Begin("ALICE")
 defer release()
 response:=req(h,http.MethodGet,"/api/v1/users","",token)
 if response.Code!=http.StatusOK { t.Fatalf("list users: %d %s",response.Code,response.Body.String()) }
 var listed []struct { Username string `json:"username"`; Online bool `json:"online"` }
 if err:=json.Unmarshal(response.Body.Bytes(),&listed);err!=nil { t.Fatal(err) }
 if len(listed)!=1||!listed[0].Online { t.Fatalf("active session not reflected by API: %+v",listed) }
}
