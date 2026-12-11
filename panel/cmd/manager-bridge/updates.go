package main

import (
 "bytes"
 "context"
 "encoding/json"
 "io"
 "os"
 "os/exec"
 "path/filepath"
 "regexp"
 "time"
)
var releaseSHA=regexp.MustCompile("^[a-f0-9]{40}$")
type updateJob struct{Stage string `json:"stage"`;Status string `json:"status"`;Commit string `json:"commit"`;At int64 `json:"at"`}
func stableUpdateMutation(op string)bool{
 switch op{case "users.create","users.delete","users.rename","users.rotate","users.reset-traffic","users.update","users.subscription.rotate","routing.update","connection.update","decoy.update","backups.create","backups.restore","backups.delete","updates.apply":return true};return false
}
func(b bridge)stableUpdateActive()bool{
 if b.installRoot==""{return false}
 if _,err:=os.Stat(filepath.Join(b.installRoot,"panel-data","release.json"));err!=nil{return false}
 ctx,cancel:=context.WithTimeout(context.Background(),2*time.Second);defer cancel()
 return exec.CommandContext(ctx,"systemctl","is-active","--quiet","naiveproxy-stable-update.service").Run()==nil
}
func(b bridge) updateStatus(req request)response{
 if len(req.Payload)!=0&&string(req.Payload)!="null"{return response{Error:"unexpected payload"}}
 path:=filepath.Join(b.installRoot,"panel-data","update-status.json")
 info,err:=os.Lstat(path);if os.IsNotExist(err){return response{OK:true,Data:updateJob{Status:"idle"}}};if err!=nil||!info.Mode().IsRegular()||info.Mode().Perm()&0022!=0||info.Size()>4096{return response{Error:"unsafe update status"}}
 raw,err:=os.ReadFile(path);var j updateJob
 if err!=nil||json.Unmarshal(raw,&j)!=nil||!releaseSHA.MatchString(j.Commit){return response{Error:"invalid update status"}}
 if j.Status=="running" {
  ctx,cancel:=context.WithTimeout(context.Background(),3*time.Second);defer cancel()
  if exec.CommandContext(ctx,"systemctl","is-active","--quiet","naiveproxy-stable-update.service").Run()!=nil{j.Status="interrupted"}
 }
 return response{OK:true,Data:j}
}
func(b bridge)startStableUpdate(req request)response{
 var in struct{Commit string `json:"commit"`}
 d:=json.NewDecoder(bytes.NewReader(req.Payload));d.DisallowUnknownFields()
 if d.Decode(&in)!=nil||d.Decode(new(any))!=io.EOF||!releaseSHA.MatchString(in.Commit){return response{Error:"invalid update commit"}}
 if b.operations==nil||validateManagerCommand(b.managerCommand)!=nil{return response{Error:"manager unavailable"}}
 b.operations.mu.Lock();defer b.operations.mu.Unlock()
 if b.operations.active{return response{Error:"another operation is running"}}
 // The service runs outside the bridge cgroup because the installer restarts
 // the bridge. Only the fixed root-owned manager and a validated SHA are passed.
 ctx,cancel:=context.WithTimeout(context.Background(),5*time.Second);defer cancel()
 cmd:=exec.CommandContext(ctx,"systemd-run","--unit=naiveproxy-stable-update","--collect","--property=Type=exec","--property=RuntimeMaxSec=3600","--property=TimeoutStopSec=120",b.managerCommand,"--internal-update-stable",in.Commit)
 if err:=cmd.Run();err!=nil{return response{Error:"update service could not be started"}}
 return response{OK:true,Data:map[string]string{"status":"started","commit":in.Commit}}
}
