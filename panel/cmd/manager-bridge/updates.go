package main

import (
 "context"
 "encoding/json"
 "os"
 "os/exec"
 "path/filepath"
 "regexp"
 "time"
)
var releaseSHA=regexp.MustCompile("^[a-f0-9]{40}$")
type updateJob struct{Stage string `json:"stage"`;Status string `json:"status"`;Commit string `json:"commit"`;At int64 `json:"at"`}
func stableUpdateMutation(op string)bool{
 switch op{case "maintenance.install","maintenance.restart","users.edit","users.create","users.delete","users.rename","users.rotate","users.reset-traffic","users.update","users.subscription.rotate","routing.update","outbounds.update","wgcf.start","acl.update","connection.update","decoy.update","backups.create","backups.restore","backups.delete":return true};return false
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
