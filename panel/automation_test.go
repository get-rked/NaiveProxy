package main

import (
 "context"
 "encoding/json"
 "net/http/httptest"
 "os"
 "path/filepath"
 "strings"
 "testing"
 "time"
)

func TestAutomationSettingsAndGuard(t *testing.T){
 dir:=t.TempDir()
 h,err:=openHistory(filepath.Join(dir,"automation.sqlite"))
 if err!=nil{t.Fatal(err)}
 defer h.db.Close()
 s:=&server{history:h,auth:&authManager{}}
 if !s.prepareAutomation(){t.Fatal("schema")}
 cfg,ok:=s.loadAutomation()
 if !ok||cfg.Backup||cfg.Telegram||cfg.Metrics||cfg.Cycle!=""{t.Fatal(cfg)}
 cfg.Hours=3
 cfg.Telegram=true
 cfg.Token="123456789:"+strings.Repeat("x",30)
 cfg.Chat="12345"
 data,_:=json.Marshal(cfg)
 for _,want:=range []int{200,409}{
  w:=httptest.NewRecorder()
  s.automationAPI(w,httptest.NewRequest("POST","/api/automation",strings.NewReader(string(data))))
  if w.Code!=want||strings.Contains(w.Body.String(),cfg.Token){t.Fatal(w.Code)}
 }
 if s.auth.sessionLifetime()!=3*time.Hour{t.Fatal("session duration")}
 cfg.Templates=[]accessPreset{{Name:"trial"},{Name:"trial"}}
 if cfg.valid(){t.Fatal("duplicate template")}
 file:=filepath.Join(dir,"allow")
 if err:=os.WriteFile(file,[]byte("192.0.2.0/24\n2001:db8::/32\n"),0600);err!=nil{t.Fatal(err)}
 if s.auth.readNetworks(file)!=nil||s.auth.permitted("198.51.100.1")||!s.auth.permitted("192.0.2.10")||!s.auth.permitted("2001:db8::2"){t.Fatal("CIDR")}
}

func TestPeriodsAndSingleSubmission(t *testing.T){
 now:=time.Date(2027,1,1,0,0,0,0,time.UTC)
 if cycleStamp("weekly",now)!="2026-W53"||cycleStamp("monthly",now)!="2027-01"||cycleStamp("daily",now)!="2027-01-01"{t.Fatal("calendar")}
 h,err:=openHistory(filepath.Join(t.TempDir(),"jobs.sqlite"))
 if err!=nil{t.Fatal(err)}
 defer h.db.Close()
 s:=&server{history:h,auth:&authManager{}}
 if !s.prepareAutomation(){t.Fatal("schema")}
 calls:=0
 start:=func()(acceptedOperation,error){calls++;return acceptedOperation{OperationID:strings.Repeat("a",64)},nil}
 for _,period:=range []string{"2026-12","2026-12","2027-01","2027-01"}{
  s.periodic(context.Background(),"reset/monthly/alice",period,false,start)
 }
 if calls!=1{t.Fatal(calls)}
}

func TestStreamSnapshotCache(t *testing.T){
 s:=&server{}
 s.activity.rows=[]panelUser{{Username:"alice"}}
 s.activity.until=time.Now().Add(time.Second)
 if rows,err:=s.streamUsers(context.Background());err!=nil||len(rows)!=1{t.Fatal(rows,err)}
 s.activity.until=time.Time{}
 if _,err:=s.streamUsers(context.Background());err==nil{t.Fatal("expired cache used without bridge")}
}
