package main

import (
 "crypto/rand"
 "encoding/base32"
 "encoding/base64"
 "encoding/json"
 "net/http"
 "time"

 "golang.org/x/crypto/argon2"
)

type staffRecord struct{
 Role,Salt,Hash,Secret string
 Last int64
}
func (a authFile) staff()map[string]staffRecord{
 m:=map[string]staffRecord{}
 if a.Team!=""{if json.Unmarshal([]byte(a.Team),&m)!=nil||m==nil{return nil}}
 return m
}
func (a *authFile) setStaff(m map[string]staffRecord){
 if len(m)==0{a.Team="";return}
 data,_:=json.Marshal(m)
 a.Team=string(data)
}

func roleAllows(role,method,path string)bool{
 if role==""{return true}
 if role!="viewer"&&role!="operator"{return false}
 if method=="POST"{return path=="/api/logout"||role=="operator"&&path=="/api/team/toggle"}
 if method!="GET"{return false}
 switch path{
 case "/api/account","/api/team/summary":return true
 case "/api/diagnostics/selfcheck":return role=="operator"
 }
 return false
}

func (s *server) teamAdmin(w http.ResponseWriter,r *http.Request){
 w.Header().Set("Cache-Control","no-store")
 a:=s.auth
 var in struct{Action,Username,Role,Password,Code string}
 if r.Method=="POST"{
  if !strictSecurityJSON(w,r,&in){return}
  if !a.reauthenticate(r,in.Password,in.Code){http.Error(w,"Проверьте пароль и код TOTP",422);return}
 }
 id,_,ok:=a.session(r)
 if !ok{http.Error(w,"session expired",401);return}
 a.mu.Lock()
 defer a.mu.Unlock()
 if session,ok:=a.sessions[id];!ok||session.Role!=""{http.Error(w,"forbidden",403);return}
 record:=a.file
 members:=record.staff()
 if members==nil{http.Error(w,"staff storage unavailable",503);return}
 result:=map[string]any{}
 if r.Method=="POST"{
  if !panelUsernamePattern.MatchString(in.Username)||len(in.Username)<3||in.Username==record.Username{http.Error(w,"Некорректное имя",400);return}
  _,exists:=members[in.Username]
  switch in.Action{
  case "add":
   if exists||len(members)>=16||in.Role!="viewer"&&in.Role!="operator"{http.Error(w,"Проверьте имя и роль",409);return}
   password,err:=randomToken(24)
   var salt,secret [20]byte
   _,e1:=rand.Read(salt[:]);_,e2:=rand.Read(secret[:])
   if err!=nil||e1!=nil||e2!=nil||!a.acquireHashSlot(){http.Error(w,"busy",503);return}
   hash:=argon2.IDKey([]byte(password),salt[:],authIterations,authMemoryKiB,authParallelism,authKeyLength)
   a.releaseHashSlot()
   m:=staffRecord{Role:in.Role,Salt:base64.RawStdEncoding.EncodeToString(salt[:]),Hash:base64.RawStdEncoding.EncodeToString(hash),Secret:base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(secret[:])}
   members[in.Username]=m
   result["password"],result["secret"]=password,m.Secret
  case "remove":
   if !exists{http.Error(w,"staff not found",404);return}
   delete(members,in.Username)
  default:http.Error(w,"unknown action",400);return
  }
  record.setStaff(members)
  if writeAuthFile(a.path,record)!=nil{http.Error(w,"storage unavailable",503);return}
  a.file=record
  for key,session:=range a.sessions{if session.Role!=""&&session.Member==in.Username{delete(a.sessions,key)}}
 }
 list:=map[string]string{}
 for name,m:=range members{list[name]=m.Role}
 result["members"]=list
 writeJSON(w,200,result)
}

func (s *server) teamSummary(w http.ResponseWriter,r *http.Request){
 _,session,ok:=s.auth.session(r)
 if !ok{http.Error(w,"session expired",401);return}
 w.Header().Set("Cache-Control","no-store")
 w.Header().Set("X-CSRF-Token",session.CSRF)
 rows,err:=(panelServices{manager:s.manager}).directory(r.Context(),"users.activity")
 if err!=nil{http.Error(w,"directory unavailable",503);return}
 list:=[]map[string]any{}
 for _,u:=range rows{
  list=append(list,map[string]any{"name":u.Username,"online":u.Online,"disabled":u.Disabled,"used":u.UsedBytes,"revision":u.Revision})
 }
 writeJSON(w,200,list)
}
func (s *server) teamToggle(w http.ResponseWriter,r *http.Request){
 var in struct{Username,Revision string;Disabled *bool}
 if !strictSecurityJSON(w,r,&in){return}
 if !panelUsernamePattern.MatchString(in.Username)||in.Revision==""||in.Disabled==nil{http.Error(w,"bad request",400);return}
 _,session,ok:=s.auth.session(r)
 if !ok{http.Error(w,"session expired",401);return}
 payload:=map[string]any{"username":in.Username,"policy_revision":in.Revision,"disabled":*in.Disabled}
 if s.manager.call(r.Context(),"users.update",payload,nil)!=nil{http.Error(w,"Проверьте состояние пользователя и обновите список",409);return}
 if s.history!=nil{s.history.appendPanelAudit(auditEntry{time.Now().Unix(),"panel","operator.toggle",session.Member+" / "+in.Username,"ok"})}
 writeJSON(w,200,true)
}
