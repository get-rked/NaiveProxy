package main

import (
 "context"
 "database/sql"
 "encoding/json"
 "fmt"
 "net/http"
 "io"
 "net/url"
 "regexp"
 "strings"
 "time"
)

type accessPreset struct {
 Name string
 Days, GiB int
 Exit string
}
type automationConfig struct {
 Revision int
 Hours, Keep int
 Backup, Metrics, Telegram bool
 Chat, Token, Cycle string
 Control bool
 Owner string
 Categories []string
 Templates []accessPreset
}

func (c automationConfig) valid() bool {
 if c.Hours<1 || c.Hours>24 || c.Keep<1 || c.Keep>30 || len(c.Templates)>30 { return false }
 switch c.Cycle {case "", "daily","weekly","monthly": default:return false}
 if c.Telegram && (!regexp.MustCompile("^[0-9]{5,20}:[A-Za-z0-9_-]{20,128}$").MatchString(c.Token) || !regexp.MustCompile("^-?[0-9]{1,20}$").MatchString(c.Chat)) {return false}
 if c.Control&&(!c.Telegram||!regexp.MustCompile("^[1-9][0-9]{0,15}$").MatchString(c.Owner)){return false}
 if len(c.Categories)>8{return false}
 for _,category:=range c.Categories{
  switch category{case "accounts","system","security","updates","network","tasks":default:return false}
 }
 names:=map[string]bool{}
 for _,p:=range c.Templates {
  if strings.TrimSpace(p.Name)=="" || len(p.Name)>120 || names[p.Name] || p.Days<0 || p.Days>3650 || p.GiB<0 || p.GiB>100000 || len(p.Exit)>48 {return false}
  names[p.Name]=true
 }
 return true
}

func (s *server) startAutomation(){
 if !s.prepareAutomation(){return}
 go s.pollTelegram(context.Background())
 go func(){
  ticker:=time.NewTicker(time.Minute)
  defer ticker.Stop()
  for now:=range ticker.C {
   s.automationTick(now.UTC())
   ctx,cancel:=context.WithTimeout(context.Background(),12*time.Second)
   s.deliverPush(ctx);cancel()
  }
 }()
}

func (s *server) prepareAutomation()bool{
 db:=s.history.db
 for _,stmt:=range []string{
  "CREATE TABLE IF NOT EXISTS automation (id INTEGER PRIMARY KEY, rev INTEGER, data TEXT)",
  "INSERT OR IGNORE INTO automation VALUES (1,0,'{\"Hours\":12,\"Keep\":7,\"Templates\":[]}')",
  "CREATE TABLE IF NOT EXISTS auto_jobs (name TEXT PRIMARY KEY,stamp TEXT,op TEXT,at INTEGER)",
  "CREATE TABLE IF NOT EXISTS auto_copies (id TEXT PRIMARY KEY,at INTEGER)",
  "CREATE TABLE IF NOT EXISTS load_samples (at INTEGER PRIMARY KEY,users INTEGER,online INTEGER,up INTEGER,down INTEGER)",
  "CREATE TABLE IF NOT EXISTS load_rollups (span INTEGER,at INTEGER,users INTEGER,online INTEGER,up INTEGER,down INTEGER,PRIMARY KEY(span,at))",
  "CREATE TABLE IF NOT EXISTS bot_cursor (id INTEGER PRIMARY KEY,identity TEXT,offset_id INTEGER,at INTEGER)",
  "CREATE TABLE IF NOT EXISTS last_exit (name TEXT PRIMARY KEY,member TEXT,at INTEGER)",
  "CREATE TABLE IF NOT EXISTS traffic_series (at INTEGER,kind TEXT,name TEXT,up INTEGER,down INTEGER,PRIMARY KEY(at,kind,name))",
  "CREATE INDEX IF NOT EXISTS series_account ON traffic_series(kind,name,at)",
  "CREATE TABLE IF NOT EXISTS push_keys (id INTEGER PRIMARY KEY,private TEXT,public TEXT)",
  "CREATE TABLE IF NOT EXISTS push_clients (endpoint TEXT PRIMARY KEY,data TEXT,sent INTEGER)",
  "CREATE TABLE IF NOT EXISTS delivered (key TEXT PRIMARY KEY,at INTEGER)",
 } { if _,err:=db.Exec(stmt);err!=nil{return false} }
 s.auth.sessionLifetime=func()time.Duration{
  if c,ok:=s.loadAutomation();ok{return time.Duration(c.Hours)*time.Hour}
  return 12*time.Hour
 }
 return true
}

