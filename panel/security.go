package main

import (
 "crypto/hmac"
 "crypto/rand"
 "crypto/sha1"
 "crypto/sha256"
 "crypto/subtle"
 "encoding/base32"
 "encoding/binary"
 "encoding/hex"
 "encoding/json"
 "fmt"
 "io"
 "net/http"
 "net/url"
 "os"
 "strings"
 "time"
 "unicode/utf8"
)

func boundedText(value string,n int) string {
 value=strings.ToValidUTF8(value,"")
 value=strings.Map(func(r rune)rune{if r<32||r==127{return -1};return r},value)
 if len(value)>n {value=value[:n];for !utf8.ValidString(value){value=value[:len(value)-1]}}
 return value
}
func totpCode(secret string,step int64)string{
 key,err:=base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(secret);if err!=nil||len(key)<20||step<0{return ""}
 var counter [8]byte;binary.BigEndian.PutUint64(counter[:],uint64(step))
 mac:=hmac.New(sha1.New,key);_,_=mac.Write(counter[:]);sum:=mac.Sum(nil);offset:=int(sum[len(sum)-1]&15)
 return fmt.Sprintf("%06d",(binary.BigEndian.Uint32(sum[offset:offset+4])&0x7fffffff)%1000000)
}
func verifyTOTP(secret,code string,now time.Time,last int64)(int64,bool){
 if len(code)!=6{return 0,false}
 step:=now.Unix()/30
 for _,candidate:=range []int64{step,step-1,step+1}{if candidate>last&&subtle.ConstantTimeCompare([]byte(totpCode(secret,candidate)),[]byte(code))==1{return candidate,true}}
 return 0,false
}
func sessionPublicID(id string)string{sum:=sha256.Sum256([]byte(id));return hex.EncodeToString(sum[:])}
func (a *authManager) securityInfo(w http.ResponseWriter,r *http.Request){
 current,_,_:=a.session(r)
 a.mu.Lock();defer a.mu.Unlock()
 sessions:=[]map[string]any{};now:=time.Now()
 for id,s:=range a.sessions{if now.After(s.Expires){delete(a.sessions,id);continue};sessions=append(sessions,map[string]any{"id":sessionPublicID(id),"current":id==current,"ip":s.IP,"agent":s.Agent,"created_at":s.Created,"expires_at":s.Expires})}
 blocked:=[]map[string]any{};for ip,v:=range a.attempts{if now.Before(v.BlockedUntil){blocked=append(blocked,map[string]any{"ip":ip,"until":v.BlockedUntil})}}
 writeJSON(w,200,map[string]any{"totp_enabled":a.file.TOTPSecret!="","passkeys":len(ownerKeys(a.file).Credentials),"sessions":sessions,"blocked":blocked})
}
func strictSecurityJSON(w http.ResponseWriter,r *http.Request,out any)bool{
 r.Body=http.MaxBytesReader(w,r.Body,4096);d:=json.NewDecoder(r.Body);d.DisallowUnknownFields()
 if d.Decode(out)!=nil||d.Decode(new(any))!=io.EOF{http.Error(w,"invalid request",400);return false};return true
}
func (a *authManager) setupTOTP(w http.ResponseWriter,r *http.Request){
 var in struct{Password string `json:"password"`};if !strictSecurityJSON(w,r,&in){return}
 if !a.allowLogin(clientIP(r)){http.Error(w,"too many attempts",429);return}
 id,_,ok:=a.session(r);if !ok{http.Error(w,"authentication required",401);return}
 if !a.acquireHashSlot(){http.Error(w,"authentication busy",429);return};defer a.releaseHashSlot()
 a.mu.Lock();defer a.mu.Unlock()
 if a.file.TOTPSecret!=""{http.Error(w,"TOTP already enabled",409);return}
 if !passwordMatchesRecord(a.file,in.Password){http.Error(w,"invalid password",403);return}
 session,ok:=a.sessions[id];if !ok{http.Error(w,"session expired",401);return}
 var raw [20]byte;if _,err:=rand.Read(raw[:]);err!=nil{http.Error(w,"TOTP unavailable",500);return}
 secret:=base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(raw[:]);session.PendingTOTP=secret;session.PendingUntil=time.Now().Add(5*time.Minute);session.PendingTries=0;a.sessions[id]=session
 uri:=url.URL{Scheme:"otpauth",Host:"totp",Path:"/NaiveProxy:"+a.file.Username,RawQuery:url.Values{"secret":{secret},"issuer":{"NaiveProxy"},"algorithm":{"SHA1"},"digits":{"6"},"period":{"30"}}.Encode()}
 writeJSON(w,200,map[string]string{"secret":secret,"uri":uri.String()})
}
func (a *authManager) enableTOTP(w http.ResponseWriter,r *http.Request){
 var in struct{Code string `json:"code"`};if !strictSecurityJSON(w,r,&in){return}
 id,_,ok:=a.session(r);if !ok{http.Error(w,"authentication required",401);return}
 a.mu.Lock();defer a.mu.Unlock()
 session,ok:=a.sessions[id]
 if !ok||a.file.TOTPSecret!=""||session.PendingTOTP==""||time.Now().After(session.PendingUntil){http.Error(w,"TOTP setup expired",409);return}
 if session.PendingTries>=5{session.PendingTOTP="";a.sessions[id]=session;http.Error(w,"TOTP setup expired",429);return}
 step,ok:=verifyTOTP(session.PendingTOTP,in.Code,time.Now(),0);if !ok{session.PendingTries++;a.sessions[id]=session;http.Error(w,"invalid code",400);return}
 next:=a.file;next.RecoveryCodes="";next.TOTPSecret=session.PendingTOTP;next.TOTPLastStep=step
 if err:=writeAuthFile(a.path,next);err!=nil{http.Error(w,"cannot save TOTP",500);return}
 a.file=next;session.PendingTOTP="";session.PendingUntil=time.Time{};session.PendingTries=0;a.sessions=map[string]panelSession{id:session}
 writeJSON(w,200,map[string]bool{"totp_enabled":true})
}
func (a *authManager) disableTOTP(w http.ResponseWriter,r *http.Request){
 var in struct{Password string `json:"password"`;Code string `json:"code"`};if !strictSecurityJSON(w,r,&in){return}
 if !a.allowLogin(clientIP(r)){http.Error(w,"too many attempts",429);return}
 id,_,ok:=a.session(r);if !ok{http.Error(w,"authentication required",401);return}
 if !a.acquireHashSlot(){http.Error(w,"authentication busy",429);return};defer a.releaseHashSlot()
 a.mu.Lock();defer a.mu.Unlock()
 session,ok:=a.sessions[id];if !ok{http.Error(w,"session expired",401);return}
 if a.file.TOTPSecret==""{writeJSON(w,200,map[string]bool{"totp_enabled":false});return}
 if !passwordMatchesRecord(a.file,in.Password){http.Error(w,"invalid credentials",403);return}
 if _,ok:=verifyTOTP(a.file.TOTPSecret,in.Code,time.Now(),a.file.TOTPLastStep);!ok{
  check:=a.file
  if !check.consumeRecovery(in.Code){http.Error(w,"invalid credentials",403);return}
 }
 next:=a.file;next.TOTPSecret="";next.TOTPLastStep=0;next.RecoveryCodes=""
 if err:=writeAuthFile(a.path,next);err!=nil{http.Error(w,"cannot save TOTP",500);return}
 a.file=next;a.sessions=map[string]panelSession{id:session};writeJSON(w,200,map[string]bool{"totp_enabled":false})
}
func (a *authManager) revokeSession(w http.ResponseWriter,r *http.Request){
 var in struct{ID string `json:"id"`};if !strictSecurityJSON(w,r,&in){return};current,_,_:=a.session(r)
 a.mu.Lock();defer a.mu.Unlock()
 for id:=range a.sessions{if id!=current&&(in.ID=="others"||sessionPublicID(id)==in.ID){delete(a.sessions,id)}}
 writeJSON(w,200,map[string]string{"status":"revoked"})
}
func resetTOTPFile(path string)error{
 if os.Geteuid()!=0{return fmt.Errorf("TOTP recovery requires root")}
 data,err:=os.ReadFile(path);if err!=nil{return err};var record authFile
 if err=json.Unmarshal(data,&record);err!=nil{return err}
 record.TOTPSecret="";record.TOTPLastStep=0;record.RecoveryCodes="";return writeAuthFile(path,record)
}
func(s *server) rotateSubscription(w http.ResponseWriter,r *http.Request){
 var in struct{Username string `json:"username"`};if !strictSecurityJSON(w,r,&in){return}
 if !panelUsernamePattern.MatchString(in.Username){http.Error(w,"invalid username",400);return}
 var result userSubscriptionResponse
 if err:=s.manager.call(r.Context(),"users.subscription.rotate",map[string]string{"username":in.Username},&result);err!=nil{http.Error(w,"subscription rotation failed",503);return}
 writeJSON(w,200,map[string]string{"status":"rotated"})
}

