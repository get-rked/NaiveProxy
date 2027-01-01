package main

import (
 "context"
 "fmt"
 "net/http"
 "time"
)

type exitSample struct{
 Online bool
 Checked,Sent,Received int64
 Failovers map[string]string
}

func (s *server) refreshExits(ctx context.Context) map[string]exitSample{
 var status map[string]exitSample
 if s.manager.call(ctx,"outbounds.status",nil,&status)!=nil{return nil}
 h:=s.history
 for name,e:=range status{
  key:="exit:"+name
  if e.Checked>0&&time.Since(time.Unix(e.Checked,0))<65*time.Minute&&!e.Online{
   h.notice(key,"Исходящее подключение недоступно",name,"warning")
  }else if e.Online{h.resolve(key)}
 }
 for group,member:=range status["direct"].Failovers{
  var old string
  err:=h.db.QueryRow("SELECT member FROM last_exit WHERE name=?",group).Scan(&old)
  if err==nil&&old==member{continue}
  if err==nil{
   key:="failover:"+group
   h.resolve(key)
   h.notice(key,"Смена выхода каскада",group+" · "+old+" → "+member,"warning")
   h.appendPanelAudit(auditEntry{time.Now().Unix(),"panel","outbound.failover",group+" · "+old+" → "+member,"ok"})
  }
  h.db.Exec("INSERT OR REPLACE INTO last_exit VALUES(?,?,?)",group,member,time.Now().Unix())
 }
 return status
}

// Fixed buckets. Keep at most 168 hourly snapshots for each of 500 users
// and 33 exits. Bound churn from renamed accounts separately.
func (s *server) saveSeries(now int64,users []panelUser,exits map[string]exitSample){
 db:=s.history.db
 bucket:=now/3600*3600
 tx,err:=db.Begin()
 if err!=nil{return}
 defer tx.Rollback()
 insert,err:=tx.Prepare("INSERT OR REPLACE INTO traffic_series VALUES(?,?,?,?,?)")
 if err!=nil{return}
 defer insert.Close()
 for _,u:=range users{
  if _,err=insert.Exec(bucket,"user",u.Username,u.UploadedBytes,u.DownloadedBytes);err!=nil{return}
 }
 for name,e:=range exits{
  if _,err=insert.Exec(bucket,"exit",name,e.Sent,e.Received);err!=nil{return}
 }
 if _,err=tx.Exec("DELETE FROM traffic_series WHERE rowid IN (SELECT rowid FROM traffic_series ORDER BY at DESC LIMIT -1 OFFSET 90000)");err!=nil{return}
 tx.Commit()
}

func(s *server) seriesAPI(w http.ResponseWriter,r *http.Request){
 w.Header().Set("Cache-Control","no-store")
 q:=r.URL.Query()
 kind,name:=q.Get("kind"),q.Get("name")
 if s.history==nil||!panelUsernamePattern.MatchString(name)||(kind!="user"&&kind!="exit"){
  http.Error(w,"invalid series",400);return
 }
 rows,err:=s.history.db.QueryContext(r.Context(),"SELECT at,up,down FROM traffic_series WHERE kind=? AND name=? ORDER BY at",kind,name)
 if err!=nil{http.Error(w,"series unavailable",503);return}
 defer rows.Close()
 data:=[][3]int64{}
 for rows.Next(){
  var v [3]int64
  if rows.Scan(&v[0],&v[1],&v[2])!=nil{http.Error(w,"invalid sample",503);return}
  data=append(data,v)
 }
 if rows.Err()!=nil{http.Error(w,"series unavailable",503);return}
 writeJSON(w,200,data)
}

func(s *server) refreshBans(ctx context.Context){
 var bans struct{IPs []string}
 if s.manager.call(ctx,"panel-bans.status",map[string]string{"IP":""},&bans)!=nil{return}
 if len(bans.IPs)>0{
  s.history.notice("fail2ban:active","Активные блокировки Fail2ban",fmt.Sprintf("Заблокировано IP · %d",len(bans.IPs)),"warning")
 }else{s.history.resolve("fail2ban:active")}
}