func (s *server) loadAutomation()(automationConfig,bool){
 var c automationConfig
 var raw string
 ok:=s.history!=nil && s.history.db.QueryRow("SELECT data FROM automation WHERE id=1").Scan(&raw)==nil && json.Unmarshal([]byte(raw),&c)==nil && c.valid()
 return c,ok
}

func (s *server) automationAPI(w http.ResponseWriter,r *http.Request){
 w.Header().Set("Cache-Control","no-store")
 c,ok:=s.loadAutomation()
 if !ok{http.Error(w,"Настройки недоступны",503);return}
 db:=s.history.db
 if r.Method=="POST"{
  var input struct{automationConfig;AdminPassword,AdminCode string}
  dec:=json.NewDecoder(http.MaxBytesReader(w,r.Body,32768));dec.DisallowUnknownFields()
  if dec.Decode(&input)!=nil || dec.Decode(new(any))!=io.EOF {http.Error(w,"Некорректные данные",400);return}
  next:=input.automationConfig
  if next.Token==""&&next.Telegram{
   if next.Chat!=c.Chat {http.Error(w,"Повторно укажите токен при изменении чата",400);return}
   next.Token=c.Token
  }
  if !next.Telegram {next.Token="";next.Control=false}
  if !next.Control {next.Owner=""}
  if next.Control&&(!c.Control||next.Owner!=c.Owner||next.Token!=c.Token)&&!s.auth.reauthenticate(r,input.AdminPassword,input.AdminCode){
   http.Error(w,"Для управления ботом подтвердите пароль и TOTP, если он включён",422);return
  }
  if !next.valid(){http.Error(w,"Проверьте параметры расписания, шаблонов и Telegram",400);return}
  if next.Revision!=c.Revision {http.Error(w,"Обновите устаревшие настройки",409);return}
  next.Revision++
  raw,_:=json.Marshal(next)
  tx,err:=db.Begin()
  if err!=nil{http.Error(w,"Ошибка записи",503);return}
  defer tx.Rollback()
  res,err:=tx.Exec("UPDATE automation SET data=?,rev=? WHERE id=1 AND rev=?",string(raw),next.Revision,c.Revision)
  if err!=nil{http.Error(w,"Ошибка записи",503);return}
  if n,_:=res.RowsAffected();n!=1{http.Error(w,"Настройки уже изменены",409);return}
  if c.Cycle!=next.Cycle {
   if _,err=tx.Exec("DELETE FROM auto_jobs WHERE name LIKE 'reset/%'");err!=nil{http.Error(w,"Ошибка расписания",503);return}
  }
  if tx.Commit()!=nil{http.Error(w,"Ошибка записи",503);return}
  c=next
 }
 c.Token=""
 samples:=[][5]int64{}
 query:="SELECT at,users,online,up,down FROM load_samples ORDER BY at DESC LIMIT 1440"
 switch r.URL.Query().Get("span") {
 case "hour":query="SELECT at,users,online,up,down FROM load_rollups WHERE span=3600 ORDER BY at DESC LIMIT 168"
 case "day":query="SELECT at,users,online,up,down FROM load_rollups WHERE span=86400 ORDER BY at DESC LIMIT 90"
 }
 rows,err:=db.QueryContext(r.Context(),query)
 if err==nil{
  defer rows.Close()
  for rows.Next(){var v [5]int64;if rows.Scan(&v[0],&v[1],&v[2],&v[3],&v[4])==nil{samples=append(samples,v)}}
 }
 writeJSON(w,200,map[string]any{"settings":c,"samples":samples})
}