// Recovery codes are independent 128-bit random values. Persist only digests
// and replace the entire set on rotation. authFile must remain comparable.
func recoveryDigest(code string) string {
 sum:=sha256.Sum256([]byte("naiveproxy-panel/recovery/v1/"+code))
 return hex.EncodeToString(sum[:])
}

func newRecoverySet()(string,[]string,error){
 var digests,codes []string
 for i:=0;i<8;i++{
  var raw [16]byte
  if _,err:=rand.Read(raw[:]);err!=nil{return "",nil,err}
  code:=hex.EncodeToString(raw[:])
  codes=append(codes,code)
  digests=append(digests,recoveryDigest(code))
 }
 return strings.Join(digests,","),codes,nil
}

func (record *authFile) consumeRecovery(code string)bool{
 if len(code)!=32 || record.TOTPSecret=="" || record.RecoveryCodes=="" {return false}
 want:=recoveryDigest(code)
 parts:=strings.Split(record.RecoveryCodes,",")
 found:=-1
 for i,digest:=range parts{
  if subtle.ConstantTimeCompare([]byte(want),[]byte(digest))==1{found=i}
 }
 if found<0{return false}
 record.RecoveryCodes=strings.Join(append(parts[:found],parts[found+1:]...),",")
 return true
}

func (a *authManager) recoveryCodes(w http.ResponseWriter,r *http.Request){
 w.Header().Set("Cache-Control","no-store")
 var in struct{Password,Code string}
 if !strictSecurityJSON(w,r,&in){return}
 if !a.allowLogin(clientIP(r))||!a.acquireHashSlot(){http.Error(w,"too many attempts",429);return}
 defer a.releaseHashSlot()
 id,_,ok:=a.session(r)
 if !ok{http.Error(w,"session expired",401);return}
 a.mu.Lock()
 next:=a.file
 a.mu.Unlock()
 if next.TOTPSecret==""||!passwordMatchesRecord(next,in.Password){http.Error(w,"invalid credentials",403);return}
 step,ok:=verifyTOTP(next.TOTPSecret,in.Code,time.Now(),next.TOTPLastStep)
 if !ok{http.Error(w,"invalid TOTP",403);return}
 digests,codes,err:=newRecoverySet()
 if err!=nil{http.Error(w,"randomness unavailable",500);return}
 a.mu.Lock()
 defer a.mu.Unlock()
 session,ok:=a.sessions[id]
 if !ok||time.Now().After(session.Expires)||next!=a.file{http.Error(w,"session expired",401);return}
 next.TOTPLastStep=step
 next.RecoveryCodes=digests
 if writeAuthFile(a.path,next)!=nil{http.Error(w,"storage unavailable",503);return}
 a.file=next
 a.sessions=map[string]panelSession{id:session}
 writeJSON(w,200,map[string]any{"codes":codes})
}
