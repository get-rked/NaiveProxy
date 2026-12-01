package api
import (
 "context"
 "crypto/rand"
 "crypto/sha256"
 "encoding/hex"
 "crypto/subtle"
 "encoding/json"
 "errors"
 "fmt"
 "io"
 "net"
 "net/http"
 "net/netip"
 "os"
 "path/filepath"
 "strings"
 "sync"
 "time"

 "github.com/get-rked/NaiveProxy/internal/backup"
 "github.com/get-rked/NaiveProxy/internal/domains"
 "github.com/get-rked/NaiveProxy/internal/tlsmanager"
 "github.com/get-rked/NaiveProxy/internal/users"
 "github.com/caddyserver/forwardproxy/sessions"
 "github.com/get-rked/NaiveProxy/internal/upstreams"
)
type RuntimeManager interface{Apply(context.Context)error;Validate(context.Context)error;ConfigPreview()(string,error);HealthCheck(context.Context)error}
type Server struct{users *users.Service;domains *domains.Service;tls *tlsmanager.Service;login string;passwordHash [32]byte;sessionMu sync.Mutex;sessions map[[32]byte]time.Time;runtime RuntimeManager;backups *backup.Service;upstreams *upstreams.Service;webDir string;mutationMu *sync.Mutex}
func New(s *users.Service,login,password string)(*Server,error){if s==nil{return nil,fmt.Errorf("users service не настроен")};if len(login)<3||len(login)>64{return nil,fmt.Errorf("логин должен содержать от 3 до 64 символов")};if len(password)<16{return nil,fmt.Errorf("пароль панели должен содержать не менее 16 символов")};return &Server{users:s,login:login,passwordHash:sha256.Sum256([]byte(password)),sessions:make(map[[32]byte]time.Time)},nil}
func(s *Server)WithDomains(d *domains.Service)*Server{s.domains=d;return s}
func(s *Server)WithTLS(t *tlsmanager.Service)*Server{s.tls=t;return s}
func(s *Server)WithRuntime(r RuntimeManager)*Server{s.runtime=r;return s}
func(s *Server)WithBackups(b *backup.Service)*Server{s.backups=b;return s}
func(s *Server)WithUpstreams(u *upstreams.Service)*Server{s.upstreams=u;return s}
func(s *Server)WithWebDir(dir string)*Server{s.webDir=dir;return s}
func(s *Server)WithMutationLock(mu *sync.Mutex)*Server{s.mutationMu=mu;return s}
func(s *Server)lockUserMutation()func(){if s.mutationMu==nil{return func(){}};s.mutationMu.Lock();return s.mutationMu.Unlock}
func(s *Server)applyUserMutation(ctx context.Context,rollback func()error)error{
 applyErr:=s.applyRuntime(ctx);if applyErr==nil{return nil}
 rollbackErr:=rollback()
 retryCtx,cancel:=context.WithTimeout(context.Background(),30*time.Second);retryErr:=s.applyRuntime(retryCtx);cancel()
 if rollbackErr!=nil{return fmt.Errorf("Caddy apply failed (%v); database rollback failed (%v); reconciliation result: %v",applyErr,rollbackErr,retryErr)}
 if retryErr!=nil{return fmt.Errorf("Caddy apply failed (%v); database change was rolled back, but runtime reconciliation failed: %v",applyErr,retryErr)}
 return fmt.Errorf("Caddy apply failed; database change was rolled back and previous runtime configuration restored: %w",applyErr)
}
func(s *Server)Handler()http.Handler{return http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
 w.Header().Set("X-Content-Type-Options","nosniff");w.Header().Set("X-Frame-Options","DENY");w.Header().Set("Referrer-Policy","no-referrer");w.Header().Set("Cache-Control","no-store")
 w.Header().Set("Content-Security-Policy","default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'")
 if strings.HasPrefix(r.URL.Path,"/api/")||r.URL.Path=="/api"{s.serve(w,r);return}
 if s.webDir!=""{if r.Method!=http.MethodGet&&r.Method!=http.MethodHead{method(w);return};clean:=filepath.Clean("/"+r.URL.Path);target:=filepath.Join(s.webDir,clean);if info,e:=os.Stat(target);e==nil&&!info.IsDir(){http.ServeFile(w,r,target);return};http.ServeFile(w,r,filepath.Join(s.webDir,"index.html"));return}
 s.serve(w,r)
})}
// requestClientIP trusts X-Forwarded-For only when the immediate peer is loopback.
// The manager listens on loopback behind Caddy, which supplies the client address.
func requestClientIP(r *http.Request) string {
	remoteHost, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		remoteHost = r.RemoteAddr
	}
	remoteAddr, err := netip.ParseAddr(remoteHost)
	if err != nil {
		return remoteHost
	}
	remoteAddr = remoteAddr.Unmap()
	if !remoteAddr.IsLoopback() {
		return remoteAddr.String()
	}

	forwarded := strings.Split(r.Header.Get("X-Forwarded-For"), ",")
	if len(forwarded) > 0 {
		candidate, parseErr := netip.ParseAddr(strings.TrimSpace(forwarded[len(forwarded)-1]))
		if parseErr == nil {
			return candidate.Unmap().String()
		}
	}
	return remoteAddr.String()
}