func cycleStamp(cycle string,now time.Time) string{
 switch cycle {
 case "daily":return now.UTC().Format("2006-01-02")
 case "weekly":y,w:=now.UTC().ISOWeek();return fmt.Sprintf("%04d-W%02d",y,w)
 case "monthly":return now.UTC().Format("2006-01")
 }
 return ""
}

func (s *server) automationTick(now time.Time){
 c,ok:=s.loadAutomation();if !ok{return}
 db:=s.history.db
 db.Exec("DELETE FROM traffic_series WHERE at<=?",now.Unix()/3600*3600-7*86400)
 db.Exec("DELETE FROM last_exit WHERE at<?",now.Unix()-90*86400)
 db.Exec("DELETE FROM load_samples WHERE at<=?",now.Unix()/60*60-86400)
 db.Exec("DELETE FROM load_rollups WHERE (span=3600 AND at<=?) OR (span=86400 AND at<=?)",now.Unix()/3600*3600-7*86400,now.Unix()/86400*86400-90*86400)
 db.Exec("DELETE FROM delivered WHERE at<?",now.Unix()-90*86400)
 db.Exec("DELETE FROM auto_jobs WHERE name LIKE 'reset/%' AND at<?",now.Unix()-90*86400)
 ctx,cancel:=context.WithTimeout(context.Background(),45*time.Second);defer cancel()
 svc:=panelServices{manager:s.manager}
 var exits map[string]exitSample
 if c.Telegram||c.Metrics{exits=s.refreshExits(ctx)}
 if c.Telegram {s.refreshBans(ctx);s.sendNotice(ctx,c)}
 if c.Backup {
  started:=s.periodic(ctx,"backup",cycleStamp("daily",now),true,func()(acceptedOperation,error){return svc.StartBackup(ctx,"backups.create","")})
  if started || s.pruneCopies(ctx,c.Keep) {return}
 }
 users,err:=s.streamUsers(ctx);if err!=nil{return}
 var online,up,down int64
 for _,u:=range users {
  cycle:=u.Constraints.Cycle
  if cycle==""{cycle=c.Cycle}
  if cycle!="" && cycle!="off" && u.TrafficLimitBytes>0 && ctx.Err()==nil {
   name:=u.Username
   if s.periodic(ctx,"reset/"+cycle+"/"+name,cycleStamp(cycle,now),false,func()(acceptedOperation,error){return svc.ResetUserTraffic(ctx,name)}) {break}
  }
 }
 if c.Metrics {
  for _,u:=range users {if u.Online{online++};up+=u.UploadedBytes;down+=u.DownloadedBytes}
  s.saveSeries(now.Unix(),users,exits)
  s.saveLoad(now.Unix(),int64(len(users)),online,up,down)
 }
}

// Persist pending operation IDs. A lost response must never cause a second
// reset of traffic already accrued in a new period.
func (s *server) periodic(ctx context.Context,key,stamp string,immediate bool,start func()(acceptedOperation,error)) bool {
 db:=s.history.db
 var last,pending string
 var at int64
 err:=db.QueryRow("SELECT stamp,op,at FROM auto_jobs WHERE name=?",key).Scan(&last,&pending,&at)
 if err==sql.ErrNoRows{
  if !immediate{last=stamp}
  if _,err=db.Exec("INSERT INTO auto_jobs VALUES(?,?,?,?)",key,last,"",time.Now().Unix());err!=nil{return true}
 }else if err!=nil{return true}
 if pending!="" {
  status,err:=(panelServices{manager:s.manager}).OperationStatus(ctx,pending)
  if err!=nil || status.Status=="accepted"||status.Status=="running" {
   if time.Now().Unix()-at<600{return true}
   s.history.notice("job:"+key,"Проверьте результат задания",key,"warning")
  } else if status.Status=="succeeded" {
   if key=="backup" && status.BackupID!="" {
    db.Exec("INSERT OR IGNORE INTO auto_copies VALUES(?,?)",status.BackupID,at)
   }
   s.history.resolve("job:"+key)
  } else {s.history.notice("job:"+key,"Ошибка задания",key,"error")}
  db.Exec("UPDATE auto_jobs SET op='' WHERE name=?",key)
 }
 if last==stamp{return false}
 res,err:=db.Exec("UPDATE auto_jobs SET stamp=?,op='starting',at=? WHERE name=? AND stamp=?",stamp,time.Now().Unix(),key,last)
 if err!=nil{return true}
 if n,_:=res.RowsAffected();n!=1{return true}
 op,err:=start()
 if err!=nil {
  if key=="backup" {
   db.Exec("UPDATE auto_jobs SET op='',stamp=? WHERE name=?",last,key)
  }
  s.history.notice("job:"+key,"Задание не подтверждено",key,"warning")
  return true
 }
 db.Exec("UPDATE auto_jobs SET op=? WHERE name=?",op.OperationID,key)
 if !immediate && ctx.Err()==nil {
  // Process resets serially while the minute's execution budget permits.
  for ctx.Err()==nil {
   select {case <-ctx.Done():return true; case <-time.After(250*time.Millisecond):}
   state,err:=(panelServices{manager:s.manager}).OperationStatus(ctx,op.OperationID)
   if err!=nil || state.Status=="failed" {return true}
   if state.Status=="succeeded" {
    db.Exec("UPDATE auto_jobs SET op='' WHERE name=? AND op=?",key,op.OperationID)
    s.history.resolve("job:"+key)
    return false
   }
  }
 }
 return true
}

