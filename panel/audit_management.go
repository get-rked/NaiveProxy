package main

import (
 "context"
 "encoding/csv"
 "encoding/json"
 "errors"
 "log"
 "net/http"
 "os"
 "sort"
 "strconv"
 "strings"
 "time"

 "naiveproxy-panel/internal/auditpolicy"
)
type rootAuditInfo struct {
 Policy auditpolicy.Policy `json:"policy"`
 Bytes int64 `json:"bytes"`
 Count int `json:"count"`
}
type auditUsage struct {
 Policy auditpolicy.Policy `json:"policy"`
 PanelBytes int64 `json:"panel_bytes"`
 PanelCount int `json:"panel_count"`
 RootBytes int64 `json:"root_bytes"`
 RootCount int `json:"root_count"`
 OverLimit bool `json:"over_limit"`
}
func(h *historyStore) auditPolicy(ctx context.Context)(auditpolicy.Policy,error){
 var p auditpolicy.Policy
 err:=h.db.QueryRowContext(ctx,"SELECT retention_days,max_mib,rotation_mib FROM audit_settings WHERE id=1").Scan(&p.RetentionDays,&p.MaxMiB,&p.RotationMiB)
 if err==nil&&!p.Valid(){err=errors.New("invalid audit policy")};return p,err
}
func(h *historyStore) setAuditPolicy(ctx context.Context,p auditpolicy.Policy)error{
 if !p.Valid(){return errors.New("invalid audit policy")}
 h.auditMu.Lock();defer h.auditMu.Unlock()
 _,err:=h.db.ExecContext(ctx,"UPDATE audit_settings SET retention_days=?,max_mib=?,rotation_mib=? WHERE id=1",p.RetentionDays,p.MaxMiB,p.RotationMiB);return err
}
func(h *historyStore) auditDiskBytes()int64{
 var total int64
 for _,suffix:=range []string{"","-wal","-shm"}{if st,err:=os.Stat(h.path+suffix);err==nil{total+=st.Size()}}
 return total
}
// Called under auditMu. The DB also holds notices and legacy history: never
// remove them merely to satisfy the audit budget. Report an over-limit state.
func(h *historyStore) enforceAuditBudget(ctx context.Context)error{
 p,err:=h.auditPolicy(ctx);if err!=nil{return err}
 if h.auditDiskBytes()<=p.PanelBudget(){return nil}
 var pageSize,pages,free int64
 for{
  if err=h.db.QueryRowContext(ctx,"PRAGMA page_size").Scan(&pageSize);err!=nil{return err}
  if err=h.db.QueryRowContext(ctx,"PRAGMA page_count").Scan(&pages);err!=nil{return err}
  if err=h.db.QueryRowContext(ctx,"PRAGMA freelist_count").Scan(&free);err!=nil{return err}
  if (pages-free)*pageSize<=p.PanelBudget()-65536{break}
  // Keep the latest event (including the most recent security operation).
  res,err:=h.db.ExecContext(ctx,"DELETE FROM audit WHERE id IN (SELECT id FROM audit WHERE id<>(SELECT max(id) FROM audit) ORDER BY at,id LIMIT 512)")
  if err!=nil{return err};n,err:=res.RowsAffected();if err!=nil{return err};if n==0{break}
 }
 return h.compactEvents(ctx)
}
func(h *historyStore) appendPanelAudit(e auditEntry)error{
 h.auditMu.Lock();defer h.auditMu.Unlock()
 ctx,cancel:=context.WithTimeout(context.Background(),30*time.Second);defer cancel()
 if _,err:=h.db.ExecContext(ctx,"INSERT INTO audit(at,source,action,target,status) VALUES(?,?,?,?,?)",e.At,e.Source,e.Action,e.Target,e.Status);err!=nil{return err}
 return h.enforceAuditBudget(ctx)
}
func(s *server) syncAuditPolicy(ctx context.Context)error{
 var root rootAuditInfo
 if err:=s.manager.call(ctx,"audit.policy.get",nil,&root);err!=nil{return err}
 p,err:=s.history.auditPolicy(ctx);if err!=nil{return err};if p!=root.Policy{return s.history.setAuditPolicy(ctx,root.Policy)};return nil
}
func(s *server) writeAuditUsage(w http.ResponseWriter,r *http.Request,root rootAuditInfo){
 var n int
 if err:=s.history.db.QueryRowContext(r.Context(),"SELECT count(*) FROM audit").Scan(&n);err!=nil{http.Error(w,"audit unavailable",503);return}
 size:=s.history.auditDiskBytes()
 writeJSON(w,200,auditUsage{root.Policy,size,n,root.Bytes,root.Count,size>root.Policy.PanelBudget()||root.Bytes>root.Policy.RootBudget()})
}
func(s *server) auditPolicyAPI(w http.ResponseWriter,r *http.Request){
 if s.history==nil{http.Error(w,"audit unavailable",503);return}
 var root rootAuditInfo
 if r.Method==http.MethodPost{
  var p auditpolicy.Policy;if !strictSecurityJSON(w,r,&p){return}
  if !p.Valid(){http.Error(w,"Недопустимые ограничения журнала",400);return}
  if err:=s.manager.call(r.Context(),"audit.policy.set",p,&root);err!=nil{http.Error(w,"Не удалось применить настройки Manager Bridge",503);return}
  if err:=s.history.setAuditPolicy(r.Context(),root.Policy);err!=nil{http.Error(w,"Настройки Bridge сохранены, локальная синхронизация не завершена",503);return}
  if err:=s.history.maintainEvents(r.Context(),time.Now().Unix());err!=nil{http.Error(w,"Настройки сохранены, очистка не завершена",503);return}
  if err:=s.history.compactEvents(r.Context());err!=nil{http.Error(w,"Настройки сохранены, сжатие не завершено",503);return}
 }else if err:=s.manager.call(r.Context(),"audit.policy.get",nil,&root);err!=nil{http.Error(w,"Manager Bridge недоступен",503);return}
 if !root.Policy.Valid(){http.Error(w,"audit policy unavailable",503);return};s.writeAuditUsage(w,r,root)
}
func(s *server) auditClearAPI(w http.ResponseWriter,r *http.Request){
 if s.history==nil{http.Error(w,"audit unavailable",503);return}
 var in struct{Password string `json:"password"`};if !strictSecurityJSON(w,r,&in){return}
 if !s.auth.allowLogin(clientIP(r))||!s.auth.acquireHashSlot(){http.Error(w,"too many attempts",429);return}
 defer s.auth.releaseHashSlot()
 if !s.auth.passwordMatches(in.Password){http.Error(w,"Неверный пароль администратора",400);return}
 var root rootAuditInfo
 if err:=s.manager.call(r.Context(),"audit.clear",nil,&root);err!=nil{http.Error(w,"Не удалось очистить журнал Manager Bridge",503);return}
 // Do not delete notifications, statistics remnants, or the database itself.
 h:=s.history;h.auditMu.Lock()
 _,err:=h.db.ExecContext(r.Context(),"DELETE FROM audit")
 if err==nil{err=h.compactEvents(r.Context())};h.auditMu.Unlock()
 if err!=nil{http.Error(w,"Журнал Bridge очищен, локальная очистка не завершена",503);return}
 s.writeAuditUsage(w,r,root)
}
func auditCSVCell(s string)string{
 if strings.HasPrefix(s,"\t")||strings.HasPrefix(s,"\r")||strings.HasPrefix(s,"\n"){return "'"+s}
 v:=strings.TrimSpace(s);if v!=""&&strings.ContainsRune("=+-@",rune(v[0])){return "'"+s};return s
}
func(s *server) auditExportAPI(w http.ResponseWriter,r *http.Request){
 if s.history==nil{http.Error(w,"audit unavailable",503);return}
 format:=r.URL.Query().Get("format");if format!="json"&&format!="csv"{http.Error(w,"invalid format",400);return}
 var root struct{Events []auditEntry `json:"events"`}
 if err:=s.manager.call(r.Context(),"audit.export",nil,&root);err!=nil{http.Error(w,"Manager Bridge недоступен: экспорт не выполнен",503);return}
 rows,err:=s.history.db.QueryContext(r.Context(),"SELECT at,source,action,target,status FROM audit ORDER BY id");if err!=nil{http.Error(w,"audit unavailable",503);return};defer rows.Close()
 items:=append([]auditEntry{},root.Events...)
 for rows.Next(){var e auditEntry;if err=rows.Scan(&e.At,&e.Source,&e.Action,&e.Target,&e.Status);err!=nil{http.Error(w,"audit unavailable",503);return};items=append(items,e)}
 if rows.Err()!=nil{http.Error(w,"audit unavailable",503);return}
 sort.SliceStable(items,func(i,j int)bool{return items[i].At<items[j].At})
 w.Header().Set("Content-Disposition","attachment; filename=naiveproxy-audit."+format)
 w.Header().Set("Cache-Control","no-store")
 if format=="json"{w.Header().Set("Content-Type","application/json; charset=utf-8");if err=json.NewEncoder(w).Encode(items);err!=nil{log.Printf("audit export: %v",err)};return}
 w.Header().Set("Content-Type","text/csv; charset=utf-8");c:=csv.NewWriter(w)
 _=c.Write([]string{"at","source","action","target","status"})
 for _,e:=range items{if err=c.Write([]string{strconv.FormatInt(e.At,10),auditCSVCell(e.Source),auditCSVCell(e.Action),auditCSVCell(e.Target),auditCSVCell(e.Status)});err!=nil{break}}
 c.Flush()
}
