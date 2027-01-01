package main

import (
 "bytes"
 "context"
 "crypto/sha256"
 "crypto/tls"
 "crypto/subtle"
 "encoding/hex"
 "encoding/json"
 "fmt"
 "io"
 "net/http"
 "net/url"
 "regexp"
 "time"

 "naiveproxy-panel/internal/accounts"
)

var fleetDigest=regexp.MustCompile("^[0-9a-f]{64}$")
func validPin(pin string)bool{return fleetDigest.MatchString(pin)}
func hasPin(state *tls.ConnectionState,pin string)bool{
 if state==nil||len(state.VerifiedChains)==0||len(state.PeerCertificates)==0||!validPin(pin){return false}
 hash:=sha256.Sum256(state.PeerCertificates[0].Raw)
 return subtle.ConstantTimeCompare([]byte(pin),[]byte(hex.EncodeToString(hash[:])))==1
}
type fleetRequest struct{
 Revision string `json:"-"`
 Action,Username,Password,Expires,Commit,Unit string
 Disabled bool
 Limit int64
 Constraints accounts.Constraints
}
type fleetResult struct{
 OK bool
 Message,Commit,Operation string
}
func (s *server) acceptFleet(w http.ResponseWriter,r *http.Request){
 w.Header().Set("Cache-Control","no-store")
 allowed:=false
 for _,pin:=range s.fleet.config.Controllers{if hasPin(r.TLS,pin){allowed=true;break}}
 if !allowed{http.Error(w,"forbidden",403);return}
 var q fleetRequest
 if !strictSecurityJSON(w,r,&q){return}
 result:=s.executeFleet(r.Context(),q)
 if s.history!=nil{
  status:="error";if result.OK{status="ok"}
  s.history.appendPanelAudit(auditEntry{time.Now().Unix(),"fleet","peer.action",boundedText(q.Action,32),status})
 }
 writeJSON(w,200,result)
}

func (s *server) exportAccount(ctx context.Context,name string)(fleetRequest,bool){
 empty:=fleetRequest{}
 if !panelUsernamePattern.MatchString(name){return empty,false}
 svc:=panelServices{manager:s.manager}
 users,err:=svc.directory(ctx,"users.activity")
 if err!=nil{return empty,false}
 for _,u:=range users{
  if u.Username!=name{continue}
  var data struct{Link string `json:"naive_link"`}
  if svc.call(ctx,"users.edit-link",map[string]string{"username":name},&data)!=nil{return empty,false}
  link,err:=url.Parse(data.Link)
  if err!=nil||link.Scheme!="naive+https"||link.User==nil||link.User.Username()!=name{return empty,false}
  pass,ok:=link.User.Password()
  if !ok||!panelPasswordPattern.MatchString(pass){return empty,false}
  expiry:=u.ExpiresAt
  if u.Activated>0&&u.Constraints.Days>0{
   end:=time.Unix(u.Activated,0).UTC().AddDate(0,0,u.Constraints.Days)
   if absolute,err:=time.Parse(time.RFC3339,expiry);err!=nil||end.Before(absolute){expiry=end.Format(time.RFC3339)}
  }
  return fleetRequest{Revision:u.Revision,Username:name,Password:pass,Expires:expiry,Limit:u.TrafficLimitBytes,Disabled:u.Disabled,Constraints:u.Constraints},true
 }
 return empty,false
}

func (s *server) executeFleet(ctx context.Context,q fleetRequest)fleetResult{
 bad:=fleetResult{Message:"Проверьте параметры, доступ к узлу и журнал операций."}
 svc:=panelServices{manager:s.manager}
 var accepted bool
 switch q.Action{
 case "diagnose":
  data,status:=s.diagnose(ctx,"")
  if status!=200{return bad}
  checks,_:=data["checks"].([]selfCheckItem)
  issues:=""
  for _,item:=range checks{if item.Status!="ok"{issues+=" · "+item.Label}}
  return fleetResult{OK:true,Message:fmt.Sprintf("Проверок %d. Замечания%s",len(checks),issues)}
 case "check":
  ctx,cancel:=context.WithTimeout(ctx,22*time.Second);defer cancel()
  v:=s.checkUpdates(ctx)
  if !v.Available||v.Error!=""||v.TargetBranch==""||v.Installed.Branch!="refs/heads/"+v.TargetBranch{
   if v.Relation=="identical"{return fleetResult{OK:true,Message:"Установлена актуальная версия."}}
   return bad
  }
  return fleetResult{OK:true,Commit:v.Latest,Message:"Доступна версия "+v.Latest}
 case "install":
  s.updates.mu.Lock();v:=s.updates.value;s.updates.mu.Unlock()
  if !updateSHA.MatchString(q.Commit)||q.Commit!=v.Latest||v.Relation!="ahead"||!v.Available||time.Since(v.CheckedAt)>10*time.Minute||v.Installed.Branch!="refs/heads/"+v.TargetBranch{return bad}
  if svc.call(ctx,"maintenance.install",map[string]string{"current":v.Installed.Commit,"commit":q.Commit},&accepted)!=nil||!accepted{return bad}
  return fleetResult{OK:true,Message:"Запущена проверка и установка "+q.Commit[:12]+". Проверьте версию после перезапуска."}
 case "backup":
  op,err:=svc.StartBackup(ctx,"backups.create","");if err!=nil{return bad}
  return fleetResult{OK:true,Message:"Задание резервного копирования принято.",Operation:op.OperationID}
 case "restart":
  if q.Unit!="caddy"&&q.Unit!="fail2ban"{return bad}
  if svc.call(ctx,"maintenance.restart",map[string]string{"unit":q.Unit},&accepted)!=nil||!accepted{return bad}
  return fleetResult{OK:true,Message:"Запрос перезапуска передан systemd."}
 case "copy","sync","share":
  if !panelUsernamePattern.MatchString(q.Username)||!panelPasswordPattern.MatchString(q.Password)||q.Limit<0||!q.Constraints.Valid(){return bad}
  if q.Expires!=""{if _,err:=time.Parse(time.RFC3339,q.Expires);err!=nil{return bad}}
  if q.Action=="copy"{
   op,err:=svc.MutateUser(ctx,"users.create",q.Username,&q.Password,q.Expires,q.Limit,true)
   if err!=nil{return bad}
   return fleetResult{OK:true,Message:"Создание отключённой записи принято. После завершения выполните синхронизацию.",Operation:op.OperationID}
  }
  existing,ok:=s.exportAccount(ctx,q.Username)
  if !ok||subtle.ConstantTimeCompare([]byte(q.Password),[]byte(existing.Password))!=1{
   return fleetResult{Message:"На узле нет записи с таким именем и паролем. Изменения отклонены."}
  }
  actual,err:=svc.directory(ctx,"users.activity")
  if err!=nil{return bad}
  for _,u:=range actual{
   if u.Username!=q.Username{continue}
   if u.Revision!=existing.Revision||u.Constraints.Revision!=existing.Constraints.Revision{return bad}
   payload:=map[string]any{"username":u.Username,"policy_revision":u.Revision,"traffic_limit_bytes":q.Limit}
   if q.Action=="sync"{
    q.Constraints.Revision=u.Constraints.Revision
    payload["constraints"]=q.Constraints
    payload["expires_at"]=q.Expires
    payload["disabled"]=q.Disabled
   }else if q.Limit<=0{return bad}
   if svc.call(ctx,"users.update",payload,nil)!=nil{return bad}
   return fleetResult{OK:true,Message:"Политика пользователя обновлена. Счётчики сохранены."}
  }
 }
 return bad
}

