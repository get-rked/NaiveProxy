package main

import (
	"crypto/rand"
 "crypto/rsa"
 "crypto/sha256"
 "crypto/x509"
 "encoding/pem"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"sync"
	"time"

	"golang.org/x/crypto/argon2"
)

const (
	authCookieName = "np_panel_session"
	authMemoryKiB uint32 = 64 * 1024
	authIterations uint32 = 3
	authParallelism uint8 = 2
	authKeyLength uint32 = 32
)

type authFile struct {
 Keys string `json:"passkeys,omitempty"`
 Team string `json:"team,omitempty"`
	Username string `json:"username"`
	Salt string `json:"salt"`
	Hash string `json:"hash"`
	BasePath string `json:"base_path"`
 RecoveryCiphertext string `json:"recovery_ciphertext,omitempty"`
 RecoveryCodes string `json:"recovery_codes,omitempty"`
 TOTPSecret string `json:"totp_secret,omitempty"`
 TOTPLastStep int64 `json:"totp_last_step,omitempty"`
}

type initialCredentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
	BasePath string `json:"base_path"`
}

type panelSession struct {
 Role,Member string
	CSRF string
	Expires time.Time
 Created time.Time
 IP string
 Agent string
 PendingTOTP string
 PendingUntil time.Time
 PendingTries int
}

type loginAttempt struct {
	Count int
	Window time.Time
	BlockedUntil time.Time
}

type authManager struct {
 challenges map[string]passkeyAttempt
	path string
	mu sync.Mutex
	file authFile
	sessions map[string]panelSession
	attempts map[string]loginAttempt
	hashSlots chan struct{}
 adminNetworks []*net.IPNet
 sessionLifetime func() time.Duration
 onLogin func()
}

var adminRecoveryPublicKey string

var basePathPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{32,64}$`)

func randomToken(bytes int) (string, error) {
	value := make([]byte, bytes)
	if _, err := rand.Read(value); err != nil { return "", err }
	return base64.RawURLEncoding.EncodeToString(value), nil
}

func initializeAdmin(path string) (initialCredentials, error) {
	var result initialCredentials
	if _, err := os.Lstat(path); err == nil { return result, errors.New("administrator auth file already exists") } else if !os.IsNotExist(err) { return result, err }
	username, err := randomToken(9); if err != nil { return result, err }
	password, err := randomToken(32); if err != nil { return result, err }
	basePath, err := randomToken(24); if err != nil { return result, err }
	salt := make([]byte, 16); if _, err := rand.Read(salt); err != nil { return result, err }
	hash := argon2.IDKey([]byte(password), salt, authIterations, authMemoryKiB, authParallelism, authKeyLength)
	record := authFile{Username:username, Salt:base64.RawStdEncoding.EncodeToString(salt), Hash:base64.RawStdEncoding.EncodeToString(hash), BasePath:basePath}
	if err := setAdminRecovery(&record,password); err != nil { return result,err }
 if err := writeAuthFile(path, record); err != nil { return result, err }
	return initialCredentials{Username:username, Password:password, BasePath:basePath}, nil
}

func writeAuthFile(path string, record authFile) error {
	if !basePathPattern.MatchString(record.BasePath) || strings.TrimSpace(record.Username)=="" { return errors.New("invalid administrator auth record") }
	data, err := json.Marshal(record); if err != nil { return err }
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil { return err }
	tmp, err := os.CreateTemp(filepath.Dir(path), ".panel-auth-*"); if err != nil { return err }
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0600); err != nil { tmp.Close(); return err }
	if _, err := tmp.Write(append(data, '\n')); err != nil { tmp.Close(); return err }
	if err := tmp.Sync(); err != nil { tmp.Close(); return err }
	if err := tmp.Close(); err != nil { return err }
	return os.Rename(tmpName, path)
}

func ownedByCurrentUser(info os.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && stat.Uid == uint32(os.Geteuid())
}

func newAuthManager(path string) (*authManager, error) {
	dirInfo, err := os.Lstat(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	if !dirInfo.IsDir() || dirInfo.Mode()&os.ModeSymlink != 0 || dirInfo.Mode().Perm() != 0700 || !ownedByCurrentUser(dirInfo) {
		return nil, errors.New("auth directory must be owned by the service account with permissions 0700")
	}
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm() != 0600 || !ownedByCurrentUser(info) {
		return nil, errors.New("auth file must be owned by the service account with permissions 0600")
	}
	data, err := os.ReadFile(path); if err != nil { return nil, err }
	var record authFile
	if err := json.Unmarshal(data, &record); err != nil { return nil, err }
	salt, e1 := base64.RawStdEncoding.DecodeString(record.Salt)
	hash, e2 := base64.RawStdEncoding.DecodeString(record.Hash)
	if e1 != nil || e2 != nil || len(salt)<16 || len(hash)!=int(authKeyLength) || !basePathPattern.MatchString(record.BasePath) || record.Username=="" { return nil, errors.New("invalid auth file") }
	return &authManager{path:path,file:record,sessions:map[string]panelSession{},attempts:map[string]loginAttempt{},hashSlots:make(chan struct{},2)},nil
}

func passwordMatchesRecord(record authFile, password string) bool {
	salt, err := base64.RawStdEncoding.DecodeString(record.Salt)
	if err != nil {
		return false
	}
	expected, err := base64.RawStdEncoding.DecodeString(record.Hash)
	if err != nil {
		return false
	}
	actual := argon2.IDKey([]byte(password), salt, authIterations, authMemoryKiB, authParallelism, authKeyLength)
	return subtle.ConstantTimeCompare(actual, expected) == 1
}

func (a *authManager) acquireHashSlot() bool {
	select {
	case a.hashSlots <- struct{}{}:
		return true
	default:
		return false
	}
}

func (a *authManager) releaseHashSlot() {
	<-a.hashSlots
}

func (a *authManager) passwordMatches(password string) bool {
	a.mu.Lock()
	record := a.file
	a.mu.Unlock()
	return passwordMatchesRecord(record, password)
}

func clientIP(r *http.Request) string {
	// Caddy overwrites X-Real-IP from the connection's remote host before proxying.
	peerHost, _, _ := net.SplitHostPort(r.RemoteAddr)
 if peer:=net.ParseIP(peerHost);peer!=nil&&peer.IsLoopback(){
 if forwarded := strings.TrimSpace(r.Header.Get("X-Real-IP")); forwarded != "" {
		if ip := net.ParseIP(forwarded); ip != nil {
			return ip.String()
		}
		if host, _, err := net.SplitHostPort(forwarded); err == nil {
			if ip := net.ParseIP(host); ip != nil {
				return ip.String()
			}
		}
	}
 }
 host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil {
		return host
	}
	return r.RemoteAddr
}

func (a *authManager) allowLogin(ip string) bool {
	a.mu.Lock(); defer a.mu.Unlock()
	now:=time.Now(); for key,v:=range a.attempts {if now.After(v.BlockedUntil)&&now.Sub(v.Window)>10*time.Minute{delete(a.attempts,key)}}
 if len(a.attempts)>=4096 {if _,exists:=a.attempts[ip];!exists{return false}}
 entry:=a.attempts[ip]
	if now.Before(entry.BlockedUntil) { return false }
	if now.Sub(entry.Window)>time.Minute { entry=loginAttempt{Window:now} }
	entry.Count++
	if entry.Count>8 { entry.BlockedUntil=now.Add(5*time.Minute); a.attempts[ip]=entry; return false }
	a.attempts[ip]=entry
	return true
}

func (a *authManager) cookiePath() string {
	a.mu.Lock();defer a.mu.Unlock()
 return "/" + a.file.BasePath + "/"
}

func (a *authManager) login(w http.ResponseWriter,r *http.Request) {
	if r.Method!=http.MethodPost { http.Error(w,"method not allowed",http.StatusMethodNotAllowed); return }
	ip:=clientIP(r); if !a.permitted(ip){http.Error(w,"forbidden",403);return}; if panelIPBanned(panelBanDir,ip,time.Now()) || !a.allowLogin(ip) { http.Error(w,"too many attempts",http.StatusTooManyRequests); return }
	var input struct{ Username string `json:"username"`; Password string `json:"password"`; Code string `json:"code"` }
	if !strictSecurityJSON(w,r,&input) { return }
	if !a.acquireHashSlot() { http.Error(w,"authentication is busy",http.StatusTooManyRequests); return }
	defer a.releaseHashSlot()
	a.mu.Lock()
	record := a.file
	a.mu.Unlock()
	primary:=record
 var role string
 if staff,ok:=primary.staff()[input.Username];ok && input.Username!=primary.Username&&(staff.Role=="operator"||staff.Role=="viewer")&&staff.Secret!=""{
  role=staff.Role
  record=authFile{Username:input.Username,Salt:staff.Salt,Hash:staff.Hash,TOTPSecret:staff.Secret,TOTPLastStep:staff.Last,BasePath:primary.BasePath}
 }
 usernameOK:=subtle.ConstantTimeCompare([]byte(input.Username),[]byte(record.Username))==1
	passwordOK:=passwordMatchesRecord(record, input.Password)
	if !usernameOK || !passwordOK { panelLoginFailure(ip); http.Error(w,"invalid credentials",http.StatusUnauthorized); return }
	id,err:=randomToken(32); if err!=nil { http.Error(w,"session unavailable",http.StatusInternalServerError); return }
	csrf,err:=randomToken(24); if err!=nil { http.Error(w,"session unavailable",http.StatusInternalServerError); return }
	a.mu.Lock()
	if a.file != primary {
		a.mu.Unlock()
		http.Error(w, "invalid credentials", http.StatusUnauthorized)
		return
	}
	if record.TOTPSecret!="" {
  step,ok:=verifyTOTP(record.TOTPSecret,input.Code,time.Now(),record.TOTPLastStep)
  if !ok && !record.consumeRecovery(input.Code) {a.mu.Unlock();panelLoginFailure(ip);http.Error(w,"invalid or missing TOTP code",http.StatusUnauthorized);return}
  if ok {record.TOTPLastStep=step}
  if role!=""{
   members:=primary.staff()
   staff:=members[input.Username]
   staff.Last=step
   members[input.Username]=staff
   primary.setStaff(members)
   record=primary
  }
  if err:=writeAuthFile(a.path,record);err!=nil{a.mu.Unlock();http.Error(w,"authentication storage unavailable",http.StatusServiceUnavailable);return}
  a.file=record
 }
 a.issueSession(w,r,ip,id,csrf,role,input.Username,record.BasePath)
}

// The caller holds a.mu after checking the authentication record.
// Release it before writing to a client.
func(a *authManager)issueSession(w http.ResponseWriter,r *http.Request,ip,id,csrf,role,username,path string){
 now:=time.Now()
 for key,v:=range a.sessions {if now.After(v.Expires){delete(a.sessions,key)}}
 if len(a.sessions)>=128 {a.mu.Unlock();http.Error(w,"too many sessions",http.StatusTooManyRequests);return}
 lifetime:=12*time.Hour
 if a.sessionLifetime!=nil {lifetime=a.sessionLifetime()}
 a.sessions[id]=panelSession{Role:role,Member:username,CSRF:csrf,Expires:now.Add(lifetime),Created:now,IP:ip,Agent:boundedText(r.UserAgent(),256)}
	delete(a.attempts,ip)
	a.mu.Unlock()
	http.SetCookie(w,&http.Cookie{Name:authCookieName,Value:id,Path:"/"+path+"/",HttpOnly:true,Secure:true,SameSite:http.SameSiteStrictMode,Expires:now.Add(lifetime),MaxAge:int(lifetime/time.Second)})
	writeJSON(w,http.StatusOK,map[string]string{"csrf_token":csrf,"username":username})
 if a.onLogin!=nil{a.onLogin()}
}

func (a *authManager) session(r *http.Request) (string,panelSession,bool) {
	if len(a.adminNetworks)>0 && !a.permitted(clientIP(r)){return "",panelSession{},false}
	cookie,err:=r.Cookie(authCookieName); if err!=nil { return "",panelSession{},false }
	a.mu.Lock(); defer a.mu.Unlock()
	session,ok:=a.sessions[cookie.Value]
	if !ok || time.Now().After(session.Expires) { delete(a.sessions,cookie.Value); return "",panelSession{},false }
	return cookie.Value,session,true
}

func (a *authManager) require(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter,r *http.Request) {
		_,session,ok:=a.session(r); if !ok { http.Error(w,"authentication required",http.StatusUnauthorized); return }
  if !roleAllows(session.Role,r.Method,r.URL.Path){http.Error(w,"forbidden",403);return}
		next.ServeHTTP(w,r)
	})
}

func (a *authManager) csrfExempt(next http.Handler) http.Handler { return next }

func (a *authManager) csrf(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter,r *http.Request) {
		_,session,ok:=a.session(r)
		provided:=r.Header.Get("X-CSRF-Token")
		if !ok || provided=="" || subtle.ConstantTimeCompare([]byte(provided),[]byte(session.CSRF))!=1 { http.Error(w,"invalid CSRF token",http.StatusForbidden); return }
		next.ServeHTTP(w,r)
	})
}

func (a *authManager) logout(w http.ResponseWriter,r *http.Request) {
	id,_,ok:=a.session(r); if ok { a.mu.Lock(); delete(a.sessions,id); a.mu.Unlock() }
	http.SetCookie(w,&http.Cookie{Name:authCookieName,Value:"",Path:a.cookiePath(),HttpOnly:true,Secure:true,SameSite:http.SameSiteStrictMode,MaxAge:-1})
	writeJSON(w,http.StatusOK,map[string]string{"status":"logged_out"})
}

// The existing combined route remains compatible with older installed frontends.
// Each new route accepts exactly its own fields and preserves the other credential.
func (a *authManager) accountInfo(w http.ResponseWriter,r *http.Request) {
 _,session,_:=a.session(r)
 a.mu.Lock();username:=a.file.Username;a.mu.Unlock()
 if session.Role!=""{username=session.Member}
 w.Header().Set("Cache-Control","no-store")
 result:=map[string]string{"username":username}
 if session.Role!=""{result["role"]=session.Role}
 writeJSON(w,http.StatusOK,result)
}

func (a *authManager) changeCredentials(w http.ResponseWriter,r *http.Request) {
 var input struct{CurrentPassword string `json:"current_password"`;Username string `json:"username"`;NewPassword string `json:"new_password"`}
 if !strictSecurityJSON(w,r,&input){return}
 a.saveCredentials(w,r,input.CurrentPassword,&input.Username,&input.NewPassword)
}
func (a *authManager) changeUsername(w http.ResponseWriter,r *http.Request) {
 var input struct{CurrentPassword string `json:"current_password"`;Username string `json:"username"`}
 if !strictSecurityJSON(w,r,&input){return}
 a.saveCredentials(w,r,input.CurrentPassword,&input.Username,nil)
}
func (a *authManager) changePassword(w http.ResponseWriter,r *http.Request) {
 var input struct{CurrentPassword string `json:"current_password"`;NewPassword string `json:"new_password"`}
 if !strictSecurityJSON(w,r,&input){return}
 a.saveCredentials(w,r,input.CurrentPassword,nil,&input.NewPassword)
}
func (a *authManager) saveCredentials(w http.ResponseWriter,r *http.Request,currentPassword string,username,newPassword *string) {
 if username==nil&&newPassword==nil {http.Error(w,"no credential change requested",http.StatusBadRequest);return}
 if username!=nil&&(len(*username)<3||len(*username)>64||strings.TrimSpace(*username)!=*username||strings.IndexFunc(*username,func(c rune)bool{return c<32||c==127})>=0){
  http.Error(w,"Логин должен содержать от 3 до 64 символов без управляющих символов и крайних пробелов.",http.StatusBadRequest);return
 }
 if newPassword!=nil&&(len(*newPassword)<16||len(*newPassword)>256){
  http.Error(w,"Новый пароль должен содержать от 16 до 256 байт.",http.StatusBadRequest);return
 }
 if len(currentPassword)==0||len(currentPassword)>256{
  http.Error(w,"Введите текущий пароль.",http.StatusBadRequest);return
 }
 if !a.allowLogin(clientIP(r)){http.Error(w,"Слишком много попыток. Повторите позже.",http.StatusTooManyRequests);return}
 if !a.acquireHashSlot(){http.Error(w,"authentication is busy",http.StatusTooManyRequests);return}
 defer a.releaseHashSlot()
 a.mu.Lock()
 defer a.mu.Unlock()
 // Recheck the session while holding the auth lock. A concurrent credential
 // change must not let an already revoked session overwrite the new record.
 cookie,err:=r.Cookie(authCookieName)
 if err!=nil{http.Error(w,"authentication required",http.StatusUnauthorized);return}
 session,ok:=a.sessions[cookie.Value]
 if !ok||time.Now().After(session.Expires){http.Error(w,"authentication required",http.StatusUnauthorized);return}
 record:=a.file
 if !passwordMatchesRecord(record,currentPassword){
  // A wrong confirmation password is not an expired session.
  http.Error(w,"Текущий пароль указан неверно.",http.StatusBadRequest);return
 }
 if username!=nil{if _,taken:=record.staff()[*username];taken{http.Error(w,"Имя занято",409);return};record.Username=*username}
 if newPassword!=nil{
  salt:=make([]byte,16)
  if _,err:=rand.Read(salt);err!=nil{http.Error(w,"cannot update credentials",http.StatusInternalServerError);return}
  hash:=argon2.IDKey([]byte(*newPassword),salt,authIterations,authMemoryKiB,authParallelism,authKeyLength)
  record.Salt=base64.RawStdEncoding.EncodeToString(salt)
  record.Keys=""
  record.Hash=base64.RawStdEncoding.EncodeToString(hash)
  if err:=setAdminRecovery(&record,*newPassword);err!=nil{http.Error(w,"cannot save credentials",http.StatusInternalServerError);return}
 }
 // Preserve basePath, TOTP secret and replay counter. A username-only change
 // must preserve even the exact salt, hash and encrypted recovery password.
 if err:=writeAuthFile(a.path,record);err!=nil{http.Error(w,"cannot save credentials",http.StatusInternalServerError);return}
 a.file=record
 a.sessions=map[string]panelSession{}
 http.SetCookie(w,&http.Cookie{Name:authCookieName,Value:"",Path:"/"+record.BasePath+"/",HttpOnly:true,Secure:true,SameSite:http.SameSiteStrictMode,MaxAge:-1})
 writeJSON(w,http.StatusOK,map[string]string{"status":"credentials_updated"})
}



// updateAdminCredentials replaces administrator credentials using Argon2id.
func updateAdminCredentials(path, username, password string) error {
	if len(username) < 3 || len(username) > 64 || strings.TrimSpace(username) != username {
		return errors.New("administrator username must be 3–64 characters without surrounding whitespace")
	}
	if len(password) < 16 || len(password) > 256 {
		return errors.New("administrator password must be 16–256 characters")
	}
	data, err := os.ReadFile(path)
	if err != nil { return err }
	var record authFile
	if err := json.Unmarshal(data, &record); err != nil { return err }
	if !basePathPattern.MatchString(record.BasePath) { return errors.New("invalid administrator auth record") }
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil { return err }
	hash := argon2.IDKey([]byte(password), salt, authIterations, authMemoryKiB, authParallelism, authKeyLength)
	if _,taken:=record.staff()[username];taken{return errors.New("administrator name is already in use")}
 record.Username = username
	record.Salt = base64.RawStdEncoding.EncodeToString(salt)
	record.Keys=""
 record.Hash = base64.RawStdEncoding.EncodeToString(hash)
 if err:=setAdminRecovery(&record,password);err!=nil{return err}
	return writeAuthFile(path, record)
}

func updatePanelBasePath(path, basePath string) error {
	if !basePathPattern.MatchString(basePath) { return errors.New("invalid panel base path") }
	data, err := os.ReadFile(path)
	if err != nil { return err }
	var record authFile
	if err := json.Unmarshal(data, &record); err != nil { return err }
	record.BasePath = basePath
	return writeAuthFile(path, record)
}


// generateAdminCredentials creates new random administrator credentials and
// replaces the stored Argon2id verifier while preserving the panel base path.
func generateAdminCredentials(path string) (initialCredentials, error) {
	var result initialCredentials
	data, err := os.ReadFile(path)
	if err != nil { return result, err }
	var record authFile
	if err := json.Unmarshal(data, &record); err != nil { return result, err }
	if !basePathPattern.MatchString(record.BasePath) { return result, errors.New("invalid administrator auth record") }
	username, err := randomToken(9)
	if err != nil { return result, err }
	password, err := randomToken(32)
	if err != nil { return result, err }
	if err := updateAdminCredentials(path, username, password); err != nil { return result, err }
	return initialCredentials{Username: username, Password: password, BasePath: record.BasePath}, nil
}

func setAdminRecovery(record *authFile,password string) error {
 record.RecoveryCiphertext=""
 if adminRecoveryPublicKey=="" {return nil}
 info,err:=os.Lstat(adminRecoveryPublicKey);if err!=nil{return err}
 stat,ok:=info.Sys().(*syscall.Stat_t)
 if !info.Mode().IsRegular()||info.Mode().Perm()&0022!=0||!ok||(stat.Uid!=0&&stat.Uid!=uint32(os.Geteuid())){return errors.New("unsafe recovery public key")}
 raw,err:=os.ReadFile(adminRecoveryPublicKey);if err!=nil{return err}
 block,_:=pem.Decode(raw);if block==nil{return errors.New("invalid recovery public key")}
 parsed,err:=x509.ParsePKIXPublicKey(block.Bytes);if err!=nil{return err}
 key,ok:=parsed.(*rsa.PublicKey);if !ok||key.N.BitLen()<3072{return errors.New("invalid recovery RSA key")}
 encrypted,err:=rsa.EncryptOAEP(sha256.New(),rand.Reader,key,[]byte(password),[]byte("naiveproxy-admin-recovery-v1"));if err!=nil{return err}
 record.RecoveryCiphertext=base64.RawStdEncoding.EncodeToString(encrypted)
 return nil
}

func showAdminCredentials(path,keyPath string)(initialCredentials,error){
 var result initialCredentials
 if os.Geteuid()!=0{return result,errors.New("administrator recovery requires root")}
 data,err:=os.ReadFile(path);if err!=nil{return result,err}
 var record authFile
 if err=json.Unmarshal(data,&record);err!=nil{return result,err}
 result.Username=record.Username;result.BasePath=record.BasePath
 if record.RecoveryCiphertext==""{return result,nil}
 info,err:=os.Lstat(keyPath);if err!=nil{return result,err}
 if !info.Mode().IsRegular()||info.Mode().Perm()!=0600||!ownedByCurrentUser(info){return result,errors.New("unsafe recovery private key")}
 raw,err:=os.ReadFile(keyPath);if err!=nil{return result,err}
 block,_:=pem.Decode(raw);if block==nil{return result,errors.New("invalid recovery private key")}
 parsed,err:=x509.ParsePKCS8PrivateKey(block.Bytes);if err!=nil{return result,err}
 key,ok:=parsed.(*rsa.PrivateKey);if !ok{return result,errors.New("invalid recovery RSA key")}
 encrypted,err:=base64.RawStdEncoding.DecodeString(record.RecoveryCiphertext);if err!=nil{return result,err}
 password,err:=rsa.DecryptOAEP(sha256.New(),rand.Reader,key,encrypted,[]byte("naiveproxy-admin-recovery-v1"));if err!=nil{return result,err}
 if !passwordMatchesRecord(record,string(password)){return result,errors.New("recovered password does not match current credentials")}
 result.Password=string(password)
 return result,nil
}

func (a *authManager) permitted(address string) bool {
 if len(a.adminNetworks)==0{return true}
 ip:=net.ParseIP(address)
 for _,network:=range a.adminNetworks {if network.Contains(ip){return true}}
 return false
}

func (a *authManager) readNetworks(path string) error {
 data,err:=os.ReadFile(path)
 if os.IsNotExist(err){return nil}
 if err!=nil{return err}
 var networks []*net.IPNet
 for _,line:=range strings.Split(string(data),"\n"){
  addr,_,_:=strings.Cut(line,"#")
  if strings.TrimSpace(addr)=="" {continue}
  _,network,err:=net.ParseCIDR(strings.TrimSpace(addr))
  if err!=nil{return err}
  networks=append(networks,network)
 }
 if len(networks)==0{return errors.New("empty administrator allowlist")}
 a.adminNetworks=networks
 return nil
}