func(s *Server)loginHandler(w http.ResponseWriter,r *http.Request){
 var in struct{Login string;Password string}
 if err:=decode(w,r,&in);err!=nil{errOut(w,400,"некорректный запрос");return}
 loginOK:=subtle.ConstantTimeCompare([]byte(in.Login),[]byte(s.login))==1
 candidate:=sha256.Sum256([]byte(in.Password));passOK:=subtle.ConstantTimeCompare(candidate[:],s.passwordHash[:])==1
 if !loginOK||!passOK{remote:=requestClientIP(r);fmt.Fprintf(os.Stderr,"NAIVEPROXY_ADMIN_AUTH_FAILURE remote_ip=%s\n",remote);errOut(w,401,"неверный логин или пароль");return}
 raw:=make([]byte,32);if _,err:=rand.Read(raw);err!=nil{errOut(w,500,"не удалось создать сессию");return}
 digest:=sha256.Sum256(raw);expires:=time.Now().Add(12*time.Hour)
 s.sessionMu.Lock();for key,expiry:=range s.sessions{if time.Now().After(expiry){delete(s.sessions,key)}};s.sessions[digest]=expires;s.sessionMu.Unlock()
 http.SetCookie(w,&http.Cookie{Name:"np_session",Value:hex.EncodeToString(raw),Path:"/",HttpOnly:true,Secure:true,SameSite:http.SameSiteStrictMode,Expires:expires,MaxAge:43200})
 jsonOut(w,200,map[string]string{"status":"ok"})
}
func(s *Server)validSession(r *http.Request)bool{
 c,err:=r.Cookie("np_session");if err!=nil{return false};raw,err:=hex.DecodeString(c.Value);if err!=nil||len(raw)!=32{return false}
 digest:=sha256.Sum256(raw);now:=time.Now();s.sessionMu.Lock();defer s.sessionMu.Unlock();expiry,ok:=s.sessions[digest];if !ok||now.After(expiry){delete(s.sessions,digest);return false};return true
}
func(s *Server)logoutHandler(w http.ResponseWriter,r *http.Request){
 if c,err:=r.Cookie("np_session");err==nil{if raw,e:=hex.DecodeString(c.Value);e==nil{digest:=sha256.Sum256(raw);s.sessionMu.Lock();delete(s.sessions,digest);s.sessionMu.Unlock()}}
 http.SetCookie(w,&http.Cookie{Name:"np_session",Value:"",Path:"/",HttpOnly:true,Secure:true,SameSite:http.SameSiteStrictMode,MaxAge:-1});jsonOut(w,200,map[string]string{"status":"ok"})
}
func(s *Server)applyRuntime(ctx context.Context)error{if s.runtime==nil{return nil};return s.runtime.Apply(ctx)}

