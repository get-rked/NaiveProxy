package main

import (
 "context"
 "encoding/json"
 "errors"
 "io"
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
var updateBranch=regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9._/-]{0,199}$")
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
func validUpdateBranch(branch string)bool{
 if !updateBranch.MatchString(branch)||strings.Contains(branch,"..")||strings.HasSuffix(branch,"."){return false}
 for _,part:=range strings.Split(branch,"/"){if part==""||strings.HasPrefix(part,".")||strings.HasSuffix(part,".lock"){return false}}
 return true
}
func(s *server) targetUpdateBranch(installed releaseInfo)(string,error){
 path:=filepath.Join(filepath.Dir(s.statusFile),"update-source")
 st,err:=os.Lstat(path)
 if os.IsNotExist(err){
  branch:=strings.TrimPrefix(installed.Branch,"refs/heads/")
  if validUpdateBranch(branch){return branch,nil};return "main",nil
 }
 if err!=nil||!st.Mode().IsRegular()||st.Mode().Perm()!=0644||st.Size()>212{return "",errors.New("invalid update source")}
 raw,err:=os.ReadFile(path)
 ref:=strings.TrimSpace(string(raw));branch:=strings.TrimPrefix(ref,"refs/heads/")
 if err!=nil||ref==branch||!validUpdateBranch(branch){return "",errors.New("invalid update source")}
 return branch,nil
}
func githubJSON(ctx context.Context,path string,out any)error{
 req,err:=http.NewRequestWithContext(ctx,"GET","https://api.github.com/repos/get-rked/NaiveProxy/"+path,nil);if err!=nil{return err}
 req.Header.Set("Accept","application/vnd.github+json");req.Header.Set("User-Agent","NaiveProxy-Manager")
 client:=http.Client{Timeout:12*time.Second,CheckRedirect:func(r *http.Request,via []*http.Request)error{if r.URL.Scheme!="https"||r.URL.Host!="api.github.com"||len(via)>2{return errors.New("unsafe redirect")};return nil}}
 res,err:=client.Do(req);if err!=nil{return err};defer res.Body.Close()
 if res.StatusCode!=200{return errors.New("GitHub API unavailable")}
 return json.NewDecoder(io.LimitReader(res.Body,4<<20)).Decode(out)
}
func(s *server) checkUpdates(ctx context.Context)updateInfo{
 if v,ok:=s.beginUpdateCheck(time.Now());!ok{return v}
 return s.performUpdateCheck(ctx)
}
func(s *server) performUpdateCheck(ctx context.Context)updateInfo{
 fetch:=s.updates.fetch;if fetch==nil{fetch=githubJSON}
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
