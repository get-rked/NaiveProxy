package main

import (
 "context"
 "database/sql"
 "encoding/json"
 "fmt"
 "net/http"
 "strings"
 "errors"
 "time"
 "log"
 "path/filepath"
 "os"
 "sync"
 _ "modernc.org/sqlite"
)
type historyStore struct{db *sql.DB;path string;auditMu sync.Mutex}
func openHistory(path string)(*historyStore,error){
 if info,err:=os.Lstat(path);err==nil{if !info.Mode().IsRegular()||!ownedByCurrentUser(info)||info.Mode().Perm()&0077!=0{return nil,fmt.Errorf("unsafe history database")}}else if !os.IsNotExist(err){return nil,err}
 f,err:=os.OpenFile(path,os.O_CREATE|os.O_RDWR,0600);if err!=nil{return nil,err};f.Close()
 db,err:=sql.Open("sqlite",filepath.Clean(path));if err!=nil{return nil,err};db.SetMaxOpenConns(1)
 for _,q:=range []string{"PRAGMA journal_mode=WAL","PRAGMA busy_timeout=5000","PRAGMA synchronous=NORMAL",
 "CREATE TABLE IF NOT EXISTS audit (id INTEGER PRIMARY KEY,at INTEGER NOT NULL,source TEXT NOT NULL,action TEXT NOT NULL,target TEXT NOT NULL,status TEXT NOT NULL)",
 "CREATE TABLE IF NOT EXISTS audit_settings (id INTEGER PRIMARY KEY CHECK(id=1),retention_days INTEGER NOT NULL,max_mib INTEGER NOT NULL,rotation_mib INTEGER NOT NULL)",
 "INSERT OR IGNORE INTO audit_settings VALUES(1,30,20,2)",
 "CREATE TABLE IF NOT EXISTS notices (key TEXT PRIMARY KEY,title TEXT NOT NULL,detail TEXT NOT NULL,level TEXT NOT NULL,at INTEGER NOT NULL,seen INTEGER NOT NULL DEFAULT 0,active INTEGER NOT NULL DEFAULT 1)",
 "CREATE TABLE IF NOT EXISTS notice_dismissals (key TEXT PRIMARY KEY,level TEXT NOT NULL,at INTEGER NOT NULL)"}{
  if _,err=db.Exec(q);err!=nil{db.Close();return nil,err}
 };
 store:=&historyStore{db:db,path:path}
 // Stop legacy collection even on installations where it was enabled.
 if err=store.maintainEvents(context.Background(),time.Now().UTC().Unix());err!=nil{db.Close();return nil,err}
 return store,nil
}
// Retire the optional statistics feature without dropping unexpired records.
// New installations never create its tables. Legacy installations retain
// their last configured retention, defaulting to seven days if absent.
func legacyTableExists(ctx context.Context,tx *sql.Tx,name string)(bool,error){
 var found int
 err:=tx.QueryRowContext(ctx,"SELECT count(*) FROM sqlite_master WHERE type='table' AND name=?",name).Scan(&found)
 return found!=0,err
}
func(h *historyStore) maintainEvents(ctx context.Context,now int64)error{
 h.auditMu.Lock();defer h.auditMu.Unlock()
 tx,err:=h.db.BeginTx(ctx,nil);if err!=nil{return err};defer tx.Rollback()
 days:=7
 exists,err:=legacyTableExists(ctx,tx,"statistics_settings");if err!=nil{return err}
 if exists{
  err=tx.QueryRowContext(ctx,"SELECT retention_days FROM statistics_settings WHERE id=1").Scan(&days)
  if err!=nil&&err!=sql.ErrNoRows{return err}
  if days<1||days>90{days=7}
  if _,err=tx.ExecContext(ctx,"UPDATE statistics_settings SET enabled=0 WHERE enabled<>0");err!=nil{return err}
 }
 // No new baseline is needed. This is only a sampling cursor, not history.
 exists,err=legacyTableExists(ctx,tx,"baseline");if err!=nil{return err}
 if exists{if _,err=tx.ExecContext(ctx,"DELETE FROM baseline");err!=nil{return err}}
 cutoff:=now-int64(days)*86400
 for _,table:=range []string{"metrics","traffic"}{
  exists,err=legacyTableExists(ctx,tx,table);if err!=nil{return err};if !exists{continue}
  // Table names are fixed above, never taken from a request.
  if _,err=tx.ExecContext(ctx,"DELETE FROM "+table+" WHERE bucket<?",cutoff);err!=nil{return err}
 }
 // Audit and notifications retain their own independent policy.
 var auditDays int
 if err=tx.QueryRowContext(ctx,"SELECT retention_days FROM audit_settings WHERE id=1").Scan(&auditDays);err!=nil{return err}
 if auditDays<1||auditDays>365{return errors.New("invalid audit retention")}
 if _,err=tx.ExecContext(ctx,"DELETE FROM audit WHERE at<?",now-int64(auditDays)*86400);err!=nil{return err}
 if _,err=tx.ExecContext(ctx,"DELETE FROM notices WHERE active=0 AND at<?",now-90*86400);err!=nil{return err}
 // Failed operation alerts are replayed from the last 24 hours of audit data.
 if _,err=tx.ExecContext(ctx,"DELETE FROM notice_dismissals WHERE key LIKE 'operation:%' AND at<?",now-24*86400);err!=nil{return err}
 if err=tx.Commit();err!=nil{return err};return h.enforceAuditBudget(ctx)
}
func(h *historyStore) compactEvents(ctx context.Context)error{
 var free int64
 if err:=h.db.QueryRowContext(ctx,"PRAGMA freelist_count").Scan(&free);err!=nil{return err}
 // Reclaim expired history and event pages hourly, not on every poll.
 if free>0{if _,err:=h.db.ExecContext(ctx,"VACUUM");err!=nil{return err}}
 var busy,frames,checkpointed int
 if err:=h.db.QueryRowContext(ctx,"PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy,&frames,&checkpointed);err!=nil{return err}
 if busy!=0{return errors.New("database checkpoint is busy")}
 return nil
}
func(s *server) runEventMaintenance(ctx context.Context){
 ticker:=time.NewTicker(time.Minute);defer ticker.Stop()
 count:=0
 for{
  c,cancel:=context.WithTimeout(ctx,10*time.Second)
  users,err:=(panelServices{manager:s.manager}).ListUsers(c);cancel()
  if count%5==0{c,cancel:=context.WithTimeout(ctx,5*time.Second);if e:=s.syncAuditPolicy(c);e!=nil{log.Printf("audit policy sync: %v",e)};cancel()}
  if e:=s.history.maintainEvents(ctx,time.Now().UTC().Unix());e!=nil{log.Printf("event maintenance: %v",e)}
  if err==nil{s.refreshUserNotices(users)}
  s.refreshActionNotices(ctx)
  count++;if count%5==1{s.refreshHealthNotices(ctx)}
  if count%60==1{c,cancel:=context.WithTimeout(ctx,35*time.Second);if err:=s.history.compactEvents(c);err!=nil{log.Printf("history maintenance: %v",err)};cancel()}
  select{case <-ctx.Done():return;case <-ticker.C:}
 }
}
type auditEntry struct{At int64 `json:"at"`;Source string `json:"source"`;Action string `json:"action"`;Target string `json:"target"`;Status string `json:"status"`}
type auditWriter struct{http.ResponseWriter;code int}
func(w *auditWriter)WriteHeader(code int){if w.code==0{w.code=code};w.ResponseWriter.WriteHeader(code)}
func(w *auditWriter)Write(p []byte)(int,error){if w.code==0{w.code=200};return w.ResponseWriter.Write(p)}
func(w *auditWriter)Flush(){if w.code==0{w.code=200};if f,ok:=w.ResponseWriter.(http.Flusher);ok{f.Flush()}}
func(s *server) auditHTTP(next http.Handler)http.Handler{
 return http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  if s.history==nil||r.Method!="POST"||!strings.HasPrefix(r.URL.Path,"/api/"){next.ServeHTTP(w,r);return}
  // Only fixed route names; no request body, query, credentials or subscription URLs.
  a:=&auditWriter{ResponseWriter:w};next.ServeHTTP(a,r)
  route:=strings.TrimPrefix(r.Pattern,"POST ");if !strings.HasPrefix(route,"/api/")||strings.ContainsAny(route,"{}")||len(route)>100{return}
  status:="ok";if a.code>=400{status="error"}else if a.code==202{status="accepted"}
  if route=="/api/login"&&status=="ok"{
   ip:=boundedText(clientIP(r),64)
   if s.history.newLoginIP(ip){
    s.history.notice("admin-ip:"+ip,"Вход с нового IP","IP: "+ip,"warning")
   }
  }
  if route=="/api/login"&&status=="error"{s.history.notice("login:"+clientIP(r),"Неудачная авторизация","IP: "+boundedText(clientIP(r),64),"warning")}
  if err:=s.history.appendPanelAudit(auditEntry{time.Now().Unix(),"panel",route,boundedText(clientIP(r),64),status});err!=nil{log.Printf("audit insert/maintenance: %v",err)}
 })
}
func(s *server) auditAPI(w http.ResponseWriter,r *http.Request){
 if s.history==nil{http.Error(w,"audit unavailable",503);return}
 entries:=[]auditEntry{};rows,err:=s.history.db.QueryContext(r.Context(),"SELECT at,source,action,target,status FROM audit ORDER BY id DESC LIMIT 300");if err!=nil{http.Error(w,"audit unavailable",503);return}
 for rows.Next(){var e auditEntry;if rows.Scan(&e.At,&e.Source,&e.Action,&e.Target,&e.Status)==nil{entries=append(entries,e)}};rows.Close()
 var root struct{Events []auditEntry `json:"events"`};err=s.manager.call(r.Context(),"audit.list",nil,&root)
 entries=append(entries,root.Events...)
 // Sorting in the UI is by absolute UTC timestamp.
 writeJSON(w,200,map[string]any{"events":entries,"bridge_available":err==nil})
}
func(h *historyStore)notice(key,title,detail,level string){
 if err:=h.recordNotice(key,title,detail,level);err!=nil{log.Printf("notification insert: %v",err)}
}
func(h *historyStore)recordNotice(key,title,detail,level string)error{
 tx,err:=h.db.Begin();if err!=nil{return err};defer tx.Rollback()
 // A change in severity is a new alert. Login failures are individual events,
 // not periodically replayed conditions, so a new failure is never suppressed.
 if _,err=tx.Exec("DELETE FROM notice_dismissals WHERE key=? AND (level<>? OR key LIKE 'login:%')",key,level);err!=nil{return err}
 if _,err=tx.Exec("INSERT INTO notices(key,title,detail,level,at) SELECT ?,?,?,?,? WHERE NOT EXISTS (SELECT 1 FROM notice_dismissals WHERE key=?) ON CONFLICT(key) DO UPDATE SET title=excluded.title,detail=excluded.detail,level=excluded.level,active=1,seen=CASE WHEN active=0 OR level<>excluded.level OR key LIKE 'login:%' THEN 0 ELSE seen END,at=CASE WHEN active=0 OR level<>excluded.level OR key LIKE 'login:%' THEN excluded.at ELSE at END",key,title,detail,level,time.Now().Unix(),key);err!=nil{return err}
 return tx.Commit()
}
func(h *historyStore)resolve(key string){
 tx,err:=h.db.Begin();if err!=nil{return};defer tx.Rollback()
 if _,err=tx.Exec("UPDATE notices SET active=0 WHERE key=?",key);err!=nil{return}
 if _,err=tx.Exec("DELETE FROM notice_dismissals WHERE key=?",key);err!=nil{return}
 if err=tx.Commit();err!=nil{log.Printf("notification resolve: %v",err)}
}
func(h *historyStore)clearNotices(ctx context.Context)error{
 tx,err:=h.db.BeginTx(ctx,nil);if err!=nil{return err};defer tx.Rollback()
 // Retain only minimal deduplication state for unresolved recurring conditions.
 // Notification content and read state are deleted, not merely hidden.
 if _,err=tx.ExecContext(ctx,"INSERT INTO notice_dismissals(key,level,at) SELECT key,level,? FROM notices WHERE active=1 AND key NOT LIKE 'login:%' ON CONFLICT(key) DO UPDATE SET level=excluded.level,at=excluded.at",time.Now().Unix());err!=nil{return err}
 if _,err=tx.ExecContext(ctx,"DELETE FROM notices");err!=nil{return err}
 return tx.Commit()
}
func(s *server)refreshUserNotices(users []panelUser){
 active:=map[string]bool{};now:=time.Now();for _,u:=range users{
  key:="quota:"+u.Username;if u.TrafficLimitBytes>0{
   ratio:=float64(u.UsedBytes)/float64(u.TrafficLimitBytes)
   if ratio>=.8 {
    level,threshold:="warning","80%"
    if ratio>=1 {key+=":100";threshold="100%";level="error"} else if ratio>=.9 {key+=":90";threshold="90%"}
    active[key]=true
    s.history.notice(key,"Лимит трафика · "+threshold,u.Username+": использовано не менее "+threshold,level)
   }
  }
  key="expiry:"+u.Username
  t,_:=time.Parse(time.RFC3339,u.ExpiresAt)
  if u.Activated>0&&u.Constraints.Days>0{
   end:=time.Unix(u.Activated+int64(u.Constraints.Days)*86400,0)
   if t.IsZero()||end.Before(t){t=end}
  }
  if !t.IsZero()&&t.Before(now.Add(72*time.Hour)){active[key]=true;level:="warning";detail:=u.Username+": срок истекает в течение 3 дней";if t.Before(now){level="error";detail=u.Username+": срок истёк"};s.history.notice(key,"Срок действия",detail,level)}
 }
 rows,e:=s.history.db.Query("SELECT key FROM notices WHERE active=1 AND (key LIKE 'quota:%' OR key LIKE 'expiry:%') UNION SELECT key FROM notice_dismissals WHERE key LIKE 'quota:%' OR key LIKE 'expiry:%'");if e!=nil{return};var stale []string;for rows.Next(){var k string;if rows.Scan(&k)==nil&&!active[k]{stale=append(stale,k)}};rows.Close();for _,k:=range stale{s.history.resolve(k)}
}
func(s *server)refreshHealthNotices(ctx context.Context){
 c,cancel:=context.WithTimeout(ctx,30*time.Second);defer cancel()
 if len(s.fleet.config.Peers)>0{
  for i,node:=range s.fleetSnapshot(c){
   if i==0||c.Err()!=nil{continue}
   key:="peer:"+boundedText(node.Name,64)
   if !node.Reachable{s.history.notice(key,"Сервер недоступен",boundedText(node.Name,64),"error")}else{s.history.resolve(key)}
  }
 }
 s.metrics.mu.Lock();m:=s.metrics.latest;s.metrics.mu.Unlock()
 if !m.SampledAt.IsZero(){if metricPercent(m.DiskUsed,m.DiskTotal)>=90{s.history.notice("disk:high","Диск заполнен","Занято не менее 90% диска","warning")}else{s.history.resolve("disk:high")}}
 for _,unit:=range []string{"naiveproxy-caddy.service","naiveproxy-manager-bridge.service"}{key:="service:"+unit;state:=systemdUnitState(c,unit);if state!="active"{s.history.notice(key,"Служба недоступна",unit+": "+state,"error")}else{s.history.resolve(key)}}
 var cfg settings
 if raw,err:=os.ReadFile(s.statusFile);err==nil&&json.Unmarshal(raw,&cfg)==nil {
  for _,domain:=range []string{cfg.Server.Domain,cfg.Privacy.ProbeSecret}{
   if !validDNSName(domain)||cfg.Server.ListenPort<1||cfg.Server.ListenPort>65535{continue}
   tctx,tcancel:=context.WithTimeout(c,7*time.Second)
   d:=inspectConnectionTLS(tctx,domain,cfg.Server.ListenPort);tcancel()
   key:="tls:"+domain
   if !d.TLSValid{s.history.notice(key,"Проверка TLS",domain+": "+d.Status,"warning")}else if d.DaysRemaining<=14{s.history.notice(key,"Срок TLS-сертификата",fmt.Sprintf("%s: осталось %d дней",domain,d.DaysRemaining),"warning")}else{s.history.resolve(key)}
  }
 }
 var job struct{Status string `json:"status"`;Commit string `json:"commit"`}
 if s.manager.call(c,"updates.status",nil,&job)==nil&&updateSHA.MatchString(job.Commit){
  if job.Status=="failed"||job.Status=="interrupted"{s.history.notice("update-failed:"+job.Commit,"Ошибка обновления","Коммит "+job.Commit[:8]+": "+job.Status,"error")}else if job.Status=="succeeded"{s.history.resolve("update-failed:"+job.Commit)}
 }
 // Login alerts expire from the active list after one day.
 _,_=s.history.db.Exec("UPDATE notices SET active=0 WHERE (key LIKE 'login:%' OR key LIKE 'operation:%') AND at<?",time.Now().Add(-24*time.Hour).Unix())
 _,_=s.history.db.Exec("DELETE FROM notices WHERE key IN (SELECT key FROM notices ORDER BY active DESC,at DESC LIMIT -1 OFFSET 2000)")
}
func(s *server)notificationsAPI(w http.ResponseWriter,r *http.Request){
 if s.history==nil{http.Error(w,"notifications unavailable",503);return}
 rows,err:=s.history.db.QueryContext(r.Context(),"SELECT key,title,detail,level,at,seen,active FROM notices ORDER BY active DESC,at DESC,rowid DESC LIMIT 200");if err!=nil{http.Error(w,"notifications unavailable",503);return};defer rows.Close()
 items:=[]map[string]any{};for rows.Next(){var k,t,d,l string;var at int64;var seen,active int;if rows.Scan(&k,&t,&d,&l,&at,&seen,&active)==nil{items=append(items,map[string]any{"key":k,"title":t,"detail":d,"level":l,"at":at,"read":seen!=0,"active":active!=0})}}
 writeJSON(w,200,map[string]any{"items":items})
}
func(s *server)readNotification(w http.ResponseWriter,r *http.Request){
 if s.history==nil{http.Error(w,"notifications unavailable",503);return};var in struct{Key string `json:"key"`};if !strictSecurityJSON(w,r,&in){return}
 if len(in.Key)>256{http.Error(w,"invalid key",400);return};var err error
 if in.Key=="all"{_,err=s.history.db.Exec("UPDATE notices SET seen=1")}else{_,err=s.history.db.Exec("UPDATE notices SET seen=1 WHERE key=?",in.Key)}
 if err!=nil{http.Error(w,"cannot mark notification",503);return};writeJSON(w,200,map[string]string{"status":"ok"})
}

func(s *server)clearNotifications(w http.ResponseWriter,r *http.Request){
 if s.history==nil{http.Error(w,"notifications unavailable",503);return}
 var input *struct{}
 if !strictSecurityJSON(w,r,&input){return}
 if input==nil{http.Error(w,"invalid request",400);return}
 if err:=s.history.clearNotices(r.Context());err!=nil{log.Printf("clear notifications: %v",err);http.Error(w,"cannot clear notifications",503);return}
 writeJSON(w,200,map[string]string{"status":"ok"})
}

// The first successful login establishes a baseline. Failures never count
// as previously trusted addresses. Retention matches the audit log.
func(h *historyStore) newLoginIP(ip string)bool{
 var previous,known int
 err:=h.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM audit WHERE source='panel' AND action='/api/login' AND status='ok'),
 EXISTS(SELECT 1 FROM audit WHERE source='panel' AND action='/api/login' AND status='ok' AND target=?)`,ip).Scan(&previous,&known)
 return err==nil&&previous!=0&&known==0
}
