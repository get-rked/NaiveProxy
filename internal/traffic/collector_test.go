package traffic
import("database/sql";"encoding/json";"os";"path/filepath";"testing";"time";_ "github.com/mattn/go-sqlite3";"github.com/get-rked/NaiveProxy/internal/database";"github.com/get-rked/NaiveProxy/internal/secretstore";"github.com/get-rked/NaiveProxy/internal/users")
func setup(t *testing.T,limit int64)(*Collector,*users.Service,string){t.Helper();dir:=t.TempDir();db,e:=sql.Open("sqlite3","file:"+t.Name()+"?mode=memory&cache=shared");if e!=nil{t.Fatal(e)};db.SetMaxOpenConns(1);t.Cleanup(func(){db.Close()});if e:=database.Migrate(db);e!=nil{t.Fatal(e)};secret,e:=secretstore.Open(filepath.Join(dir,"master.key"));if e!=nil{t.Fatal(e)};us:=users.New(db,secret);if _,e:=us.Create("alice","correct-horse-battery","",limit);e!=nil{t.Fatal(e)};path:=filepath.Join(dir,"traffic","events.jsonl");c,e:=New(db,path);if e!=nil{t.Fatal(e)};return c,us,path}
func writeEvent(t *testing.T,path,id string,up,down int64,newline bool){writeEventWithUserID(t,path,id,"",up,down,newline)}
func writeEventWithUserID(t *testing.T,path,id,userID string,up,down int64,newline bool){t.Helper();event:=Event{ID:id,UserID:userID,Username:"alice",UploadBytes:up,DownloadBytes:down,Timestamp:time.Now().UTC().Format(time.RFC3339Nano)};b,e:=json.Marshal(event);if e!=nil{t.Fatal(e)};if newline{b=append(b,'\n')};if e:=os.MkdirAll(filepath.Dir(path),0700);e!=nil{t.Fatal(e)};f,e:=os.OpenFile(path,os.O_CREATE|os.O_APPEND|os.O_WRONLY,0600);if e!=nil{t.Fatal(e)};if _,e=f.Write(b);e!=nil{t.Fatal(e)};if e=f.Close();e!=nil{t.Fatal(e)}}
func TestProcessEventsAndDisableAtLimit(t *testing.T){c,u,path:=setup(t,1000);writeEvent(t,path,"00000000000000000000000000000001",200,300,true);writeEvent(t,path,"00000000000000000000000000000002",300,300,true);changed,e:=c.ProcessAvailable();if e!=nil||!changed{t.Fatalf("changed=%v err=%v",changed,e)};list,e:=u.List();if e!=nil{t.Fatal(e)};if list[0].TrafficUsedBytes!=1100||list[0].Status!="disabled"{t.Fatalf("%+v",list[0])};changed,e=c.ProcessAvailable();if e!=nil||changed{t.Fatalf("duplicate replay changed=%v err=%v",changed,e)};list,e=u.List();if e!=nil||list[0].TrafficUsedBytes!=1100{t.Fatalf("%+v %v",list,e)}}
func TestPartialLineIsNotConsumedUntilComplete(t *testing.T){c,u,path:=setup(t,0);writeEvent(t,path,"00000000000000000000000000000003",10,20,false);changed,e:=c.ProcessAvailable();if e!=nil||changed{t.Fatalf("partial line: %v %v",changed,e)};f,e:=os.OpenFile(path,os.O_APPEND|os.O_WRONLY,0600);if e!=nil{t.Fatal(e)};if _,e=f.Write([]byte("\n"));e!=nil{t.Fatal(e)};f.Close();changed,e=c.ProcessAvailable();if e!=nil||changed{t.Fatalf("usage-only event should not require Caddy reload: %v %v",changed,e)};list,e:=u.List();if e!=nil||list[0].TrafficUsedBytes!=30{t.Fatalf("%+v %v",list,e)}}
func TestMalformedEventDoesNotAdvanceOffset(t *testing.T){c,_,path:=setup(t,0);if e:=os.MkdirAll(filepath.Dir(path),0700);e!=nil{t.Fatal(e)};if e:=os.WriteFile(path,[]byte("{bad}\n"),0600);e!=nil{t.Fatal(e)};if _,e:=c.ProcessAvailable();e==nil{t.Fatal("invalid event accepted")}}

func TestOldUserTrafficDoesNotTransferToRecreatedUsername(t *testing.T) {
 c,u,path:=setup(t,1000)
 before,err:=u.List();if err!=nil{t.Fatal(err)}
 oldID:=before[0].ID
 if err:=u.Delete(oldID);err!=nil{t.Fatal(err)}
 recreated,err:=u.Create("alice","another-correct-password","",1000);if err!=nil{t.Fatal(err)}
 if recreated.ID==oldID{t.Fatal("recreated user reused old ID")}
 writeEventWithUserID(t,path,"00000000000000000000000000000011",oldID,700,300,true)
 if _,err:=c.ProcessAvailable();err!=nil{t.Fatal(err)}
 after,err:=u.List();if err!=nil{t.Fatal(err)}
 if len(after)!=1||after[0].TrafficUsedBytes!=0{t.Fatalf("old traffic was attributed to recreated account: %+v",after)}
}

func TestLegacyTrafficEventBeforeAccountCreationIsIgnored(t *testing.T) {
 c,u,path:=setup(t,1000)
 event:=Event{ID:"00000000000000000000000000000012",Username:"alice",UploadBytes:100,DownloadBytes:200,Timestamp:time.Now().UTC().Add(-time.Hour).Format(time.RFC3339Nano)}
 raw,err:=json.Marshal(event);if err!=nil{t.Fatal(err)}
 if err:=os.MkdirAll(filepath.Dir(path),0700);err!=nil{t.Fatal(err)}
 if err:=os.WriteFile(path,append(raw,'\n'),0600);err!=nil{t.Fatal(err)}
 if _,err:=c.ProcessAvailable();err!=nil{t.Fatal(err)}
 list,err:=u.List();if err!=nil{t.Fatal(err)}
 if list[0].TrafficUsedBytes!=0{t.Fatalf("legacy traffic predating account creation was attributed: %+v",list[0])}
}