func(s *Server)serve(w http.ResponseWriter,r *http.Request){
 if r.URL.Path=="/api/health"&&r.Method==http.MethodGet{jsonOut(w,200,map[string]string{"status":"ok"});return}
 if r.URL.Path=="/api/auth/login"&&r.Method==http.MethodPost{s.loginHandler(w,r);return}
 if r.URL.Path=="/api/auth/session"&&r.Method==http.MethodGet{if s.validSession(r){jsonOut(w,200,map[string]string{"status":"ok"})}else{errOut(w,401,"требуется вход в панель")};return}
 if r.URL.Path=="/api/auth/logout"&&r.Method==http.MethodPost{s.logoutHandler(w,r);return}
 if !s.validSession(r){remote:=requestClientIP(r);fmt.Fprintf(os.Stderr,"NAIVEPROXY_ADMIN_AUTH_FAILURE remote_ip=%s\n",remote);errOut(w,401,"требуется вход в панель");return}
 if strings.HasPrefix(r.URL.Path,"/api/v1/upstreams"){s.serveUpstreams(w,r);return}
 if strings.HasPrefix(r.URL.Path,"/api/v1/domains"){s.serveDomains(w,r);return}
 if strings.HasPrefix(r.URL.Path,"/api/v1/runtime/"){s.serveRuntime(w,r);return}
 if strings.HasPrefix(r.URL.Path,"/api/v1/backups"){s.serveBackups(w,r);return}
	if strings.HasPrefix(r.URL.Path,"/api/v1/tls/certificates"){s.serveTLS(w,r);return}
 if r.URL.Path=="/api/v1/users"{switch r.Method{case http.MethodGet:w.Header().Set("Cache-Control","no-store, no-cache, must-revalidate, private");w.Header().Set("Pragma","no-cache");v,e:=s.users.List();if e!=nil{errOut(w,500,"ошибка чтения");return};type userWithSession struct{users.User;Online bool `json:"online"`};onlineUsers:=sessions.OnlineUsers();out:=make([]userWithSession,0,len(v));for _,u:=range v{out=append(out,userWithSession{User:u,Online:onlineUsers[strings.ToLower(strings.TrimSpace(u.Username))]})};jsonOut(w,200,out);case http.MethodPost:var in struct{Username string `json:"username"`;Password string `json:"password"`;ExpiresAt string `json:"expires_at"`;TrafficLimitBytes int64 `json:"traffic_limit_bytes"`};if e:=decode(w,r,&in);e!=nil{errOut(w,400,e.Error());return};unlock:=s.lockUserMutation();defer unlock();u,e:=s.users.Create(in.Username,in.Password,in.ExpiresAt,in.TrafficLimitBytes);if e!=nil{errOut(w,400,e.Error());return};if e:=s.applyUserMutation(r.Context(),func()error{return s.users.Delete(u.ID)});e!=nil{errOut(w,503,e.Error());return};jsonOut(w,201,u);default:method(w)};return}
 if !strings.HasPrefix(r.URL.Path,"/api/v1/users/"){http.NotFound(w,r);return};p:=strings.Split(strings.TrimPrefix(r.URL.Path,"/api/v1/users/"),"/");if len(p)<1||p[0]==""||len(p)>2{http.NotFound(w,r);return};id:=p[0]
 if len(p)==1{switch r.Method{case http.MethodGet:u,e:=s.users.Get(id);if e!=nil{errOut(w,404,"пользователь не найден");return};jsonOut(w,200,u);case http.MethodDelete:unlock:=s.lockUserMutation();defer unlock();snapshot,e:=s.users.Snapshot(id);if e!=nil{errOut(w,404,"пользователь не найден");return};if e:=s.users.Delete(id);e!=nil{errOut(w,404,"пользователь не найден");return};if e:=s.applyUserMutation(r.Context(),func()error{return s.users.Restore(snapshot)});e!=nil{errOut(w,503,e.Error());return};w.WriteHeader(204);default:method(w)};return}
 switch p[1]{case "status":if r.Method!=http.MethodPatch{method(w);return};var in struct{Status string `json:"status"`};if e:=decode(w,r,&in);e!=nil{errOut(w,400,e.Error());return};unlock:=s.lockUserMutation();defer unlock();snapshot,e:=s.users.Snapshot(id);if e!=nil{errOut(w,404,"пользователь не найден");return};if e:=s.users.SetStatus(id,in.Status);e!=nil{errOut(w,400,e.Error());return};if e:=s.applyUserMutation(r.Context(),func()error{return s.users.Restore(snapshot)});e!=nil{errOut(w,503,e.Error());return};jsonOut(w,200,map[string]string{"status":in.Status})
 case "password":if r.Method!=http.MethodPut{method(w);return};var in struct{Password string `json:"password"`};if e:=decode(w,r,&in);e!=nil{errOut(w,400,e.Error());return};unlock:=s.lockUserMutation();defer unlock();snapshot,e:=s.users.Snapshot(id);if e!=nil{errOut(w,404,"пользователь не найден");return};if e:=s.users.ChangePassword(id,in.Password);e!=nil{errOut(w,400,e.Error());return};if e:=s.applyUserMutation(r.Context(),func()error{return s.users.Restore(snapshot)});e!=nil{errOut(w,503,e.Error());return};w.WriteHeader(204)
 case "traffic-limit":if r.Method!=http.MethodPut{method(w);return};var in struct{Limit int64 `json:"limit_bytes"`};if e:=decode(w,r,&in);e!=nil{errOut(w,400,e.Error());return};unlock:=s.lockUserMutation();defer unlock();snapshot,e:=s.users.Snapshot(id);if e!=nil{errOut(w,404,"пользователь не найден");return};if e:=s.users.SetTrafficLimit(id,in.Limit);e!=nil{errOut(w,400,e.Error());return};if e:=s.applyUserMutation(r.Context(),func()error{return s.users.Restore(snapshot)});e!=nil{errOut(w,503,e.Error());return};w.WriteHeader(204)
 case "expiry":if r.Method!=http.MethodPut{method(w);return};var in struct{ExpiresAt string `json:"expires_at"`};if e:=decode(w,r,&in);e!=nil{errOut(w,400,e.Error());return};unlock:=s.lockUserMutation();defer unlock();snapshot,e:=s.users.Snapshot(id);if e!=nil{errOut(w,404,"пользователь не найден");return};if e:=s.users.SetExpiry(id,in.ExpiresAt);e!=nil{errOut(w,400,e.Error());return};if e:=s.applyUserMutation(r.Context(),func()error{return s.users.Restore(snapshot)});e!=nil{errOut(w,503,e.Error());return};jsonOut(w,200,map[string]string{"expires_at":in.ExpiresAt})
 case "link":if r.Method!=http.MethodGet{method(w);return};if s.domains==nil{errOut(w,503,"менеджер доменов не инициализирован");return};domainID:=r.URL.Query().Get("domain_id");if domainID==""{errOut(w,400,"укажите domain_id");return};profile,e:=s.domains.Get(domainID);if e!=nil{errOut(w,404,"профиль домена не найден");return};if profile.Status!="ready"{errOut(w,400,"доменный профиль не готов");return};carrier:=r.URL.Query().Get("carrier");if carrier==""{carrier=profile.CarrierMode;if carrier==""||carrier=="both"{carrier="https"}};if profile.CarrierMode!="both"&&profile.CarrierMode!=""&&carrier!=profile.CarrierMode{errOut(w,400,"выбранный carrier mode не разрешён для домена");return};if carrier!="https"&&carrier!="quic"{errOut(w,400,"carrier mode должен быть https или quic");return};client:=r.URL.Query().Get("client");if client==""{client="naive"};var link string;if client=="shadowrocket"{if carrier!="https"{errOut(w,400,"Shadowrocket поддерживает только HTTPS / HTTP/2 для этого экспорта");return};link,e=s.users.ProxyURLForShadowrocket(id,profile.Hostname)}else if client=="naive"{link,e=s.users.ProxyURLForCarrier(id,profile.Hostname,carrier)}else{errOut(w,400,"неподдерживаемый формат клиента");return};if e!=nil{errOut(w,400,e.Error());return};jsonOut(w,200,map[string]string{"url":link,"hostname":profile.Hostname,"carrier_mode":carrier,"client":client})
 default:http.NotFound(w,r)}
}
func(s *Server)serveDomains(w http.ResponseWriter,r *http.Request){
 if s.domains==nil{errOut(w,503,"менеджер доменов не инициализирован");return}
 if strings.HasPrefix(r.URL.Path,"/api/v1/domains/") {
  parts:=strings.Split(strings.TrimPrefix(r.URL.Path,"/api/v1/domains/"),"/")
  if len(parts)==2&&parts[0]!=""&&parts[1]=="tls" {
   if s.tls==nil{errOut(w,503,"TLS manager не инициализирован");return}
   if r.Method==http.MethodGet{c,e:=s.tls.ForDomain(parts[0]);if e!=nil{errOut(w,404,"сертификат не назначен");return};jsonOut(w,200,c);return}
   if r.Method==http.MethodPut{var in struct{CertificateID string `json:"certificate_id"`};if e:=decode(w,r,&in);e!=nil{errOut(w,400,e.Error());return};if e:=s.tls.AssignToDomain(parts[0],in.CertificateID);e!=nil{errOut(w,400,e.Error());return};c,e:=s.tls.ForDomain(parts[0]);if e!=nil{errOut(w,500,"не удалось получить назначенный сертификат");return};if e:=s.applyRuntime(r.Context());e!=nil{errOut(w,503,"назначение сохранено, но Caddy не обновлён: "+e.Error());return};jsonOut(w,200,c);return}
   if r.Method==http.MethodDelete{if e:=s.tls.UnassignDomain(parts[0]);e!=nil{errOut(w,404,e.Error());return};if e:=s.applyRuntime(r.Context());e!=nil{errOut(w,503,"назначение снято, но Caddy не обновлён: "+e.Error());return};w.WriteHeader(204);return}
   method(w);return
  }
 }

 if r.URL.Path=="/api/v1/domains"{switch r.Method{case http.MethodGet:v,e:=s.domains.List();if e!=nil{errOut(w,500,"ошибка чтения доменов");return};jsonOut(w,200,v)
 case http.MethodPost:var in struct{Hostname string `json:"hostname"`;ProbeDomain string `json:"probe_domain"`;CarrierMode string `json:"carrier_mode"`;ExpectedIPs []string `json:"expected_ips"`};if e:=decode(w,r,&in);e!=nil{errOut(w,400,e.Error());return};ctx,cancel:=context.WithTimeout(r.Context(),10*time.Second);defer cancel();p,e:=s.domains.AddWithCarrier(ctx,in.Hostname,in.ProbeDomain,in.ExpectedIPs,in.CarrierMode);if e!=nil{errOut(w,400,e.Error());return};if e:=s.applyRuntime(r.Context());e!=nil{errOut(w,503,"домен сохранён, но Caddy не обновлён: "+e.Error());return};jsonOut(w,201,p)
 default:method(w)};return}
 if !strings.HasPrefix(r.URL.Path,"/api/v1/domains/")||r.Method!=http.MethodDelete{http.NotFound(w,r);return};id:=strings.TrimPrefix(r.URL.Path,"/api/v1/domains/");if id==""||strings.Contains(id,"/"){http.NotFound(w,r);return};if e:=s.domains.Delete(id);e!=nil{errOut(w,404,"профиль домена не найден");return};if e:=s.applyRuntime(r.Context());e!=nil{errOut(w,503,"домен удалён, но Caddy не обновлён: "+e.Error());return};w.WriteHeader(204)
}
func decode(w http.ResponseWriter,r *http.Request,dst any)error{return decodeLimit(w,r,dst,64*1024)}
func decodeLimit(w http.ResponseWriter,r *http.Request,dst any,max int64)error{r.Body=http.MaxBytesReader(w,r.Body,max);d:=json.NewDecoder(r.Body);d.DisallowUnknownFields();if e:=d.Decode(dst);e!=nil{return fmt.Errorf("некорректный JSON: %w",e)};var extra any;if e:=d.Decode(&extra);e!=io.EOF{return errors.New("ожидается один JSON-объект")};return nil}
func(s *Server)serveTLS(w http.ResponseWriter,r *http.Request){
 if s.tls==nil{errOut(w,503,"TLS manager не инициализирован");return}
 if r.URL.Path=="/api/v1/tls/certificates"{
  switch r.Method{
  case http.MethodGet:list,e:=s.tls.List();if e!=nil{errOut(w,500,"ошибка чтения сертификатов");return};jsonOut(w,200,list)
  case http.MethodPost:
   var in struct{Name string `json:"name"`;CertificatePEM string `json:"certificate_pem"`;PrivateKeyPEM string `json:"private_key_pem"`;Domains []string `json:"domains"`}
   if e:=decodeLimit(w,r,&in,2*1024*1024);e!=nil{errOut(w,400,e.Error());return}
   cert,e:=s.tls.Import(in.Name,[]byte(in.CertificatePEM),[]byte(in.PrivateKeyPEM),in.Domains);if e!=nil{errOut(w,400,e.Error());return};jsonOut(w,201,cert)
  default:method(w)
  };return
 }
 if !strings.HasPrefix(r.URL.Path,"/api/v1/tls/certificates/")||r.Method!=http.MethodDelete{http.NotFound(w,r);return}
 id:=strings.TrimPrefix(r.URL.Path,"/api/v1/tls/certificates/");if id==""||strings.Contains(id,"/"){http.NotFound(w,r);return}
 if e:=s.tls.Delete(id);e!=nil{errOut(w,404,"сертификат не найден");return};if e:=s.applyRuntime(r.Context());e!=nil{errOut(w,503,"сертификат удалён, но Caddy не обновлён: "+e.Error());return};w.WriteHeader(204)
}
func jsonOut(w http.ResponseWriter,code int,v any){w.Header().Set("Content-Type","application/json; charset=utf-8");w.WriteHeader(code);_ = json.NewEncoder(w).Encode(v)}
func errOut(w http.ResponseWriter,code int,msg string){jsonOut(w,code,map[string]string{"error":msg})}
func method(w http.ResponseWriter){errOut(w,405,"метод не поддерживается")}