func(s *server) pruneCopies(ctx context.Context,keep int)bool{
 db:=s.history.db
 var id string
 if db.QueryRow("SELECT id FROM auto_copies ORDER BY at DESC LIMIT 1 OFFSET ?",keep).Scan(&id)!=nil{return false}
 svc:=panelServices{manager:s.manager}
 items,err:=svc.ListBackups(ctx);if err!=nil{return true}
 for _,item:=range items{
  if item.ID==id{_,_=svc.StartBackup(ctx,"backups.delete",id);return true}
 }
 db.Exec("DELETE FROM auto_copies WHERE id=?",id)
 return false
}

func(s *server) sendNotice(ctx context.Context,c automationConfig){
 db:=s.history.db
 var key,title,level string
 var at int64
 if db.QueryRow("SELECT n.key,n.title,n.at,n.level FROM notices n LEFT JOIN delivered d ON d.key=n.key WHERE n.active=1 AND n.at>coalesce(d.at,0) AND n.at>? ORDER BY (n.level='error') DESC,n.at LIMIT 1",time.Now().Unix()-86400).Scan(&key,&title,&at,&level)!=nil{return}
 if !selectedNotice(c.Categories,key){
  db.Exec("INSERT OR REPLACE INTO delivered VALUES(?,?)",key,at)
  return
 }
 body:=url.Values{"chat_id":{c.Chat},"text":{"NaiveProxy Manager · "+level+" · "+title}}
 req,err:=http.NewRequestWithContext(ctx,"POST","https://api.telegram.org/bot"+c.Token+"/sendMessage",strings.NewReader(body.Encode()))
 if err!=nil{return}
 req.Header.Set("Content-Type","application/x-www-form-urlencoded")
 client:=http.Client{Timeout:6*time.Second,CheckRedirect:func(*http.Request,[]*http.Request)error{return http.ErrUseLastResponse}}
 res,err:=client.Do(req);if err!=nil{return};defer res.Body.Close()
 if res.StatusCode==200 {db.Exec("INSERT OR REPLACE INTO delivered VALUES(?,?)",key,at)}
}


// Only numeric fields and fixed time buckets. At most 1440+168+90 rows.
func(s *server) saveLoad(at,users,online,up,down int64){
 tx,err:=s.history.db.Begin()
 if err!=nil{return}
 defer tx.Rollback()
 if _,err=tx.Exec("INSERT OR REPLACE INTO load_samples VALUES(?,?,?,?,?)",at/60*60,users,online,up,down);err!=nil{return}
 for _,span:=range []int64{3600,86400}{
  _,err=tx.Exec(`INSERT INTO load_rollups VALUES(?,?,?,?,?,?) ON CONFLICT(span,at) DO UPDATE SET
   users=excluded.users,online=max(online,excluded.online),up=excluded.up,down=excluded.down`,span,at/span*span,users,online,up,down)
  if err!=nil{return}
 }
 tx.Commit()
}
