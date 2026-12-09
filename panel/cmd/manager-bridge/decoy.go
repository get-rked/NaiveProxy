package main

import (
 "bytes"
 "context"
 "crypto/rand"
 "encoding/hex"
 "encoding/json"
 "errors"
 "io"
 "net/url"
 "os"
 "os/exec"
 "path/filepath"
 "regexp"
 "strings"
 "syscall"
 "time"
)

type decoyConfig struct {
 Mode string `json:"mode"`
 Title string `json:"title"`
 Upstream string `json:"upstream"`
 Redirect string `json:"redirect"`
}
var decoyTitlePattern=regexp.MustCompile(`^[^\r\n]{1,80}$`)
func validDecoyTarget(raw string)bool{
 u,err:=url.ParseRequestURI(raw);if err!=nil||u.Scheme!="https"||u.Hostname()==""||u.User!=nil||u.Fragment!=""{return false}
 if u.Port()!="" {for _,c:=range u.Port(){if c<'0'||c>'9'{return false}}}
 return true
}
func validateDecoyConfig(c decoyConfig)bool{
 if c.Mode!="static"&&c.Mode!="reverse_proxy"&&c.Mode!="redirect"&&c.Mode!="respond"{return false}
 if c.Title==""{c.Title="Welcome"}
 if !decoyTitlePattern.MatchString(c.Title){return false}
 if c.Mode=="reverse_proxy"&&!validDecoyTarget(c.Upstream){return false}
 if c.Mode=="redirect"&&!validDecoyTarget(c.Redirect){return false}
 if c.Mode!="reverse_proxy"&&c.Upstream!=""{return false}
 if c.Mode!="redirect"&&c.Redirect!=""{return false}
 return true
}
func (b bridge) readDecoyConfig()(decoyConfig,error){
 var result decoyConfig
 path:=filepath.Join(b.installRoot,"config","settings.json")
 fd,err:=syscall.Open(path,syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW,0);if err!=nil{return result,err}
 f:=os.NewFile(uintptr(fd),path);if f==nil{_ = syscall.Close(fd);return result,errors.New("settings could not be opened")}
 defer f.Close()
 st,err:=f.Stat();if err!=nil{return result,err};if !st.Mode().IsRegular()||st.Mode().Perm()!=0600{return result,errors.New("unsafe settings file")}
 if os.Geteuid()==0{owner,ok:=st.Sys().(*syscall.Stat_t);if !ok||owner.Uid!=0{return result,errors.New("settings must be root-owned")}}
 var doc struct{Decoy decoyConfig `json:"decoy"`}
 d:=json.NewDecoder(io.LimitReader(f,1<<20));d.DisallowUnknownFields()
 if err=d.Decode(&doc);err!=nil{return result,err}
 if err=d.Decode(new(any));err!=io.EOF{return result,errors.New("settings contain trailing data")}
 result=doc.Decoy;if result.Title==""{result.Title="Welcome"}
 if !validateDecoyConfig(result){return decoyConfig{},errors.New("invalid decoy configuration")}
 return result,nil
}
func (b bridge) startDecoyChange(req request)response{
 if b.managerCommand==""||b.operations==nil{return response{Error:"decoy management is unavailable"}}
 var payload decoyConfig
 d:=json.NewDecoder(bytes.NewReader(req.Payload));d.DisallowUnknownFields()
 if d.Decode(&payload)!=nil||d.Decode(new(any))!=io.EOF||!validateDecoyConfig(payload){return response{Error:"invalid decoy configuration"}}
 if err:=validateManagerCommand(b.managerCommand);err!=nil{return response{Error:"decoy management is unavailable"}}
 encoded,err:=json.Marshal(req);if err!=nil||len(encoded)>maxMessageSize{return response{Error:"invalid decoy configuration"}}
 var token [32]byte;if _,err=rand.Read(token[:]);err!=nil{return response{Error:"decoy management is unavailable"}}
 id:=hex.EncodeToString(token[:]);now:=time.Now()
 b.operations.mu.Lock()
 if b.operations.active{b.operations.mu.Unlock();return response{Error:"another manager change is already running"}}
 for key,job:=range b.operations.jobs{if now.Sub(job.Created)>10*time.Minute&&job.Status!="accepted"&&job.Status!="running"{delete(b.operations.jobs,key)}}
 if len(b.operations.jobs)>=128{b.operations.mu.Unlock();return response{Error:"operation history is full"}}
 b.operations.active=true;b.operations.jobs[id]=operationRecord{ID:id,Status:"accepted",Created:now};b.operations.mu.Unlock()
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
 command.WaitDelay=90*time.Second;command.Stdin=bytes.NewReader(encoded);command.Stderr=os.Stderr
 output,err:=command.Output();succeeded:=err==nil&&ctx.Err()==nil
 if succeeded{var result struct{OK bool `json:"ok"`};d:=json.NewDecoder(bytes.NewReader(output));succeeded=d.Decode(&result)==nil&&d.Decode(new(any))==io.EOF&&result.OK}
 if succeeded{b.updateOperation(id,"succeeded")}else{b.updateOperationFailure(id,"decoy configuration change failed; inspect the manager bridge journal")}
}
