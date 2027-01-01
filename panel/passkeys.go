package main

import (
 "bytes"
 "crypto/sha256"
 "encoding/json"
 "net/http"
 "net/url"
 "strings"
 "time"

 "github.com/go-webauthn/webauthn/protocol"
 "github.com/go-webauthn/webauthn/webauthn"
)

type passkeyOwner struct{
 Name string
 ID [32]byte
 Credentials []webauthn.Credential
}
func (u passkeyOwner) WebAuthnID()[]byte{return u.ID[:]}
func (u passkeyOwner) WebAuthnName()string{return u.Name}
func (u passkeyOwner) WebAuthnDisplayName()string{return u.Name}
func (u passkeyOwner) WebAuthnCredentials()[]webauthn.Credential{return u.Credentials}

func ownerKeys(file authFile)passkeyOwner{
 owner:=passkeyOwner{Name:file.Username,ID:sha256.Sum256([]byte("naiveproxy-owner/"+file.Salt))}
 if file.Keys!=""&&json.Unmarshal([]byte(file.Keys),&owner.Credentials)!=nil{owner.Credentials=nil}
 return owner
}
type passkeyAttempt struct{
 Register bool
 Session,Origin string
 Expires time.Time
 UserID [32]byte
 Keys [32]byte
 Data webauthn.SessionData
}
func(a *authManager)passkey(w http.ResponseWriter,r *http.Request){
 w.Header().Set("Cache-Control","no-store")
 ip:=clientIP(r)
 origin:=r.Header.Get("Origin")
 site,err:=url.Parse(origin)
 if err!=nil||origin!="https://"+r.Host||site.Hostname()==""||site.User!=nil||!a.permitted(ip)||panelIPBanned(panelBanDir,ip,time.Now()){
  http.Error(w,"forbidden",403);return
 }
 register:=!strings.HasPrefix(r.URL.Path,"/api/key/login/")
 first:=!strings.HasSuffix(r.URL.Path,"/finish")
 if !register&&!a.allowLogin(ip){http.Error(w,"too many attempts",429);return}
 var session string
 if register{
  id,current,ok:=a.session(r)
  if !ok||current.Role!=""{http.Error(w,"forbidden",403);return}
  session=id
  if first{
   var in struct{Password,Code string}
   if !strictSecurityJSON(w,r,&in){return}
   if !a.reauthenticate(r,in.Password,in.Code){http.Error(w,"invalid password or TOTP",422);return}
  }
 }
 rp,err:=webauthn.New(&webauthn.Config{RPID:site.Hostname(),RPDisplayName:"NaiveProxy Manager",RPOrigins:[]string{origin},
  AuthenticatorSelection:protocol.AuthenticatorSelection{UserVerification:protocol.VerificationRequired}})
 if err!=nil{http.Error(w,"invalid origin",400);return}
 a.mu.Lock()
 record:=a.file
 user:=ownerKeys(record)
 if register{
  if current,ok:=a.sessions[session];!ok||time.Now().After(current.Expires){a.mu.Unlock();http.Error(w,"session expired",401);return}
 }
 if r.URL.Path=="/api/key/remove"{
  record.Keys=""
  if writeAuthFile(a.path,record)!=nil{a.mu.Unlock();http.Error(w,"write failed",503);return}
  a.file=record
  a.challenges=nil
  a.sessions=map[string]panelSession{session:a.sessions[session]}
  a.mu.Unlock()
  writeJSON(w,200,true);return
 }
 now:=time.Now()
 for k,v:=range a.challenges{if now.After(v.Expires){delete(a.challenges,k)}}
 if first{
  if len(a.challenges)>=128||register&&len(user.Credentials)>=8{a.mu.Unlock();http.Error(w,"limit",429);return}
  var options any
  var data *webauthn.SessionData
  if register{
   options,data,err=rp.BeginRegistration(user,webauthn.WithExclusions(webauthn.Credentials(user.Credentials).CredentialDescriptors()))
  }else{
   options,data,err=rp.BeginLogin(user,webauthn.WithUserVerification(protocol.VerificationRequired))
  }
  nonce,e:=randomToken(24)
  if err!=nil||e!=nil{a.mu.Unlock();http.Error(w,"passkey unavailable",400);return}
  if a.challenges==nil{a.challenges=map[string]passkeyAttempt{}}
  a.challenges[nonce]=passkeyAttempt{Register:register,Session:session,Origin:origin,UserID:user.ID,Keys:sha256.Sum256([]byte(record.Keys)),Expires:now.Add(2*time.Minute),Data:*data}
  a.mu.Unlock()
  writeJSON(w,200,map[string]any{"token":nonce,"options":options});return
 }
 token:=r.Header.Get("X-NP-Challenge")
 attempt,ok:=a.challenges[token]
 delete(a.challenges,token)
 a.mu.Unlock()
 if !ok||attempt.Origin!=origin||attempt.Register!=register||attempt.Session!=session||user.ID!=attempt.UserID||attempt.Keys!=sha256.Sum256([]byte(record.Keys)){
  http.Error(w,"expired challenge",400);return
 }
 r.Body=http.MaxBytesReader(w,r.Body,64<<10)
 var key *webauthn.Credential
 if register{key,err=rp.FinishRegistration(user,attempt.Data,r)}else{key,err=rp.FinishLogin(user,attempt.Data,r)}
 if err!=nil||key==nil||key.Authenticator.CloneWarning{
  panelLoginFailure(ip);http.Error(w,"verification failed",403);return
 }
 found:=false
 for i,v:=range user.Credentials{
  if bytes.Equal(v.ID,key.ID){user.Credentials[i]=*key;found=true;break}
 }
 if found==register{http.Error(w,"credential conflict",409);return}
 if !found{user.Credentials=append(user.Credentials,*key)}
 raw,err:=json.Marshal(user.Credentials)
 id,e1:=randomToken(32);csrf,e2:=randomToken(24)
 if err!=nil||e1!=nil||e2!=nil||len(raw)>384<<10{http.Error(w,"storage unavailable",503);return}
 a.mu.Lock()
 current,active:=a.sessions[session]
 if a.file!=record||register&&(!active||time.Now().After(current.Expires)){a.mu.Unlock();http.Error(w,"state changed",409);return}
 record.Keys=string(raw)
 if writeAuthFile(a.path,record)!=nil{a.mu.Unlock();http.Error(w,"write failed",503);return}
 a.file=record
 if register{a.mu.Unlock();writeJSON(w,200,true);return}
 a.issueSession(w,r,ip,id,csrf,"",record.Username,record.BasePath)
}
