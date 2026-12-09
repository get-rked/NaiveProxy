package main

import (
 "context"
 "os/exec"
 "path/filepath"
 "time"
)

func validateCaddyConfig(backupRoot string)error{
 installRoot:=filepath.Dir(filepath.Clean(backupRoot))
 ctx,cancel:=context.WithTimeout(context.Background(),5*time.Second);defer cancel()
 return exec.CommandContext(ctx,filepath.Join(installRoot,"bin","caddy"),"validate","--config",filepath.Join(installRoot,"config","Caddyfile"),"--adapter","caddyfile").Run()
}
