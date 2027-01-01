package main

import (
 "context"
 "os"
 "os/exec"
 "path/filepath"
 "time"

 "naiveproxy-panel/internal/manager"
)

func managedUnit(key string) string {
 switch key{
 case "caddy":return "naiveproxy-caddy.service"
 case "panel":return "naiveproxy-panel.service"
 case "bridge":return "naiveproxy-manager-bridge.service"
 case "fail2ban":return "fail2ban.service"
 }
 return ""
}

func (b bridge) maintenance(req request) response {
 reject:=response{Error:"maintenance unavailable"}
 if b.operations==nil || b.installRoot=="" || os.Geteuid()!=0{return reject}
 var command string
 var args []string
 switch req.Operation {
 case "maintenance.install":
  var q struct{Current,Commit string}
  if decodeOutbound(req.Payload,&q)!=nil || validateManagerCommand(b.managerCommand)!=nil{return reject}
  ref,err:=manager.PanelUpdateRef(filepath.Join(b.installRoot,"panel-data"),q.Current,q.Commit)
  if err!=nil{return reject}
  command="/usr/bin/systemd-run"
  args=[]string{"--unit=naiveproxy-stable-update","--collect","--property=Type=exec","--property=RuntimeMaxSec=3600","--property=TimeoutStopSec=120",b.managerCommand,"--internal-update-stable",q.Commit,ref,"0"}
 case "maintenance.restart":
  var q struct{Unit string}
  if decodeOutbound(req.Payload,&q)!=nil||managedUnit(q.Unit)==""{return reject}
  command="/usr/bin/systemctl"
  args=[]string{"--no-block","restart",managedUnit(q.Unit)}
 default:return reject
 }
 // No shell, external command strings, URLs or branch names supplied by a client.
 b.operations.mu.Lock()
 defer b.operations.mu.Unlock()
 if b.operations.active{return response{Error:"manager is busy"}}
 ctx,cancel:=context.WithTimeout(context.Background(),3*time.Second)
 defer cancel()
 if exec.CommandContext(ctx,command,args...).Run()!=nil{return reject}
 return response{OK:true,Data:true}
}