func(s *Server)serveRuntime(w http.ResponseWriter,r *http.Request){
 if s.runtime==nil{errOut(w,503,"runtime manager не инициализирован");return}
 switch r.URL.Path{
 case "/api/v1/runtime/status":if r.Method!=http.MethodGet{method(w);return};ctx,cancel:=context.WithTimeout(r.Context(),5*time.Second);defer cancel();if e:=s.runtime.HealthCheck(ctx);e!=nil{errOut(w,503,"Caddy health-check failed: "+e.Error());return};jsonOut(w,200,map[string]string{"status":"ok","manager":"healthy","caddy":"healthy","checked_at":time.Now().UTC().Format(time.RFC3339)})
 case "/api/v1/runtime/config":if r.Method!=http.MethodGet{method(w);return};v,e:=s.runtime.ConfigPreview();if e!=nil{errOut(w,400,e.Error());return};jsonOut(w,200,map[string]string{"config":v})
 case "/api/v1/runtime/validate":if r.Method!=http.MethodPost{method(w);return};ctx,cancel:=context.WithTimeout(r.Context(),30*time.Second);defer cancel();if e:=s.runtime.Validate(ctx);e!=nil{errOut(w,400,e.Error());return};jsonOut(w,200,map[string]string{"status":"valid"})
 case "/api/v1/runtime/apply":if r.Method!=http.MethodPost{method(w);return};ctx,cancel:=context.WithTimeout(r.Context(),30*time.Second);defer cancel();if e:=s.runtime.Apply(ctx);e!=nil{errOut(w,400,e.Error());return};jsonOut(w,200,map[string]string{"status":"applied"})
 default:http.NotFound(w,r)
 }
}

