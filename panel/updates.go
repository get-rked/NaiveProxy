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
 "sync"
 "time"
)
var updateSHA=regexp.MustCompile("^[a-f0-9]{40}$")
type releaseInfo struct{Commit string `json:"commit"`;Branch string `json:"branch"`;Caddy string `json:"caddy"`;Forwardproxy string `json:"forwardproxy"`}
type updateInfo struct{TargetBranch string `json:"target_branch"`;Installed releaseInfo `json:"installed"`;Latest string `json:"latest"`;Available bool `json:"available"`;Relation string `json:"relation"`;CheckedAt time.Time `json:"checked_at"`;Error string `json:"error,omitempty"`}
type updateState struct{mu sync.Mutex;value updateInfo;checking bool}
func(s *server) installedRelease()releaseInfo{
 var info releaseInfo
 raw,err:=os.ReadFile(filepath.Join(filepath.Dir(s.statusFile),"release.json"));if err==nil&&len(raw)<4096{_=json.Unmarshal(raw,&info)}
 if !updateSHA.MatchString(info.Commit){info.Commit=""};return info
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
 s.updates.mu.Lock();if s.updates.checking{v:=s.updates.value;s.updates.mu.Unlock();return v};s.updates.checking=true;s.updates.mu.Unlock()
 v:=updateInfo{Installed:s.installedRelease(),CheckedAt:time.Now().UTC()}
 // Follow the installed release channel. Only the two supported repository
 // branches can be selected; the browser cannot supply a branch or URL.
 v.TargetBranch="main"
 if v.Installed.Branch=="refs/heads/feature/panel-architecture-migration"{v.TargetBranch="feature/panel-architecture-migration"}
 var latest struct{SHA string `json:"sha"`}
 if err:=githubJSON(ctx,"commits/"+url.PathEscape(v.TargetBranch),&latest);err!=nil||!updateSHA.MatchString(latest.SHA){v.Error="Не удалось проверить ветку обновлений"}else{
  v.Latest=latest.SHA
  if v.Installed.Commit==""{v.Relation="unknown";v.Error="Версия установки неизвестна. Обновитесь установщиком один раз."}else if v.Installed.Commit==v.Latest{v.Relation="identical"}else{
   var comp struct{Status string `json:"status"`}
   if err:=githubJSON(ctx,"compare/"+url.PathEscape(v.Installed.Commit+"..."+v.Latest),&comp);err!=nil{v.Error="Не удалось сравнить версии"}else{v.Relation=comp.Status;v.Available=comp.Status=="ahead";if !v.Available{v.Error="Ветка не является продолжением установленной версии; понижение версии запрещено."}}
  }
 }
 s.updates.mu.Lock();s.updates.value=v;s.updates.checking=false;s.updates.mu.Unlock()
 if s.history!=nil{if v.Available{_,_=s.history.db.Exec("UPDATE notices SET active=0 WHERE key LIKE 'update:%' AND key<>?","update:"+v.Latest);s.history.notice("update:"+v.Latest,"Доступно обновление","Новая версия "+v.Latest[:8],"info")}else if v.Error==""{_,_=s.history.db.Exec("UPDATE notices SET active=0 WHERE key LIKE 'update:%'")}}
 return v
}
func(s *server) runUpdateChecks(ctx context.Context){
 ticker:=time.NewTicker(6*time.Hour);defer ticker.Stop()
 for{s.checkUpdates(ctx);select{case <-ctx.Done():return;case <-ticker.C:}}
}
func(s *server) updatesAPI(w http.ResponseWriter,r *http.Request){
 s.updates.mu.Lock();v:=s.updates.value;s.updates.mu.Unlock();if v.Installed.Commit==""{v.Installed=s.installedRelease()}
 var job map[string]any;if err:=s.manager.call(r.Context(),"updates.status",nil,&job);err!=nil{job=map[string]any{"status":"unknown"}}
 writeJSON(w,200,map[string]any{"release":v,"job":job})
}
func(s *server)checkUpdatesAPI(w http.ResponseWriter,r *http.Request){
 var in struct{};if !strictSecurityJSON(w,r,&in){return}
 writeJSON(w,200,s.checkUpdates(r.Context()))
}
