package main

import (
 "context"
 "encoding/json"
 "errors"
 "naiveproxy-panel/internal/release"
 "net/http"
 "net/url"
 "os"
 "path/filepath"
 "regexp"
 "strings"
 "sync"
 "time"
)
var updateSHA=regexp.MustCompile("^[a-f0-9]{40}$")

type releaseInfo struct{Commit string `json:"commit"`;Branch string `json:"branch"`;Caddy string `json:"caddy"`;Forwardproxy string `json:"forwardproxy"`}
type updateInfo struct{TargetBranch string `json:"target_branch"`;Installed releaseInfo `json:"installed"`;Latest string `json:"latest"`;Available bool `json:"available"`;Relation string `json:"relation"`;CheckedAt time.Time `json:"checked_at"`;Error string `json:"error,omitempty"`}
const updateCheckMinInterval=60*time.Second
type updateState struct{
 mu sync.Mutex
 value updateInfo
 checking bool
 lastStarted time.Time
 // A test seam for deterministic checks; production uses the fixed GitHub URL.
 fetch func(context.Context,string,any)error
}
func(s *server) beginUpdateCheck(now time.Time)(updateInfo,bool){
 s.updates.mu.Lock();defer s.updates.mu.Unlock()
 if s.updates.checking||(!s.updates.lastStarted.IsZero()&&now.Sub(s.updates.lastStarted)<updateCheckMinInterval){return s.updates.value,false}
 s.updates.checking=true;s.updates.lastStarted=now
 return s.updates.value,true
}
func(s *server) requestEntryUpdateCheck(){
 if _,ok:=s.beginUpdateCheck(time.Now());!ok{return}
 // No network access on the login or page response path.
 go func(){ctx,cancel:=context.WithTimeout(context.Background(),30*time.Second);defer cancel();s.performUpdateCheck(ctx)}()
}
func(s *server) installedRelease()releaseInfo{
 var info releaseInfo
 raw,err:=os.ReadFile(filepath.Join(filepath.Dir(s.statusFile),"release.json"));if err==nil&&len(raw)<4096{_=json.Unmarshal(raw,&info)}
 if !updateSHA.MatchString(info.Commit){info.Commit=""};return info
}
func(s *server) targetUpdateBranch(installed releaseInfo)(string,error){
 path:=filepath.Join(filepath.Dir(s.statusFile),"update-source")
 st,err:=os.Lstat(path)
 if os.IsNotExist(err){
  branch:=strings.TrimPrefix(installed.Branch,"refs/heads/")
  if release.ValidBranch(branch){return branch,nil};return "main",nil
 }
 if err!=nil||!st.Mode().IsRegular()||st.Mode().Perm()!=0644||st.Size()>212{return "",errors.New("invalid update source")}
 raw,err:=os.ReadFile(path)
 ref:=strings.TrimSpace(string(raw));branch:=strings.TrimPrefix(ref,"refs/heads/")
 if err!=nil||ref==branch||!release.ValidBranch(branch){return "",errors.New("invalid update source")}
 return branch,nil
}
func(s *server) checkUpdates(ctx context.Context)updateInfo{
 if v,ok:=s.beginUpdateCheck(time.Now());!ok{return v}
 return s.performUpdateCheck(ctx)
}
func(s *server) performUpdateCheck(ctx context.Context)updateInfo{
 fetch:=s.updates.fetch;if fetch==nil{fetch=release.GitHubJSON}
 v:=updateInfo{Installed:s.installedRelease()}
 // The browser cannot supply a branch or URL; selection is made by root CLI.
 target,sourceErr:=s.targetUpdateBranch(v.Installed)
 v.TargetBranch=target
 var latest struct{SHA string `json:"sha"`}
 if sourceErr!=nil{v.Error="Некорректный источник обновлений"}else if err:=fetch(ctx,"commits/"+url.PathEscape(v.TargetBranch),&latest);err!=nil||!updateSHA.MatchString(latest.SHA){v.Error="Не удалось проверить ветку обновлений"}else{
  v.Latest=latest.SHA
  if v.Installed.Commit==""{v.Relation="unknown";v.Error="Версия установки неизвестна. Обновитесь установщиком один раз."}else if v.Installed.Commit==v.Latest{v.Relation="identical"}else{
   var comp struct{Status string `json:"status"`}
   if err:=fetch(ctx,"compare/"+url.PathEscape(v.Installed.Commit+"..."+v.Latest),&comp);err!=nil{v.Error="Не удалось сравнить версии"}else{v.Relation=comp.Status;v.Available=comp.Status=="ahead";if !v.Available{if (comp.Status=="behind"||comp.Status=="diverged")&&v.Installed.Branch!="refs/heads/"+v.TargetBranch{v.Error="Для перехода на другую ветку используйте CLI с --allow-branch-switch."}else{v.Error="Ветка не является продолжением установленной версии; понижение версии запрещено."}}}
  }
 }
 v.CheckedAt=time.Now().UTC()
 if s.history!=nil{if v.Available{_,_=s.history.db.Exec("UPDATE notices SET active=0 WHERE key LIKE 'update:%' AND key<>?","update:"+v.Latest);s.history.notice("update:"+v.Latest,"Доступно обновление","Новая версия "+v.Latest[:8],"info")}else if v.Error==""{_,_=s.history.db.Exec("UPDATE notices SET active=0 WHERE key LIKE 'update:%'")}}
 s.updates.mu.Lock();s.updates.value=v;s.updates.checking=false;s.updates.mu.Unlock()
 return v
}
func(s *server) updatesAPI(w http.ResponseWriter,r *http.Request){
 s.updates.mu.Lock();v:=s.updates.value;checking:=s.updates.checking;s.updates.mu.Unlock();if v.Installed.Commit==""{v.Installed=s.installedRelease()}
 var job map[string]any;if err:=s.manager.call(r.Context(),"updates.status",nil,&job);err!=nil{job=map[string]any{"status":"unknown"}}
 writeJSON(w,200,map[string]any{"release":v,"job":job,"checking":checking})
}
func(s *server)checkUpdatesAPI(w http.ResponseWriter,r *http.Request){
 var in struct{};if !strictSecurityJSON(w,r,&in){return}
 writeJSON(w,200,s.checkUpdates(r.Context()))
}

