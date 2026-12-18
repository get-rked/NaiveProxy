package main

import (
 "context"
 "os/exec"
 "path/filepath"
 "time"
)

func validateCaddyConfig(installRoot string)error{
 return validateCaddyConfigWithin(installRoot,5*time.Second)
}

func validateCaddyConfigWithin(installRoot string, timeout time.Duration)error{
 ctx,cancel:=context.WithTimeout(context.Background(),timeout);defer cancel()
 cmd:=exec.CommandContext(ctx,filepath.Join(installRoot,"bin","caddy"),"validate","--config",filepath.Join(installRoot,"config","Caddyfile"),"--adapter","caddyfile")
 // The bridge may run without HOME; keep Caddy on the same managed paths
 // as its service, never in the caller's current working directory.
 home:=filepath.Join(installRoot,"data","caddy")
 cmd.Env=append(cmd.Environ(),"NAIVEPROXY_LIVE_SOCKET=","HOME="+home,"XDG_DATA_HOME="+home,"XDG_CONFIG_HOME="+home)
 return cmd.Run()
}
