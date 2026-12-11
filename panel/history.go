package main

import (
 "context"
 "database/sql"
 "encoding/csv"
 "encoding/json"
 "fmt"
 "net/http"
 "strconv"
 "strings"
 "sync"
 "time"
 "log"
 "path/filepath"
 "os"
 _ "modernc.org/sqlite"
)
type historyStore struct{db *sql.DB;path string;maintenanceMu sync.Mutex}
func openHistory(path string)(*historyStore,error){
 if info,err:=os.Lstat(path);err==nil{if !info.Mode().IsRegular()||!ownedByCurrentUser(info)||info.Mode().Perm()&0077!=0{return nil,fmt.Errorf("unsafe history database")}}else if !os.IsNotExist(err){return nil,err}
 f,err:=os.OpenFile(path,os.O_CREATE|os.O_RDWR,0600);if err!=nil{return nil,err};f.Close()
 db,err:=sql.Open("sqlite",filepath.Clean(path));if err!=nil{return nil,err};db.SetMaxOpenConns(1)
 for _,q:=range []string{"PRAGMA journal_mode=WAL","PRAGMA busy_timeout=5000","PRAGMA synchronous=NORMAL",
 "CREATE TABLE IF NOT EXISTS statistics_settings (id INTEGER PRIMARY KEY CHECK(id=1),enabled INTEGER NOT NULL CHECK(enabled IN (0,1)),retention_days INTEGER NOT NULL CHECK(retention_days BETWEEN 1 AND 90))",
 "INSERT OR IGNORE INTO statistics_settings VALUES(1,0,7)",
 "CREATE TABLE IF NOT EXISTS metrics (bucket INTEGER PRIMARY KEY,n INTEGER NOT NULL,cpu REAL NOT NULL,mem REAL NOT NULL,disk REAL NOT NULL,rx REAL NOT NULL,tx REAL NOT NULL,peak INTEGER NOT NULL)",
 "CREATE TABLE IF NOT EXISTS baseline (username TEXT PRIMARY KEY,up INTEGER NOT NULL,down INTEGER NOT NULL)",
 "CREATE TABLE IF NOT EXISTS traffic (bucket INTEGER NOT NULL,username TEXT NOT NULL,up INTEGER NOT NULL,down INTEGER NOT NULL,peak INTEGER NOT NULL,PRIMARY KEY(bucket,username))",
 "CREATE TABLE IF NOT EXISTS audit (id INTEGER PRIMARY KEY,at INTEGER NOT NULL,source TEXT NOT NULL,action TEXT NOT NULL,target TEXT NOT NULL,status TEXT NOT NULL)",
 "CREATE TABLE IF NOT EXISTS notices (key TEXT PRIMARY KEY,title TEXT NOT NULL,detail TEXT NOT NULL,level TEXT NOT NULL,at INTEGER NOT NULL,seen INTEGER NOT NULL DEFAULT 0,active INTEGER NOT NULL DEFAULT 1)"}{
  if _,err=db.Exec(q);err!=nil{db.Close();return nil,err}
 };return &historyStore{db:db,path:filepath.Clean(path)},nil
}
func deltaCounter(now,old int64)int64{if now<0{return 0};if now<old{return now};return now-old}
func(h *historyStore) sample(ctx context.Context,m systemMetrics,users []panelUser,usersOK bool)error{
 h.maintenanceMu.Lock();defer h.maintenanceMu.Unlock()
 now:=time.Now().UTC().Unix();bucket:=now/900*900
 tx,err:=h.db.BeginTx(ctx,nil);if err!=nil{return err};defer tx.Rollback()
 cfg,err:=readStatisticsSettings(ctx,tx);if err!=nil{return err}
 if cfg.Enabled&&!m.SampledAt.IsZero(){
  _,err=tx.ExecContext(ctx,"INSERT INTO metrics VALUES(?,1,?,?,?,?,?,?) ON CONFLICT(bucket) DO UPDATE SET n=n+1,cpu=cpu+excluded.cpu,mem=mem+excluded.mem,disk=disk+excluded.disk,rx=rx+excluded.rx,tx=tx+excluded.tx,peak=max(peak,excluded.peak)",bucket,m.CPUPercent,metricPercent(m.MemoryUsed,m.MemoryTotal),metricPercent(m.DiskUsed,m.DiskTotal),m.RXBytesPerSecond,m.TXBytesPerSecond,m.TCPConnections);if err!=nil{return err}
 }
 if cfg.Enabled&&usersOK{
  current:=map[string]bool{}
  for _,u:=range users{
   if u.UploadedBytes<0||u.DownloadedBytes<0{continue};current[u.Username]=true
   var up,down int64
   err=tx.QueryRowContext(ctx,"SELECT up,down FROM baseline WHERE username=?",u.Username).Scan(&up,&down)
   du,dd:=int64(0),int64(0);if err==nil{du=deltaCounter(u.UploadedBytes,up);dd=deltaCounter(u.DownloadedBytes,down)}else if err!=sql.ErrNoRows{return err}
   if _,err=tx.ExecContext(ctx,"INSERT INTO baseline VALUES(?,?,?) ON CONFLICT(username) DO UPDATE SET up=excluded.up,down=excluded.down",u.Username,u.UploadedBytes,u.DownloadedBytes);err!=nil{return err}
   if _,err=tx.ExecContext(ctx,"INSERT INTO traffic VALUES(?,?,?,?,?) ON CONFLICT(bucket,username) DO UPDATE SET up=up+excluded.up,down=down+excluded.down,peak=max(peak,excluded.peak)",bucket,u.Username,du,dd,u.ActiveSessions);err!=nil{return err}
  }
  rows,err:=tx.QueryContext(ctx,"SELECT username FROM baseline");if err!=nil{return err};var removed []string;for rows.Next(){var name string;if err=rows.Scan(&name);err!=nil{rows.Close();return err};if !current[name]{removed=append(removed,name)}};err=rows.Err();rows.Close();if err!=nil{return err}
  for _,name:=range removed{if _,err=tx.ExecContext(ctx,"DELETE FROM baseline WHERE username=?",name);err!=nil{return err}}
 }
 if err=pruneStatistics(ctx,tx,now,cfg.RetentionDays);err!=nil{return err}
 // Operational event retention is independent of historical metrics.
 cutoff:=now-90*86400
 for _,q:=range []string{"DELETE FROM audit WHERE at<?","DELETE FROM notices WHERE active=0 AND at<?"}{if _,err=tx.ExecContext(ctx,q,cutoff);err!=nil{return err}}
 return tx.Commit()
}
func(s *server) runHistory(ctx context.Context){
 ticker:=time.NewTicker(time.Minute);defer ticker.Stop()
 count:=0
 for{
  s.metrics.mu.Lock();m:=s.metrics.latest;s.metrics.mu.Unlock()
  c,cancel:=context.WithTimeout(ctx,10*time.Second)
  users,err:=(panelServices{manager:s.manager}).ListUsers(c);cancel()
  if e:=s.history.sample(ctx,m,users,err==nil);e!=nil{log.Printf("history sample: %v",e)}
  if err==nil{s.refreshUserNotices(users)}
  count++;if count%5==1{s.refreshHealthNotices(ctx)}
  if count%60==1{c,cancel:=context.WithTimeout(ctx,35*time.Second);if err:=s.history.compactStatistics(c,false);err!=nil{log.Printf("history maintenance: %v",err)};cancel()}
  select{case <-ctx.Done():return;case <-ticker.C:}
 }
}
type historyPoint struct{At int64 `json:"at"`;Up int64 `json:"up"`;Down int64 `json:"down"`;CPU float64 `json:"cpu"`;Memory float64 `json:"memory"`;Disk float64 `json:"disk"`;RX float64 `json:"rx"`;TX float64 `json:"tx"`;Peak int64 `json:"peak"`}
type trafficSummary struct{Username string `json:"username"`;Up int64 `json:"up"`;Down int64 `json:"down"`;Peak int64 `json:"peak"`}
func(s *server) historyAPI(w http.ResponseWriter,r *http.Request){
 if s.history==nil{http.Error(w,"history unavailable",503);return}
 cfg,err:=readStatisticsSettings(r.Context(),s.history.db);if err!=nil{http.Error(w,"history unavailable",503);return}
 end:=time.Now().UTC().Unix();days:=7
 if raw:=r.URL.Query().Get("days");raw!=""{n,err:=strconv.Atoi(raw);if err!=nil||n<1||n>90{http.Error(w,"invalid period",400);return};days=n}
 start:=end-int64(days)*86400
 if raw:=r.URL.Query().Get("from");raw!=""{t,err:=time.Parse("2006-01-02",raw);if err!=nil{http.Error(w,"invalid date",400);return};start=t.Unix()}
 if raw:=r.URL.Query().Get("to");raw!=""{t,err:=time.Parse("2006-01-02",raw);if err!=nil{http.Error(w,"invalid date",400);return};end=t.Add(24*time.Hour).Unix()}
 if start>=end||end-start>91*86400{http.Error(w,"invalid range",400);return}
 cutoff:=time.Now().UTC().Unix()-int64(cfg.RetentionDays)*86400
 if start<cutoff{start=cutoff}
 interval:=int64(86400);if end-start<=2*86400{interval=3600}
 h:=s.history;points:=map[int64]*historyPoint{}
 get:=func(at int64)*historyPoint{if points[at]==nil{points[at]=&historyPoint{At:at}};return points[at]}
 rows,err:=h.db.QueryContext(r.Context(),"SELECT bucket/?*?,sum(cpu)/sum(n),sum(mem)/sum(n),sum(disk)/sum(n),sum(rx)/sum(n),sum(tx)/sum(n),max(peak) FROM metrics WHERE bucket>=? AND bucket<? GROUP BY 1",interval,interval,start,end);if err!=nil{http.Error(w,"history unavailable",503);return}
 for rows.Next(){var p historyPoint;if rows.Scan(&p.At,&p.CPU,&p.Memory,&p.Disk,&p.RX,&p.TX,&p.Peak)!=nil{rows.Close();http.Error(w,"history unavailable",503);return};points[p.At]=&p};rows.Close()
 username:=r.URL.Query().Get("user");if username!=""&&!panelUsernamePattern.MatchString(username){http.Error(w,"invalid user",400);return}
 rows,err=h.db.QueryContext(r.Context(),"SELECT bucket/?*?,sum(up),sum(down) FROM traffic WHERE bucket>=? AND bucket<? AND (?='' OR username=?) GROUP BY 1",interval,interval,start,end,username,username);if err!=nil{http.Error(w,"history unavailable",503);return}
 for rows.Next(){var at,up,down int64;if rows.Scan(&at,&up,&down)!=nil{rows.Close();http.Error(w,"history unavailable",503);return};p:=get(at);p.Up=up;p.Down=down};rows.Close()
 out:=[]historyPoint{};for at:=start/interval*interval;at<end;at+=interval{if p:=points[at];p!=nil{out=append(out,*p)}}
 rows,err=h.db.QueryContext(r.Context(),"SELECT username,sum(up),sum(down),max(peak) FROM traffic WHERE bucket>=? AND bucket<? AND (?='' OR username=?) GROUP BY username ORDER BY sum(up)+sum(down) DESC LIMIT 500",start,end,username,username);if err!=nil{http.Error(w,"history unavailable",503);return}
 summaries:=[]trafficSummary{};for rows.Next(){var u trafficSummary;if rows.Scan(&u.Username,&u.Up,&u.Down,&u.Peak)==nil{summaries=append(summaries,u)}};rows.Close()
 if r.URL.Query().Get("format")=="csv"{w.Header().Set("Content-Type","text/csv; charset=utf-8");w.Header().Set("Content-Disposition","attachment; filename=statistics.csv");c:=csv.NewWriter(w);_ = c.Write([]string{"utc","uploaded_bytes","downloaded_bytes","cpu_percent","memory_percent","disk_percent","rx_bytes_per_second","tx_bytes_per_second","tcp_peak"});for _,p:=range out{_ = c.Write([]string{time.Unix(p.At,0).UTC().Format(time.RFC3339),strconv.FormatInt(p.Up,10),strconv.FormatInt(p.Down,10),fmt.Sprintf("%.2f",p.CPU),fmt.Sprintf("%.2f",p.Memory),fmt.Sprintf("%.2f",p.Disk),fmt.Sprintf("%.2f",p.RX),fmt.Sprintf("%.2f",p.TX),strconv.FormatInt(p.Peak,10)})};c.Flush();return}
 writeJSON(w,200,map[string]any{"points":out,"users":summaries,"from":start,"to":end,"enabled":cfg.Enabled,"retention_days":cfg.RetentionDays})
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
  if route=="/api/login"&&status=="error"{s.history.notice("login:"+clientIP(r),"Неудачная авторизация","IP: "+boundedText(clientIP(r),64),"warning")}
  if _,err:=s.history.db.Exec("INSERT INTO audit(at,source,action,target,status) VALUES(?,?,?,?,?)",time.Now().Unix(),"panel",route,boundedText(clientIP(r),64),status);err!=nil{log.Printf("audit insert: %v",err)}
  _,_=s.history.db.Exec("DELETE FROM audit WHERE id <= (SELECT coalesce(max(id),0)-50000 FROM audit)")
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
 _,_ = h.db.Exec("INSERT INTO notices(key,title,detail,level,at) VALUES(?,?,?,?,?) ON CONFLICT(key) DO UPDATE SET title=excluded.title,detail=excluded.detail,level=excluded.level,active=1,seen=CASE WHEN active=0 THEN 0 ELSE seen END,at=CASE WHEN active=0 THEN excluded.at ELSE at END",key,title,detail,level,time.Now().Unix())
}
func(h *historyStore)resolve(key string){_,_=h.db.Exec("UPDATE notices SET active=0 WHERE key=?",key)}
func(s *server)refreshUserNotices(users []panelUser){
 active:=map[string]bool{};now:=time.Now();for _,u:=range users{
  key:="quota:"+u.Username;if u.TrafficLimitBytes>0&&float64(u.UsedBytes)/float64(u.TrafficLimitBytes)>=.8{active[key]=true;s.history.notice(key,"Лимит трафика",u.Username+": использовано не менее 80%","warning")}
  key="expiry:"+u.Username;if t,e:=time.Parse(time.RFC3339,u.ExpiresAt);e==nil&&t.Before(now.Add(72*time.Hour)){active[key]=true;level:="warning";detail:=u.Username+": срок истекает в течение 3 дней";if t.Before(now){level="error";detail=u.Username+": срок истёк"};s.history.notice(key,"Срок действия",detail,level)}
 }
 rows,e:=s.history.db.Query("SELECT key FROM notices WHERE active=1 AND (key LIKE 'quota:%' OR key LIKE 'expiry:%')");if e!=nil{return};var stale []string;for rows.Next(){var k string;if rows.Scan(&k)==nil&&!active[k]{stale=append(stale,k)}};rows.Close();for _,k:=range stale{s.history.resolve(k)}
}
func(s *server)refreshHealthNotices(ctx context.Context){
 c,cancel:=context.WithTimeout(ctx,30*time.Second);defer cancel()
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
 var audit struct{Events []auditEntry `json:"events"`}
 if s.manager.call(c,"audit.list",nil,&audit)==nil{
  for _,e:=range audit.Events{if e.Status=="failed"&&e.At>=time.Now().Add(-24*time.Hour).Unix(){s.history.notice("operation:"+e.Target,"Ошибка операции",e.Action+" · "+boundedText(e.Target,100),"error")}}
 }
 // Login alerts expire from the active list after one day.
 _,_=s.history.db.Exec("UPDATE notices SET active=0 WHERE (key LIKE 'login:%' OR key LIKE 'operation:%') AND at<?",time.Now().Add(-24*time.Hour).Unix())
 _,_=s.history.db.Exec("DELETE FROM notices WHERE key IN (SELECT key FROM notices ORDER BY active DESC,at DESC LIMIT -1 OFFSET 2000)")
}
func(s *server)notificationsAPI(w http.ResponseWriter,r *http.Request){
 if s.history==nil{http.Error(w,"notifications unavailable",503);return}
 rows,err:=s.history.db.QueryContext(r.Context(),"SELECT key,title,detail,level,at,seen,active FROM notices ORDER BY active DESC,at DESC LIMIT 200");if err!=nil{http.Error(w,"notifications unavailable",503);return};defer rows.Close()
 items:=[]map[string]any{};for rows.Next(){var k,t,d,l string;var at int64;var seen,active int;if rows.Scan(&k,&t,&d,&l,&at,&seen,&active)==nil{items=append(items,map[string]any{"key":k,"title":t,"detail":d,"level":l,"at":at,"read":seen!=0,"active":active!=0})}}
 writeJSON(w,200,map[string]any{"items":items})
}
func(s *server)readNotification(w http.ResponseWriter,r *http.Request){
 if s.history==nil{http.Error(w,"notifications unavailable",503);return};var in struct{Key string `json:"key"`};if !strictSecurityJSON(w,r,&in){return}
 if len(in.Key)>256{http.Error(w,"invalid key",400);return};var err error
 if in.Key=="all"{_,err=s.history.db.Exec("UPDATE notices SET seen=1")}else{_,err=s.history.db.Exec("UPDATE notices SET seen=1 WHERE key=?",in.Key)}
 if err!=nil{http.Error(w,"cannot mark notification",503);return};writeJSON(w,200,map[string]string{"status":"ok"})
}
