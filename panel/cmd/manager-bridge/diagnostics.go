package main

import (
 "context"
 "os/exec"
 "time"
)

func validateCaddyConfig()error{
 ctx,cancel:=context.WithTimeout(context.Background(),5*time.Second);defer cancel()
 return exec.CommandContext(ctx,"/opt/NaiveProxy/bin/caddy","validate","--config","/opt/NaiveProxy/config/Caddyfile","--adapter","caddyfile").Run()
}
