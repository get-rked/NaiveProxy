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
 if !ok||cfg.Backup||cfg.Control||cfg.Metrics||cfg.Cycle!=""{t.Fatal(cfg)}
 cfg.Hours=3
 cfg.Control=true
 cfg.Token="123456789:"+strings.Repeat("x",30)
 cfg.Owner="12345"
 raw,_:=json.Marshal(cfg)
 if _,err=h.db.Exec("UPDATE automation SET data=? WHERE id=1",string(raw));err!=nil{t.Fatal(err)}
 cfg.Hours=4
 savedToken:=cfg.Token
 cfg.Token=""
 data,_:=json.Marshal(cfg)
 for _,want:=range []int{200,409}{
  w:=httptest.NewRecorder()
  s.automationAPI(w,httptest.NewRequest("POST","/api/automation",strings.NewReader(string(data))))
  if w.Code!=want||strings.Contains(w.Body.String(),savedToken){t.Fatal(w.Code)}
 }
 if s.auth.sessionLifetime()!=4*time.Hour{t.Fatal("session duration")}
 if updated,ok:=s.loadAutomation();!ok||updated.Token!=savedToken||!updated.Control{t.Fatal("bot settings lost")}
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

func TestUsageRollup(t *testing.T){
 h,err:=openHistory(filepath.Join(t.TempDir(),"usage.sqlite"))
 if err!=nil{t.Fatal(err)}
 defer h.db.Close()
 s:=&server{history:h,auth:&authManager{}}
 if !s.prepareAutomation(){t.Fatal("schema")}
 s.saveLoad(86400,10,7,100,200)
 s.saveLoad(86460,9,5,50,80)
 s.saveLoad(90000,9,4,60,90)
 for span,n:=range map[string]int{"minute":3,"hour":2,"day":1}{
  w:=httptest.NewRecorder()
  s.automationAPI(w,httptest.NewRequest("GET","/api/automation?span="+span,nil))
  var response struct{Samples [][5]int64}
  if json.Unmarshal(w.Body.Bytes(),&response)!=nil||len(response.Samples)!=n{t.Fatal(span,w.Code,w.Body.String())}
  if span=="day"&&response.Samples[0]!=[5]int64{86400,9,7,60,90}{t.Fatal(response.Samples)}
 }
 s.automationTick(time.Unix(100*86400,0))
 var remaining int
 if err:=h.db.QueryRow("SELECT (SELECT count(*) FROM load_samples)+(SELECT count(*) FROM load_rollups)").Scan(&remaining);err!=nil||remaining!=0{t.Fatal(remaining,err)}
}

func TestNewLoginIPBaseline(t *testing.T){
 h,err:=openHistory(filepath.Join(t.TempDir(),"history.sqlite"))
 if err!=nil{t.Fatal(err)}
 defer h.db.Close()
 if h.newLoginIP("192.0.2.1"){t.Fatal("first login must establish a baseline")}
 for _,record:=range []auditEntry{{time.Now().Unix(),"panel","/api/login","192.0.2.1","ok"},{time.Now().Unix(),"panel","/api/login","192.0.2.2","error"}} {
  if err:=h.appendPanelAudit(record);err!=nil{t.Fatal(err)}
 }
 if h.newLoginIP("192.0.2.1")||!h.newLoginIP("192.0.2.2"){t.Fatal("unexpected IP history")}
}

func TestStreamFramesSharedAndResynchronized(t *testing.T){
 c:=activityCache{rows:[]panelUser{{Username:"alice"}},revision:1}
 first,id,err:=c.frame(0)
 second,_,_:=c.frame(0)
 if err!=nil||len(first)==0||&first[0]!=&second[0]||!strings.Contains(string(first),`"full":true`){t.Fatal("full frame not shared")}
 c.revision++
 idle,_,_:=c.frame(id)
 if !strings.HasPrefix(string(idle),": alive"){t.Fatal("unchanged frame")}
 c.rows=[]panelUser{{Username:"bob"}}
 c.revision++
 delta,_,_:=c.frame(2)
 if !strings.Contains(string(delta),`"removed":["alice"]`){t.Fatal(string(delta))}
 full,_,_:=c.frame(1)
 if !strings.Contains(string(full),`"full":true`)||!strings.Contains(string(full),"bob"){t.Fatal(string(full))}
}

