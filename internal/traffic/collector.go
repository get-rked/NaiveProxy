package traffic

import (
 "bufio"
 "database/sql"
 "encoding/hex"
 "encoding/json"
 "fmt"
 "io"
 "math"
 "os"
 "strings"
 "time"
)

type Event struct {
 ID string `json:"id"`
 UserID string `json:"user_id,omitempty"`
 Username string `json:"username"`
 UploadBytes int64 `json:"upload_bytes"`
 DownloadBytes int64 `json:"download_bytes"`
 Timestamp string `json:"timestamp"`
}
type Collector struct { db *sql.DB; path string }

func New(db *sql.DB,path string)(*Collector,error) {
 if db==nil||path=="" { return nil,fmt.Errorf("traffic collector: database и log path обязательны") }
 return &Collector{db:db,path:path},nil
}
func(c *Collector)Path()string{return c.path}

func(c *Collector)ProcessAvailable()(bool,error) {
 f,err:=os.Open(c.path);if os.IsNotExist(err){return false,nil};if err!=nil{return false,err};defer f.Close()
 info,err:=f.Stat();if err!=nil{return false,err}
 var offset int64
 err=c.db.QueryRow("SELECT offset_bytes FROM traffic_state WHERE id=1").Scan(&offset)
 if err==sql.ErrNoRows { _,err=c.db.Exec("INSERT OR IGNORE INTO traffic_state(id,offset_bytes) VALUES(1,0)");if err!=nil{return false,err};offset=0
 } else if err!=nil{return false,err}
 if info.Size()<offset { offset=0;if _,err=c.db.Exec("UPDATE traffic_state SET offset_bytes=0 WHERE id=1");err!=nil{return false,err} }
 if _,err=f.Seek(offset,io.SeekStart);err!=nil{return false,err}
 reader:=bufio.NewReaderSize(f,64*1024);changed:=false
 for {
  line,readErr:=reader.ReadString('\n');if readErr==io.EOF{break};if readErr!=nil{return changed,readErr}
  nextOffset:=offset+int64(len(line));trimmed:=strings.TrimSpace(line)
  if trimmed=="" { if _,err=c.db.Exec("UPDATE traffic_state SET offset_bytes=? WHERE id=1",nextOffset);err!=nil{return changed,err};offset=nextOffset;continue }
  var event Event
  if err:=json.Unmarshal([]byte(trimmed),&event);err!=nil{return changed,fmt.Errorf("traffic log offset %d: invalid JSON: %w",offset,err)}
  if err:=validateEvent(event);err!=nil{return changed,fmt.Errorf("traffic log offset %d: %w",offset,err)}
  total:=event.UploadBytes+event.DownloadBytes
  tx,err:=c.db.Begin();if err!=nil{return changed,err}
  result,err:=tx.Exec("INSERT OR IGNORE INTO traffic_events(event_id,user_id,username,upload_bytes,download_bytes,created_at) VALUES(?,?,?,?,?,?)",event.ID,event.UserID,event.Username,event.UploadBytes,event.DownloadBytes,event.Timestamp)
  if err!=nil{_ = tx.Rollback();return changed,err}
  inserted,err:=result.RowsAffected();if err!=nil{_ = tx.Rollback();return changed,err}
  if inserted>0 {
   var usage sql.Result
   if event.UserID!="" { usage,err=tx.Exec("UPDATE users SET traffic_used_bytes=traffic_used_bytes+?,updated_at=? WHERE id=?",total,time.Now().UTC().Format(time.RFC3339Nano),event.UserID)
   } else { usage,err=tx.Exec("UPDATE users SET traffic_used_bytes=traffic_used_bytes+?,updated_at=? WHERE username=? AND created_at<=?",total,time.Now().UTC().Format(time.RFC3339Nano),event.Username,event.Timestamp) }
   if err!=nil{_ = tx.Rollback();return changed,err}
   n,err:=usage.RowsAffected();if err!=nil{_ = tx.Rollback();return changed,err}
   if n>0 {
    var disabled sql.Result
    if event.UserID!="" { disabled,err=tx.Exec("UPDATE users SET status='disabled',updated_at=? WHERE id=? AND traffic_limit_bytes>0 AND traffic_used_bytes>=traffic_limit_bytes AND status='active'",time.Now().UTC().Format(time.RFC3339Nano),event.UserID)
    } else { disabled,err=tx.Exec("UPDATE users SET status='disabled',updated_at=? WHERE username=? AND traffic_limit_bytes>0 AND traffic_used_bytes>=traffic_limit_bytes AND status='active'",time.Now().UTC().Format(time.RFC3339Nano),event.Username) }
    if err!=nil{_ = tx.Rollback();return changed,err}
    disabledCount,err:=disabled.RowsAffected();if err!=nil{_ = tx.Rollback();return changed,err};if disabledCount>0{changed=true}
   }
  }
  if _,err=tx.Exec("UPDATE traffic_state SET offset_bytes=? WHERE id=1",nextOffset);err!=nil{_ = tx.Rollback();return changed,err}
  if err=tx.Commit();err!=nil{return changed,err}
  offset=nextOffset
 }
 return changed,nil
}

func validateEvent(e Event)error {
 raw,err:=hex.DecodeString(e.ID);if err!=nil||len(raw)!=16{return fmt.Errorf("invalid event id")}
 if strings.TrimSpace(e.Username)==""||len(e.Username)>64{return fmt.Errorf("invalid username")}
 if e.UserID!="" { userID,err:=hex.DecodeString(e.UserID);if err!=nil||len(userID)!=16{return fmt.Errorf("invalid user id")} }
 if e.UploadBytes<0||e.DownloadBytes<0||e.UploadBytes>math.MaxInt64-e.DownloadBytes{return fmt.Errorf("invalid byte counters")}
 if _,err:=time.Parse(time.RFC3339Nano,e.Timestamp);err!=nil{return fmt.Errorf("invalid timestamp")}
 return nil
}
