package traffic

import (
 "database/sql"
 "encoding/json"
 "os"
 "path/filepath"
 "testing"
 "time"

 _ "github.com/mattn/go-sqlite3"
 "github.com/get-rked/NaiveProxy/internal/database"
 "github.com/get-rked/NaiveProxy/internal/secretstore"
 "github.com/get-rked/NaiveProxy/internal/users"
)

func setup(t *testing.T,limit int64)(*Collector,*users.Service,string) {
 t.Helper();dir:=t.TempDir();db,err:=sql.Open("sqlite3","file:"+t.Name()+"?mode=memory&cache=shared");if err!=nil{t.Fatal(err)}
 db.SetMaxOpenConns(1);t.Cleanup(func(){_ = db.Close()})
 if err:=database.Migrate(db);err!=nil{t.Fatal(err)}
 secret,err:=secretstore.Open(filepath.Join(dir,"master.key"));if err!=nil{t.Fatal(err)}
 us:=users.New(db,secret);if _,err:=us.Create("alice","correct-horse-battery","",limit);err!=nil{t.Fatal(err)}
 path:=filepath.Join(dir,"traffic","events.jsonl");collector,err:=New(db,path);if err!=nil{t.Fatal(err)}
 return collector,us,path
}
func writeEvent(t *testing.T,path,id string,up,down int64,newline bool){writeEventWithUserID(t,path,id,"",up,down,newline)}
func writeEventWithUserID(t *testing.T,path,id,userID string,up,down int64,newline bool) {
 t.Helper();event:=Event{ID:id,UserID:userID,Username:"alice",UploadBytes:up,DownloadBytes:down,Timestamp:time.Now().UTC().Format(time.RFC3339Nano)}
 b,err:=json.Marshal(event);if err!=nil{t.Fatal(err)};if newline{b=append(b,'\n')}
 if err:=os.MkdirAll(filepath.Dir(path),0700);err!=nil{t.Fatal(err)}
 f,err:=os.OpenFile(path,os.O_CREATE|os.O_APPEND|os.O_WRONLY,0600);if err!=nil{t.Fatal(err)}
 if _,err=f.Write(b);err!=nil{t.Fatal(err)};if err=f.Close();err!=nil{t.Fatal(err)}
}
func TestProcessEventsAndDisableAtLimit(t *testing.T) {
 c,u,path:=setup(t,1000);writeEvent(t,path,"00000000000000000000000000000001",200,300,true);writeEvent(t,path,"00000000000000000000000000000002",300,300,true)
 changed,err:=c.ProcessAvailable();if err!=nil||!changed{t.Fatalf("changed=%v err=%v",changed,err)}
 list,err:=u.List();if err!=nil{t.Fatal(err)};if list[0].TrafficUsedBytes!=1100||list[0].Status!="disabled"{t.Fatalf("%+v",list[0])}
 changed,err=c.ProcessAvailable();if err!=nil||changed{t.Fatalf("duplicate replay changed=%v err=%v",changed,err)}
 list,err=u.List();if err!=nil||list[0].TrafficUsedBytes!=1100{t.Fatalf("%+v %v",list,err)}
}
func TestPartialLineIsNotConsumedUntilComplete(t *testing.T) {
 c,u,path:=setup(t,0);writeEvent(t,path,"00000000000000000000000000000003",10,20,false)
 changed,err:=c.ProcessAvailable();if err!=nil||changed{t.Fatalf("partial line: %v %v",changed,err)}
 f,err:=os.OpenFile(path,os.O_APPEND|os.O_WRONLY,0600);if err!=nil{t.Fatal(err)};if _,err=f.Write([]byte("\n"));err!=nil{t.Fatal(err)};_ = f.Close()
 changed,err=c.ProcessAvailable();if err!=nil||changed{t.Fatalf("usage-only event should not require Caddy reload: %v %v",changed,err)}
 list,err:=u.List();if err!=nil||list[0].TrafficUsedBytes!=30{t.Fatalf("%+v %v",list,err)}
}
func TestMalformedEventDoesNotAdvanceOffset(t *testing.T) {
 c,_,path:=setup(t,0);if err:=os.MkdirAll(filepath.Dir(path),0700);err!=nil{t.Fatal(err)};if err:=os.WriteFile(path,[]byte("{bad}\n"),0600);err!=nil{t.Fatal(err)}
 if _,err:=c.ProcessAvailable();err==nil{t.Fatal("invalid event accepted")}
}
func TestTrafficEventUsesStableUserID(t *testing.T) {
 c,u,path:=setup(t,1000);oldUsers,err:=u.List();if err!=nil{t.Fatal(err)};oldID:=oldUsers[0].ID
 if err:=u.Delete(oldID);err!=nil{t.Fatal(err)}
 recreated,err:=u.Create("alice","another-correct-password","",1000);if err!=nil{t.Fatal(err)}
 writeEventWithUserID(t,path,"00000000000000000000000000000011",oldID,400,500,true)
 changed,err:=c.ProcessAvailable();if err!=nil||changed{t.Fatalf("old identity event changed=%v err=%v",changed,err)}
 current,err:=u.Get(recreated.ID);if err!=nil{t.Fatal(err)};if current.TrafficUsedBytes!=0{t.Fatalf("recreated account received old usage: %+v",current)}
 writeEventWithUserID(t,path,"00000000000000000000000000000012",recreated.ID,300,400,true)
 changed,err=c.ProcessAvailable();if err!=nil||changed{t.Fatalf("current identity event changed=%v err=%v",changed,err)}
 current,err=u.Get(recreated.ID);if err!=nil{t.Fatal(err)};if current.TrafficUsedBytes!=700{t.Fatalf("usage not attributed by stable ID: %+v",current)}
}

func TestLegacyTrafficEventBeforeAccountCreationIsIgnored(t *testing.T) {
 c,u,path:=setup(t,1000)
 old,err:=u.List();if err!=nil{t.Fatal(err)}
 if err:=u.Delete(old[0].ID);err!=nil{t.Fatal(err)}
 recreated,err:=u.Create("alice","another-correct-password","",1000);if err!=nil{t.Fatal(err)}
 event:=Event{ID:"00000000000000000000000000000013",Username:"alice",UploadBytes:100,DownloadBytes:200,Timestamp:time.Now().UTC().Add(-time.Hour).Format(time.RFC3339Nano)}
 raw,err:=json.Marshal(event);if err!=nil{t.Fatal(err)}
 if err:=os.MkdirAll(filepath.Dir(path),0700);err!=nil{t.Fatal(err)}
 if err:=os.WriteFile(path,append(raw,'\n'),0600);err!=nil{t.Fatal(err)}
 if _,err:=c.ProcessAvailable();err!=nil{t.Fatal(err)}
 current,err:=u.Get(recreated.ID);if err!=nil{t.Fatal(err)}
 if current.TrafficUsedBytes!=0{t.Fatalf("legacy traffic predating account creation was attributed: %+v",current)}
}