func TestLegacyTelegramControlAndSettings(t *testing.T){
 h,err:=openHistory(filepath.Join(t.TempDir(),"telegram.sqlite"))
 if err!=nil{t.Fatal(err)}
 defer h.db.Close()
 s:=&server{history:h,auth:&authManager{}}
 if !s.prepareAutomation(){t.Fatal("schema")}
 token:="1234567:"+strings.Repeat("x",30)
 for _,enabled:=range []bool{false,true}{
  legacy:=map[string]any{"Hours":12,"Keep":7,"Telegram":true,"Chat":"-123","Token":token,"Control":enabled,"Categories":[]string{"system"}}
  if enabled{legacy["Owner"]="42"}
  raw,_:=json.Marshal(legacy)
  if _,err=h.db.Exec("UPDATE automation SET data=?,rev=0 WHERE id=1",string(raw));err!=nil{t.Fatal(err)}
  cfg,ok:=s.loadAutomation()
  if !ok||cfg.Control!=enabled||(enabled&&(cfg.Token!=token||cfg.Owner!="42"))||(!enabled&&cfg.Token!=""){t.Fatal("legacy bot permissions changed")}
  out:=httptest.NewRecorder()
  s.automationAPI(out,httptest.NewRequest("GET","/api/automation",nil))
  if out.Code!=200{t.Fatal(out.Code)}
  for _,hidden:=range []string{token,`"Chat"`,`"Telegram"`,`"Categories"`}{
   if strings.Contains(out.Body.String(),hidden){t.Fatal("obsolete settings or token returned")}
  }
  cfg.Control=false
  cfg.Token=""
  raw,_=json.Marshal(cfg)
  out=httptest.NewRecorder()
  s.automationAPI(out,httptest.NewRequest("POST","/api/automation",strings.NewReader(string(raw))))
  if out.Code!=200{t.Fatal(out.Code)}
  var stored string
  if err=h.db.QueryRow("SELECT data FROM automation WHERE id=1").Scan(&stored);err!=nil||strings.Contains(stored,token)||strings.Contains(stored,`"42"`){t.Fatal("bot credentials retained after disabling")}
 }
}

func TestMovedSettingsIgnoreOldProfiles(t *testing.T) {
	h, err := openHistory(filepath.Join(t.TempDir(), "automation.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer h.db.Close()
	s := &server{history: h, auth: &authManager{}}
	if !s.prepareAutomation() {
		t.Fatal("schema")
	}
	const legacy = `{"Hours":8,"Keep":12,"Backup":true,"Metrics":true,"Cycle":"weekly","Templates":[{"Name":"old"}]}`
	if _, err := h.db.Exec("UPDATE automation SET data=? WHERE id=1", legacy); err != nil {
		t.Fatal(err)
	}
	const url = "/api/automation?span=none"
	w := httptest.NewRecorder()
	s.automationAPI(w, httptest.NewRequest("GET", url, nil))
	var response struct{ Settings automationConfig }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &response) != nil || strings.Contains(w.Body.String(), "Templates") || strings.Contains(w.Body.String(), "samples") {
		t.Fatal(w.Code, w.Body.String())
	}
	want := automationConfig{Hours: 8, Keep: 12, Backup: true, Metrics: true, Cycle: "weekly"}
	if response.Settings != want {
		t.Fatal("missing existing settings")
	}
	w = httptest.NewRecorder()
	s.automationAPI(w, httptest.NewRequest("POST", url, strings.NewReader(legacy)))
	if w.Code != 400 {
		t.Fatal("profile submission was accepted")
	}
	want.Hours = 6
	body, _ := json.Marshal(want)
	w = httptest.NewRecorder()
	s.automationAPI(w, httptest.NewRequest("POST", url, strings.NewReader(string(body))))
	want.Revision++
	if got, ok := s.loadAutomation(); !ok || w.Code != 200 || got != want || s.auth.sessionLifetime() != 6*time.Hour {
		t.Fatal("saving the session duration affected another setting")
	}
}
