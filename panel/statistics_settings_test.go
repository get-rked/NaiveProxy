package main

import (
 "context"
 "encoding/json"
 "net/http"
 "net/http/httptest"
 "path/filepath"
 "strings"
 "testing"
 "time"
)

func statisticCount(t *testing.T,h *historyStore,table string)int{
 t.Helper()
 var n int
 if err:=h.db.QueryRow("SELECT count(*) FROM "+table).Scan(&n);err!=nil{t.Fatal(err)}
 return n
}
func TestStatisticsOptInRetentionAndResume(t *testing.T){
 ctx:=context.Background()
 path:=filepath.Join(t.TempDir(),"history.sqlite")
 h,err:=openHistory(path);if err!=nil{t.Fatal(err)}
 cfg,err:=readStatisticsSettings(ctx,h.db)
 if err!=nil||cfg.Enabled||cfg.RetentionDays!=7{t.Fatalf("defaults: %+v %v",cfg,err)}
 m:=systemMetrics{SampledAt:time.Now(),CPUPercent:30}
 user:=func(up,down int64)[]panelUser{return []panelUser{{Username:"alice",UploadedBytes:up,DownloadedBytes:down}}}
 if err=h.sample(ctx,m,user(100,200),true);err!=nil{t.Fatal(err)}
 for _,table:=range []string{"metrics","traffic","baseline"}{if statisticCount(t,h,table)!=0{t.Fatal("disabled collection wrote "+table)}}
 if err=h.configureStatistics(ctx,statisticsSettings{Enabled:true,RetentionDays:3});err!=nil{t.Fatal(err)}
 if err=h.sample(ctx,m,user(100,200),true);err!=nil{t.Fatal(err)}
 if err=h.sample(ctx,m,user(150,250),true);err!=nil{t.Fatal(err)}
 old:=time.Now().Unix()-2*86400
 older:=time.Now().Unix()-4*86400
 for _,bucket:=range []int64{old,older}{
  if _,err=h.db.Exec("INSERT INTO metrics VALUES(?,1,1,1,1,1,1,1)",bucket);err!=nil{t.Fatal(err)}
  if _,err=h.db.Exec("INSERT INTO traffic VALUES(?,'alice',11,12,1)",bucket);err!=nil{t.Fatal(err)}
 }
 if err=h.sample(ctx,m,user(160,260),true);err!=nil{t.Fatal(err)}
 if statisticCount(t,h,"metrics")!=2||statisticCount(t,h,"traffic")!=2{t.Fatal("automatic retention did not remove expired buckets")}
 h.notice("quota:alice","Limit","80%","warning")
 if _,err=h.db.Exec("INSERT INTO audit(at,source,action,target,status) VALUES(?,?,?,?,?)",time.Now().Unix()-2*86400,"panel","test","alice","ok");err!=nil{t.Fatal(err)}
 if err=h.configureStatistics(ctx,statisticsSettings{Enabled:false,RetentionDays:1});err!=nil{t.Fatal(err)}
 if statisticCount(t,h,"metrics")!=1||statisticCount(t,h,"traffic")!=1||statisticCount(t,h,"baseline")!=0{t.Fatal("shorter retention or disable not applied")}
 // Disabled collection still prunes expired data on the periodic pass.
 if _,err=h.db.Exec("INSERT INTO traffic VALUES(?,'alice',999,999,1)",old);err!=nil{t.Fatal(err)}
 if err=h.sample(ctx,m,user(1000,2000),true);err!=nil{t.Fatal(err)}
 if statisticCount(t,h,"traffic")!=1||statisticCount(t,h,"baseline")!=0||statisticCount(t,h,"audit")!=1||statisticCount(t,h,"notices")!=1{t.Fatal("disabled maintenance removed event data or kept expired history")}
 if err=h.db.Close();err!=nil{t.Fatal(err)}
 h,err=openHistory(path);if err!=nil{t.Fatal(err)};defer h.db.Close()
 cfg,err=readStatisticsSettings(ctx,h.db);if err!=nil||cfg.Enabled||cfg.RetentionDays!=1{t.Fatalf("settings lost on restart: %+v %v",cfg,err)}
 if err=h.configureStatistics(ctx,statisticsSettings{Enabled:true,RetentionDays:1});err!=nil{t.Fatal(err)}
 if err=h.sample(ctx,m,user(1000,2000),true);err!=nil{t.Fatal(err)}
 if err=h.sample(ctx,m,user(1007,2009),true);err!=nil{t.Fatal(err)}
 var up,down int64
 if err=h.db.QueryRow("SELECT sum(up),sum(down) FROM traffic").Scan(&up,&down);err!=nil||up!=67||down!=69{t.Fatalf("disabled interval counted: %d %d %v",up,down,err)}
}

