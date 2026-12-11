package main

import (
 "context"
 "database/sql"
 "errors"
 "fmt"
 "log"
 "net/http"
 "os"
 "time"
)

// Statistics options live in SQLite, independent of the authentication
// record and configuration rollback. Existing installations are opt-in too.
type statisticsSettings struct {
 Enabled bool `json:"enabled"`
 RetentionDays int `json:"retention_days"`
}
type statisticsStatus struct {
 statisticsSettings
 DatabaseBytes int64 `json:"database_bytes"`
 ReclaimWarning string `json:"reclaim_warning,omitempty"`
}
type statisticsQuerier interface {
 QueryRowContext(context.Context,string,...any)*sql.Row
}
func readStatisticsSettings(ctx context.Context,q statisticsQuerier)(statisticsSettings,error){
 var cfg statisticsSettings
 err:=q.QueryRowContext(ctx,"SELECT enabled,retention_days FROM statistics_settings WHERE id=1").Scan(&cfg.Enabled,&cfg.RetentionDays)
 return cfg,err
}
func pruneStatistics(ctx context.Context,tx *sql.Tx,now int64,days int)error{
 cutoff:=now-int64(days)*86400
 for _,q:=range []string{"DELETE FROM metrics WHERE bucket<?","DELETE FROM traffic WHERE bucket<?"}{
  if _,err:=tx.ExecContext(ctx,q,cutoff);err!=nil{return err}
 }
 return nil
}
func(h *historyStore) configureStatistics(ctx context.Context,cfg statisticsSettings)error{
 if cfg.RetentionDays<1||cfg.RetentionDays>90{return errors.New("retention must be between 1 and 90 days")}
 h.maintenanceMu.Lock();defer h.maintenanceMu.Unlock()
 tx,err:=h.db.BeginTx(ctx,nil);if err!=nil{return err};defer tx.Rollback()
 old,err:=readStatisticsSettings(ctx,tx);if err!=nil{return err}
 if _,err=tx.ExecContext(ctx,"UPDATE statistics_settings SET enabled=?,retention_days=? WHERE id=1",cfg.Enabled,cfg.RetentionDays);err!=nil{return err}
 // Never attribute traffic from a disabled interval to a new sample.
 if !cfg.Enabled||old.Enabled!=cfg.Enabled{
  if _,err=tx.ExecContext(ctx,"DELETE FROM baseline");err!=nil{return err}
 }
 if err=pruneStatistics(ctx,tx,time.Now().UTC().Unix(),cfg.RetentionDays);err!=nil{return err}
 return tx.Commit()
}
func(h *historyStore) clearStatistics(ctx context.Context)error{
 h.maintenanceMu.Lock();defer h.maintenanceMu.Unlock()
 tx,err:=h.db.BeginTx(ctx,nil);if err!=nil{return err};defer tx.Rollback()
 for _,q:=range []string{"DELETE FROM metrics","DELETE FROM traffic","DELETE FROM baseline"}{
  if _,err=tx.ExecContext(ctx,q);err!=nil{return err}
 }
 return tx.Commit()
}
func(h *historyStore) compactStatistics(ctx context.Context,force bool)error{
 h.maintenanceMu.Lock();defer h.maintenanceMu.Unlock()
 var free,pages,pageSize int64
 if err:=h.db.QueryRowContext(ctx,"PRAGMA freelist_count").Scan(&free);err!=nil{return err}
 if err:=h.db.QueryRowContext(ctx,"PRAGMA page_count").Scan(&pages);err!=nil{return err}
 if err:=h.db.QueryRowContext(ctx,"PRAGMA page_size").Scan(&pageSize);err!=nil{return err}
 // Don't rebuild the database every minute. SQLite reuses free pages.
 // Periodically reclaim substantial unused space; manual cleanup is immediate.
 if free>0&&(force||free*pageSize>=1024*1024||(free>=16&&free*4>=pages)){
  if _,err:=h.db.ExecContext(ctx,"VACUUM");err!=nil{return err}
 }
 var busy,frames,checkpointed int
 if err:=h.db.QueryRowContext(ctx,"PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy,&frames,&checkpointed);err!=nil{return err}
 if busy!=0{return errors.New("database checkpoint is busy")}
 return nil
}
func(h *historyStore) statisticsStatus(ctx context.Context)(statisticsStatus,error){
 cfg,err:=readStatisticsSettings(ctx,h.db);if err!=nil{return statisticsStatus{},err}
 status:=statisticsStatus{statisticsSettings:cfg}
 // Include sidecars: the visible total is the shared database, not just
 // the statistics tables. The event journal and notifications also use it.
 for _,suffix:=range []string{"","-wal","-shm"}{
  st,err:=os.Lstat(h.path+suffix)
  if os.IsNotExist(err)&&suffix!=""{continue}
  if err!=nil{return status,err}
  if !st.Mode().IsRegular(){return status,fmt.Errorf("unsafe database file")}
  status.DatabaseBytes+=st.Size()
 }
 return status,nil
}
func(s *server) statisticsSettingsAPI(w http.ResponseWriter,r *http.Request){
 if s.history==nil{http.Error(w,"Хранилище недоступно.",503);return}
 status,err:=s.history.statisticsStatus(r.Context());if err!=nil{log.Printf("statistics status: %v",err);http.Error(w,"Не удалось получить настройки статистики.",503);return}
 writeJSON(w,200,status)
}
func(s *server) updateStatisticsSettings(w http.ResponseWriter,r *http.Request){
 if s.history==nil{http.Error(w,"Хранилище недоступно.",503);return}
 var input struct{Enabled *bool `json:"enabled"`;RetentionDays *int `json:"retention_days"`}
 if !strictSecurityJSON(w,r,&input){return}
 if input.Enabled==nil||input.RetentionDays==nil||*input.RetentionDays<1||*input.RetentionDays>90{http.Error(w,"Укажите состояние сбора и целое число дней от 1 до 90.",400);return}
 cfg:=statisticsSettings{Enabled:*input.Enabled,RetentionDays:*input.RetentionDays}
 if err:=s.history.configureStatistics(r.Context(),cfg);err!=nil{log.Printf("statistics settings: %v",err);http.Error(w,"Не удалось сохранить настройки статистики.",503);return}
 // Expired rows are removed in the same transaction as the new settings.
 // Reclaim unused disk space on the next maintenance pass.
 s.statisticsSettingsAPI(w,r)
}
func(s *server) clearStatisticsAPI(w http.ResponseWriter,r *http.Request){
 if s.history==nil{http.Error(w,"Хранилище недоступно.",503);return}
 var input struct{Confirm bool `json:"confirm"`}
 if !strictSecurityJSON(w,r,&input){return}
 if !input.Confirm{http.Error(w,"Подтвердите удаление истории.",400);return}
 if err:=s.history.clearStatistics(r.Context());err!=nil{log.Printf("statistics clear: %v",err);http.Error(w,"Не удалось очистить статистику.",503);return}
 ctx,cancel:=context.WithTimeout(r.Context(),35*time.Second)
 err:=s.history.compactStatistics(ctx,true);cancel()
 status,readErr:=s.history.statisticsStatus(r.Context())
 if readErr!=nil{log.Printf("statistics status after clear: %v",readErr);http.Error(w,"История удалена, но размер базы недоступен. Обновите страницу.",503);return}
 if err!=nil{log.Printf("statistics compact: %v",err);status.ReclaimWarning="История удалена. Освобождение места будет повторено при автоматическом обслуживании базы."}
 writeJSON(w,200,status)
}