func(s *Server)serveBackups(w http.ResponseWriter,r *http.Request){
 if s.backups==nil{errOut(w,503,"backup manager не инициализирован");return}
 switch r.URL.Path{
 case "/api/v1/backups":
  if r.Method==http.MethodGet{items,e:=s.backups.List();if e!=nil{errOut(w,500,e.Error());return};jsonOut(w,200,items);return}
  if r.Method==http.MethodPost{ctx,cancel:=context.WithTimeout(r.Context(),2*time.Minute);defer cancel();name,e:=s.backups.CreateDefault(ctx);if e!=nil{errOut(w,500,e.Error());return};items,e:=s.backups.List();if e!=nil{errOut(w,500,e.Error());return};for _,item:=range items{if item.Name==filepath.Base(name){jsonOut(w,201,item);return}};jsonOut(w,201,map[string]string{"name":filepath.Base(name)});return}
  method(w);return
 default:
  if !strings.HasPrefix(r.URL.Path,"/api/v1/backups/")||r.Method!=http.MethodDelete{http.NotFound(w,r);return}
  name:=strings.TrimPrefix(r.URL.Path,"/api/v1/backups/")
  if strings.Contains(name,"/"){errOut(w,400,"invalid backup name");return}
  if e:=s.backups.Delete(name);e!=nil{errOut(w,404,e.Error());return};w.WriteHeader(204)
 }
}