func TestStatisticsSettingsAndClearProtectedAPI(t *testing.T){
 s,credentials:=testServer(t)
 h,err:=openHistory(filepath.Join(t.TempDir(),"history.sqlite"));if err!=nil{t.Fatal(err)};defer h.db.Close()
 s.history=h
 cookie,csrf:=loginRequestWithCSRF(t,s,credentials)
 call:=func(method,path,body string,authenticated,withCSRF bool)*httptest.ResponseRecorder{
  r:=httptest.NewRequest(method,path,strings.NewReader(body));if authenticated{r.AddCookie(cookie)};if withCSRF{r.Header.Set("X-CSRF-Token",csrf)}
  w:=httptest.NewRecorder();s.routes().ServeHTTP(w,r);return w
 }
 path:="/api/history/settings"
 w:=call(http.MethodGet,path,"",false,false);if w.Code!=401{t.Fatal("settings exposed")}
 payload:=`{"enabled":true,"retention_days":14}`
 if w=call(http.MethodPost,path,payload,true,false);w.Code!=403{t.Fatal("missing CSRF accepted")}
 for _,bad:=range []string{`{"enabled":true,"retention_days":0}`,`{"enabled":true,"retention_days":91}`,`{"enabled":true,"retention_days":1.5}`,`{"retention_days":7}`,`{"enabled":true}`,`{"enabled":true,"retention_days":7,"extra":1}`}{
  if w=call(http.MethodPost,path,bad,true,true);w.Code!=400{t.Fatalf("invalid settings accepted: %s (%d)",bad,w.Code)}
 }
 w=call(http.MethodPost,path,payload,true,true)
 var status statisticsStatus
 if w.Code!=200||json.Unmarshal(w.Body.Bytes(),&status)!=nil||!status.Enabled||status.RetentionDays!=14||status.DatabaseBytes<=0{t.Fatalf("settings update: %d %s",w.Code,w.Body.String())}
 if err=h.sample(context.Background(),systemMetrics{SampledAt:time.Now()},[]panelUser{{Username:"alice",UploadedBytes:100}},true);err!=nil{t.Fatal(err)}
 h.notice("quota:alice","Limit","80%","warning")
 clearPath:="/api/history/clear"
 if w=call(http.MethodPost,clearPath,`{"confirm":true}`,false,true);w.Code!=401{t.Fatal("public clear accepted")}
 if w=call(http.MethodPost,clearPath,`{"confirm":true}`,true,false);w.Code!=403{t.Fatal("clear without CSRF accepted")}
 if w=call(http.MethodPost,clearPath,`{"confirm":false}`,true,true);w.Code!=400{t.Fatal("unconfirmed clear accepted")}
 if statisticCount(t,h,"traffic")==0{t.Fatal("rejected clear deleted data")}
 w=call(http.MethodPost,clearPath,`{"confirm":true}`,true,true)
 if w.Code!=200||json.Unmarshal(w.Body.Bytes(),&status)!=nil||!status.Enabled||status.RetentionDays!=14{t.Fatalf("clear: %d %s",w.Code,w.Body.String())}
 for _,table:=range []string{"metrics","traffic","baseline"}{if statisticCount(t,h,table)!=0{t.Fatal("clear kept "+table)}}
 if statisticCount(t,h,"audit")==0||statisticCount(t,h,"notices")!=1{t.Fatal("clear removed events")}
 w=call(http.MethodGet,"/api/history?days=90","",true,false)
 if w.Code!=200||!strings.Contains(w.Body.String(),`"retention_days":14`){t.Fatalf("history status: %d %s",w.Code,w.Body.String())}
}

func TestStatisticsClearReclaimsDatabaseSpace(t *testing.T){
 ctx:=context.Background()
 h,err:=openHistory(filepath.Join(t.TempDir(),"history.sqlite"));if err!=nil{t.Fatal(err)};defer h.db.Close()
 if _,err=h.db.Exec("WITH RECURSIVE seq(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM seq WHERE n<12000) INSERT INTO traffic SELECT n,'alice',100,200,1 FROM seq");err!=nil{t.Fatal(err)}
 h.notice("quota:alice","Limit","80%","warning")
 if err=h.compactStatistics(ctx,false);err!=nil{t.Fatal(err)}
 before,err:=h.statisticsStatus(ctx);if err!=nil{t.Fatal(err)}
 if err=h.clearStatistics(ctx);err!=nil{t.Fatal(err)}
 if err=h.compactStatistics(ctx,true);err!=nil{t.Fatal(err)}
 after,err:=h.statisticsStatus(ctx);if err!=nil{t.Fatal(err)}
 if after.DatabaseBytes>=before.DatabaseBytes{t.Fatalf("space was not reclaimed: %d -> %d",before.DatabaseBytes,after.DatabaseBytes)}
 if statisticCount(t,h,"notices")!=1{t.Fatal("compaction removed notices")}
}

func TestLegacyHistoryMigrationDefaultsToDisabled(t *testing.T){
 ctx:=context.Background()
 path:=filepath.Join(t.TempDir(),"history.sqlite")
 h,err:=openHistory(path);if err!=nil{t.Fatal(err)}
 if _,err=h.db.Exec("DROP TABLE statistics_settings");err!=nil{t.Fatal(err)}
 if _,err=h.db.Exec("INSERT INTO traffic VALUES(?,'alice',12,34,1)",time.Now().Unix());err!=nil{t.Fatal(err)}
 if err=h.db.Close();err!=nil{t.Fatal(err)}
 h,err=openHistory(path);if err!=nil{t.Fatal(err)};defer h.db.Close()
 cfg,err:=readStatisticsSettings(ctx,h.db);if err!=nil||cfg.Enabled||cfg.RetentionDays!=7||statisticCount(t,h,"traffic")!=1{t.Fatalf("legacy migration: %+v %v",cfg,err)}
}