// Require both the CA/hostname validation and a pinned leaf before any
// account material is written to the connection. Never follow redirects.
func(s *server) callFleet(ctx context.Context,peer fleetPeer,q fleetRequest)(fleetResult,error){
 var result fleetResult
 if !validPin(peer.Pin)||s.fleet.client==nil{return result,fmt.Errorf("read only")}
 transport:=s.fleet.client.Transport.(*http.Transport).Clone()
 defer transport.CloseIdleConnections()
 transport.TLSClientConfig=transport.TLSClientConfig.Clone()
 transport.TLSClientConfig.VerifyConnection=func(state tls.ConnectionState)error{
  if !hasPin(&state,peer.Pin){return fmt.Errorf("pin mismatch")}
  return nil
 }
 client:=http.Client{Transport:transport,Timeout:30*time.Second,CheckRedirect:s.fleet.client.CheckRedirect}
 data,err:=json.Marshal(q);if err!=nil{return result,err}
 req,err:=http.NewRequestWithContext(ctx,"POST","https://"+peer.Address+"/v1/action",bytes.NewReader(data))
 if err!=nil{return result,err}
 req.Header.Set("Content-Type","application/json")
 res,err:=client.Do(req);if err!=nil{return result,err}
 defer res.Body.Close()
 if res.StatusCode!=200||json.NewDecoder(io.LimitReader(res.Body,8192)).Decode(&result)!=nil{return result,fmt.Errorf("peer rejected action")}
 return result,nil
}
func(s *server) fleetAction(w http.ResponseWriter,r *http.Request){
 w.Header().Set("Cache-Control","no-store")
 var in struct{Peer,Action,Username,Unit,Commit,Password,Code string;GiB int64}
 if !strictSecurityJSON(w,r,&in){return}
 var peer fleetPeer
 for _,p:=range s.fleet.config.Peers{if p.Name==in.Peer{peer=p;break}}
 if peer.Pin==""{http.Error(w,"Узел доступен только для чтения",400);return}
 q:=fleetRequest{Action:in.Action,Unit:in.Unit,Commit:in.Commit}
 switch in.Action{
 case "diagnose","check":
 case "install","restart","backup","sync","copy","share":
  if !s.auth.reauthenticate(r,in.Password,in.Code){http.Error(w,"Проверьте пароль и код TOTP",422);return}
 default:http.Error(w,"unknown action",400);return
 }
 if in.Action=="copy"||in.Action=="sync"||in.Action=="share"{
  source,ok:=s.exportAccount(r.Context(),in.Username)
  if !ok{http.Error(w,"Проверьте исходную учётную запись",400);return}
  q=source;q.Action=in.Action
  if in.Action=="share"{
   if in.GiB<=0||in.GiB>100000{http.Error(w,"invalid quota",400);return}
   q.Limit=in.GiB<<29
   if s.manager.call(r.Context(),"users.update",map[string]any{"username":in.Username,"traffic_limit_bytes":q.Limit,"policy_revision":source.Revision},nil)!=nil{
    http.Error(w,"Локальная квота не изменена. Проверьте состояние пользователя.",409);return
   }
  }
 }
 result,err:=s.callFleet(r.Context(),peer,q)
 if in.Action=="share"&&(err!=nil||!result.OK){http.Error(w,"Локальная половина лимита применена. Удалённая часть не подтверждена. Проверьте оба узла.",409);return}
 if err!=nil{http.Error(w,"Нет подтверждения от сервера. Проверьте узел перед повтором.",503);return}
 if !result.OK{http.Error(w,boundedText(result.Message,400),409);return}
 writeJSON(w,200,result)
}