func(s *Server)serveUpstreams(w http.ResponseWriter,r *http.Request){
 if s.upstreams==nil{errOut(w,503,"public_upstream service не настроен");return}
 if r.URL.Path=="/api/v1/upstreams/discover"{
  if r.Method!=http.MethodGet{method(w);return}
  ctx,cancel:=context.WithTimeout(r.Context(),10*time.Second);defer cancel()
  candidates,err:=s.upstreams.Discover(ctx);if err!=nil{errOut(w,500,err.Error());return}
  jsonOut(w,200,candidates);return
 }
 if r.URL.Path=="/api/v1/upstreams"{
  switch r.Method{
  case http.MethodGet:
   items,err:=s.upstreams.List();if err!=nil{errOut(w,500,"ошибка чтения public_upstream");return};jsonOut(w,200,items)
  case http.MethodPost:
   var in struct{Hostname string `json:"hostname"`;Port int `json:"port"`;ExpectedIPs []string `json:"expected_ips"`}
   if err:=decode(w,r,&in);err!=nil{errOut(w,400,err.Error());return}
   ctx,cancel:=context.WithTimeout(r.Context(),15*time.Second);item,err:=s.upstreams.Add(ctx,in.Hostname,in.Port,in.ExpectedIPs);cancel()
   if err!=nil{errOut(w,400,err.Error());return}
   applyCtx,applyCancel:=context.WithTimeout(r.Context(),30*time.Second);err=s.applyRuntime(applyCtx);applyCancel()
   if err!=nil{_,_ = s.upstreams.Delete(item.ID);errOut(w,503,"upstream сохранён, но Caddy не обновлён: "+err.Error());return}
   jsonOut(w,201,item)
  default:method(w)
  }
  return
 }
 if !strings.HasPrefix(r.URL.Path,"/api/v1/upstreams/"){http.NotFound(w,r);return}
 id:=strings.TrimPrefix(r.URL.Path,"/api/v1/upstreams/")
 if id==""||strings.Contains(id,"/"){http.NotFound(w,r);return}
 if r.Method!=http.MethodDelete{method(w);return}
 item,err:=s.upstreams.Delete(id);if err!=nil{errOut(w,404,err.Error());return}
 ctx,cancel:=context.WithTimeout(r.Context(),30*time.Second);err=s.applyRuntime(ctx);cancel()
 if err!=nil{restoreErr:=s.upstreams.Restore(item);if restoreErr!=nil{errOut(w,503,"удаление upstream не применено; восстановление записи не удалось: "+restoreErr.Error());return};errOut(w,503,"upstream восстановлен в базе, но Caddy не обновлён: "+err.Error());return}
 w.WriteHeader(http.StatusNoContent)
}