func (a *authManager) reauthenticate(r *http.Request,password,code string)bool{
 id,_,ok:=a.session(r)
 if !ok||!a.allowLogin(clientIP(r))||!a.acquireHashSlot(){return false}
 defer a.releaseHashSlot()
 a.mu.Lock()
 record:=a.file
 a.mu.Unlock()
 if !passwordMatchesRecord(record,password){return false}
 a.mu.Lock()
 defer a.mu.Unlock()
 session,ok:=a.sessions[id]
 if !ok||session.Role!=""||session.Expires.Before(time.Now())||a.file!=record{return false}
 if record.TOTPSecret!=""{
  step,ok:=verifyTOTP(record.TOTPSecret,code,time.Now(),record.TOTPLastStep)
  if !ok{return false}
  record.TOTPLastStep=step
  if writeAuthFile(a.path,record)!=nil{return false}
  a.file=record
 }
 return true
}

func (s *server) installUpdate(w http.ResponseWriter,r *http.Request){
 w.Header().Set("Cache-Control","no-store")
 var in struct{Commit,Password,Code string}
 if !strictSecurityJSON(w,r,&in){return}
 s.updates.mu.Lock()
 v,busy:=s.updates.value,s.updates.checking
 s.updates.mu.Unlock()
 age:=time.Since(v.CheckedAt)
 if busy||age<0||age>10*time.Minute||v.Error!=""||!v.Available||v.Relation!="ahead"||v.Latest!=in.Commit||!updateSHA.MatchString(in.Commit)||v.Installed.Branch!="refs/heads/"+v.TargetBranch||v.Installed.Commit!=s.installedRelease().Commit{
  http.Error(w,"Повторите проверку версии. Сменить ветку можно только через CLI.",409);return
 }
 if !s.auth.reauthenticate(r,in.Password,in.Code){http.Error(w,"Проверьте пароль и новый код TOTP",422);return}
 var accepted bool
 if err:=s.manager.call(r.Context(),"maintenance.install",map[string]string{"current":v.Installed.Commit,"commit":in.Commit},&accepted);err!=nil||!accepted{
  http.Error(w,"Запуск не подтверждён. Проверьте состояние операции перед повтором.",503);return
 }
 s.updates.mu.Lock()
 s.updates.value.Available=false
 s.updates.mu.Unlock()
 writeJSON(w,202,map[string]string{"status":"accepted","commit":in.Commit})
}
