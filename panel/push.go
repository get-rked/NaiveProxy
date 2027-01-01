package main

import (
 "context"
 "encoding/base64"
 "encoding/json"
 "net/http"
 "net/url"
 "strings"
 "time"

 webpush "github.com/SherClockHolmes/webpush-go"
)

func validPushURL(raw string)bool{
 u,err:=url.Parse(raw)
 if err!=nil||u.Scheme!="https"||u.User!=nil||u.Port()!=""||u.Fragment!=""||u.Path==""||len(raw)>2048{return false}
 switch u.Hostname(){
 case "web.push.apple.com","fcm.googleapis.com","updates.push.services.mozilla.com":return true
 }
 return false
}

func (s *server) pushAPI(w http.ResponseWriter,r *http.Request){
 w.Header().Set("Cache-Control","no-store")
 if s.history==nil{http.Error(w,"unavailable",503);return}
 db:=s.history.db
 if r.Method=="GET"{
  var public string
  if db.QueryRow("SELECT public FROM push_keys WHERE id=1").Scan(&public)!=nil{
   priv,pub,err:=webpush.GenerateVAPIDKeys()
   if err!=nil{http.Error(w,"generation failed",500);return}
   if _,err=db.Exec("INSERT OR IGNORE INTO push_keys VALUES(1,?,?)",priv,pub);err!=nil||db.QueryRow("SELECT public FROM push_keys WHERE id=1").Scan(&public)!=nil{http.Error(w,"storage failed",503);return}
  }
  writeJSON(w,200,map[string]string{"key":public});return
 }
 var in struct{Remove bool;Subscription struct{Endpoint string;Keys struct{P256dh,Auth string}}}
 if !strictSecurityJSON(w,r,&in){return}
 sub:=in.Subscription
 if !validPushURL(sub.Endpoint){http.Error(w,"unsupported push endpoint",400);return}
 if in.Remove{
  if _,err:=db.Exec("DELETE FROM push_clients WHERE endpoint=?",sub.Endpoint);err!=nil{http.Error(w,"storage failed",503);return}
 }else{
  key,e1:=base64.RawURLEncoding.DecodeString(sub.Keys.P256dh);auth,e2:=base64.RawURLEncoding.DecodeString(sub.Keys.Auth)
  if e1!=nil||e2!=nil||len(key)!=65||key[0]!=4||len(auth)!=16{http.Error(w,"invalid subscription",400);return}
  raw,_:=json.Marshal(sub)
  result,err:=db.Exec("INSERT OR REPLACE INTO push_clients SELECT ?,?,? WHERE (SELECT COUNT(*) FROM push_clients)<8 OR EXISTS(SELECT 1 FROM push_clients WHERE endpoint=?)",sub.Endpoint,string(raw),time.Now().Unix(),sub.Endpoint)
  if err!=nil{http.Error(w,"storage failed",503);return}
  if n,_:=result.RowsAffected();n==0{http.Error(w,"device limit",409);return}
 }
 writeJSON(w,200,true)
}

func (s *server) deliverPush(ctx context.Context){
 db:=s.history.db
 var priv,pub string
 if db.QueryRow("SELECT private,public FROM push_keys WHERE id=1").Scan(&priv,&pub)!=nil{return}
 rows,err:=db.Query(`SELECT p.data,MAX(n.at) FROM push_clients p JOIN notices n ON n.active=1 AND n.at>p.sent AND n.at>? GROUP BY p.endpoint LIMIT 8`,time.Now().Unix()-86400)
 if err!=nil{return}
 pending:=map[string]int64{}
 for rows.Next(){var data string;var at int64;if rows.Scan(&data,&at)==nil{pending[data]=at}}
 rows.Close()
 client:=&http.Client{Timeout:4*time.Second,CheckRedirect:func(*http.Request,[]*http.Request)error{return http.ErrUseLastResponse}}
 for data,at:=range pending{
  var sub webpush.Subscription
  if json.Unmarshal([]byte(data),&sub)!=nil||!validPushURL(sub.Endpoint){continue}
  res,err:=webpush.SendNotificationWithContext(ctx,[]byte("В панели есть новые уведомления."),&sub,&webpush.Options{
   HTTPClient:client,Subscriber:"https://github.com/get-rked/NaiveProxy",VAPIDPublicKey:pub,VAPIDPrivateKey:priv,TTL:600,
  })
  if err!=nil{continue}
  res.Body.Close()
  switch{
  case res.StatusCode>=200&&res.StatusCode<300:db.Exec("UPDATE push_clients SET sent=? WHERE endpoint=?",at,sub.Endpoint)
  case res.StatusCode==404||res.StatusCode==410:db.Exec("DELETE FROM push_clients WHERE endpoint=?",sub.Endpoint)
  }
 }
}

func pushWorker(w http.ResponseWriter,r *http.Request){
 w.Header().Set("Content-Type","application/javascript")
 w.Header().Set("Cache-Control","no-store")
 w.Write([]byte(strings.TrimSpace(`
self.addEventListener("push", e=>e.waitUntil(self.registration.showNotification("NaiveProxy Manager",{body:"В панели есть новые уведомления.",tag:"np-notices"})));
self.addEventListener("notificationclick",e=>{e.notification.close();e.waitUntil(clients.openWindow(new URL("./#notifications",self.registration.scope).href))});
`)))
}
