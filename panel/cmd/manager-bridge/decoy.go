package main

import (
 "bytes"
 "context"
 "crypto/rand"
 "encoding/hex"
 "encoding/json"
 "errors"
 "io"
 "os"
 "os/exec"
 "path/filepath"
 "strings"
 "syscall"
 "time"
 "unicode/utf8"
)

type decoyConfig struct {
 Domains []string `json:"domains"`
 Sites map[string]string `json:"sites"`
}
type decoyUpdatePayload struct {
 Domain string `json:"domain"`
 HTML string `json:"html"`
}
const decoyHTMLLimit = 2 * 1024 * 1024

func validDecoyHTML(value string) bool {
 return len(value)>0 && len(value)<=decoyHTMLLimit && utf8.ValidString(value) && !strings.ContainsRune(value,0)
}
func (b bridge) readDecoyConfig()(decoyConfig,error){
 result:=decoyConfig{Domains:[]string{},Sites:map[string]string{}}
 path:=filepath.Join(b.installRoot,"config","settings.json")
 fd,err:=syscall.Open(path,syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW,0);if err!=nil{return result,err}
 f:=os.NewFile(uintptr(fd),path);if f==nil{_ = syscall.Close(fd);return result,errors.New("settings could not be opened")}
 defer f.Close()
 st,err:=f.Stat();if err!=nil{return result,err};if !st.Mode().IsRegular()||st.Mode().Perm()!=0600{return result,errors.New("unsafe settings file")}
 if os.Geteuid()==0{owner,ok:=st.Sys().(*syscall.Stat_t);if !ok||owner.Uid!=0{return result,errors.New("settings must be root-owned")}}
 var doc struct{
  Server struct{Domain string `json:"domain"`} `json:"server"`
  Privacy struct{ProbeSecret string `json:"probe_secret"`} `json:"privacy"`
 }
 d:=json.NewDecoder(io.LimitReader(f,1<<20));if err=d.Decode(&doc);err!=nil{return result,err};if d.Decode(new(any))!=io.EOF{return result,errors.New("settings contain trailing data")}
 for _,domain:=range []string{doc.Server.Domain,doc.Privacy.ProbeSecret}{
  domain=strings.ToLower(strings.TrimSuffix(domain,"."));if domain==""{continue};if !validConnectionDomain(domain){return result,errors.New("invalid configured decoy domain")}
  result.Domains=append(result.Domains,domain)
  site:=filepath.Join(b.installRoot,"config","decoys",domain,"index.html")
  fd,openErr:=syscall.Open(site,syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW,0);if openErr==nil{
   file:=os.NewFile(uintptr(fd),site);info,statErr:=file.Stat()
   if statErr!=nil||!info.Mode().IsRegular()||info.Size()>decoyHTMLLimit||info.Mode().Perm()!=0640{file.Close();return decoyConfig{},errors.New("unsafe decoy HTML file")}
   if os.Geteuid()==0{owner,ok:=info.Sys().(*syscall.Stat_t);if !ok||owner.Uid!=0{file.Close();return decoyConfig{},errors.New("decoy HTML must be root-owned")}}
   content,readErr:=io.ReadAll(io.LimitReader(file,decoyHTMLLimit+1));file.Close();if readErr!=nil||!validDecoyHTML(string(content)){return decoyConfig{},errors.New("invalid decoy HTML file")}
   result.Sites[domain]=string(content)
  }else if !errors.Is(openErr,os.ErrNotExist){return decoyConfig{},openErr}
 }
 return result,nil
}
func (b bridge) startDecoyChange(req request)response{
 if b.managerCommand==""||b.operations==nil{return response{Error:"decoy management is unavailable"}}
 var payload decoyUpdatePayload
 d:=json.NewDecoder(bytes.NewReader(req.Payload));d.DisallowUnknownFields()
 if d.Decode(&payload)!=nil||d.Decode(new(any))!=io.EOF||!validConnectionDomain(payload.Domain)||!validDecoyHTML(payload.HTML){return response{Error:"invalid decoy configuration"}}
 payload.Domain=strings.ToLower(strings.TrimSuffix(payload.Domain,"."))
 if err:=validateManagerCommand(b.managerCommand);err!=nil{return response{Error:"decoy management is unavailable"}}
 cfg,err:=b.readDecoyConfig();if err!=nil{return response{Error:"decoy configuration is unavailable"}}
 configured:=false;for _,domain:=range cfg.Domains{if domain==payload.Domain{configured=true;break}}
 if !configured{return response{Error:"domain is not configured"}}
 encoded,err:=json.Marshal(request{Operation:req.Operation,Payload:req.Payload});if err!=nil||len(encoded)>maxDecoyMessageSize{return response{Error:"invalid decoy configuration"}}
 var token [32]byte;if _,err=rand.Read(token[:]);err!=nil{return response{Error:"decoy management is unavailable"}}
 id:=hex.EncodeToString(token[:]);now:=time.Now()
 b.operations.mu.Lock()
 if b.operations.active{b.operations.mu.Unlock();return response{Error:"another manager change is already running"}}
 for key,job:=range b.operations.jobs{if now.Sub(job.Created)>10*time.Minute&&job.Status!="accepted"&&job.Status!="running"{delete(b.operations.jobs,key)}}
 b.operations.makeRoom()
 if len(b.operations.jobs)>=128{b.operations.mu.Unlock();return response{Error:"operation history is full"}}
 b.operations.active=true;b.operations.jobs[id]=operationRecord{Operation:"decoy.update",ID:id,Status:"accepted",Created:now};b.operations.mu.Unlock()
 go b.runDecoyChange(id,encoded)
 return response{OK:true,Data:map[string]string{"operation_id":id,"status":"accepted"}}
}
func (b bridge) runDecoyChange(id string,encoded []byte){
 if b.startDelay>0{time.Sleep(b.startDelay)}
 b.updateOperation(id,"running")
 timeout:=b.commandTimeout;if timeout<=0{timeout=managerCommandTimeout}
 ctx,cancel:=context.WithTimeout(context.Background(),timeout);defer cancel()
 command:=exec.CommandContext(ctx,b.managerCommand,"--internal-panel-decoy-change")
 command.SysProcAttr=&syscall.SysProcAttr{Setpgid:true}
 command.Cancel=func()error{if command.Process==nil{return os.ErrProcessDone};err:=syscall.Kill(-command.Process.Pid,syscall.SIGTERM);if errors.Is(err,syscall.ESRCH){return os.ErrProcessDone};return err}
 command.WaitDelay=90*time.Second;command.Stdin=bytes.NewReader(encoded);command.Stderr=b.progressWriter(id)
 output,err:=command.Output();succeeded:=err==nil&&ctx.Err()==nil
 if succeeded{var result struct{OK bool `json:"ok"`};d:=json.NewDecoder(bytes.NewReader(output));succeeded=d.Decode(&result)==nil&&d.Decode(new(any))==io.EOF&&result.OK}
 if succeeded{b.updateOperation(id,"succeeded");return}
 reason:="Не удалось применить HTML-заглушку. Проверьте журнал manager bridge."
 if ctx.Err()!=nil{reason="Истекло время применения HTML-заглушки."}else{var exitErr *exec.ExitError;if errors.As(err,&exitErr){switch exitErr.ExitCode(){case 41:reason="Не пройдена проверка целостности конфигурации Decoy/Caddy.";case 42:reason="Не удалось подготовить конфигурацию Caddy для Decoy.";case 43:reason="Не удалось сохранить HTML или создать резервную копию.";case 44:reason="Не удалось применить конфигурацию Caddy.";case 45:reason="Caddy не вернул новый HTML по HTTPS. Изменение отменено или требуется восстановление.";case 46:reason="Не удалось обновить manifest после публикации."}}}
 b.updateOperationFailure(id,reason)
}
