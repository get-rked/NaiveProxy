package caddy

import (
 "bytes"
 "context"
 "fmt"
 "net/http"
 "os/exec"
 "strings"
 "time"
)

type Runtime struct {
 Binary string
 AdminEndpoint string
}

func (r Runtime) Validate(ctx context.Context, configPath string) error {
 return r.run(ctx, "validate", "--config", configPath, "--adapter", "caddyfile")
}

func (r Runtime) Reload(ctx context.Context, configPath string) error {
 reloadErr:=r.run(ctx,"reload","--config",configPath,"--adapter","caddyfile")
 if reloadErr==nil{return nil}
 // caddy reload cannot start a stopped process. Reconciliation after a
 // fail-closed shutdown may safely start the service from the just-written
 // desired Caddyfile, but must never treat an already-running service as
 // successfully reloaded.
 activeErr:=exec.CommandContext(ctx,"systemctl","is-active","--quiet","naiveproxy-caddy.service").Run()
 if activeErr==nil{return reloadErr}
 startErr:=exec.CommandContext(ctx,"systemctl","start","naiveproxy-caddy.service").Run()
 if startErr!=nil{return fmt.Errorf("caddy reload failed (%v); systemd start fallback failed: %w",reloadErr,startErr)}
 return nil
}

func (r Runtime) HealthCheck(ctx context.Context) error {
 endpoint:=strings.TrimSpace(r.AdminEndpoint)
 if endpoint=="" { endpoint="http://127.0.0.1:2019/config/" }
 checkCtx,cancel:=context.WithTimeout(ctx,5*time.Second);defer cancel()
 req,err:=http.NewRequestWithContext(checkCtx,http.MethodGet,endpoint,nil);if err!=nil{return fmt.Errorf("создать Caddy health-check: %w",err)}
 response,err:=(&http.Client{Timeout:5*time.Second}).Do(req);if err!=nil{return fmt.Errorf("Caddy admin API недоступен: %w",err)}
 defer response.Body.Close()
 if response.StatusCode!=http.StatusOK{return fmt.Errorf("Caddy admin API вернул HTTP %d",response.StatusCode)}
 return nil
}


func (r Runtime) Stop(ctx context.Context) error {
 endpoint := strings.TrimSpace(r.AdminEndpoint)
 if endpoint == "" { endpoint = "http://127.0.0.1:2019/config/" }
 endpoint = strings.TrimSuffix(endpoint, "/config/")
 stopURL := strings.TrimRight(endpoint, "/") + "/stop"
 req, err := http.NewRequestWithContext(ctx, http.MethodPost, stopURL, nil)
 if err == nil {
  response, requestErr := (&http.Client{Timeout: 5*time.Second}).Do(req)
  if requestErr == nil {
   response.Body.Close()
   if response.StatusCode >= 200 && response.StatusCode < 300 { return nil }
   err = fmt.Errorf("Caddy stop endpoint вернул HTTP %d", response.StatusCode)
  } else { err = requestErr }
 }
 // The production service is managed by systemd. If the admin API is
 // unreachable, stopping the unit is the fail-closed fallback.
 stopCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
 defer cancel()
 cmdErr := exec.CommandContext(stopCtx, "systemctl", "stop", "naiveproxy-caddy.service").Run()
 if cmdErr == nil { return nil }
 if err == nil { err = fmt.Errorf("Caddy admin API недоступен") }
 return fmt.Errorf("Caddy admin stop failed (%v); systemd stop failed: %w", err, cmdErr)
}

func (r Runtime) run(ctx context.Context, args ...string) error {
 binary := strings.TrimSpace(r.Binary)
 if binary == "" { binary = "caddy" }
 cmd := exec.CommandContext(ctx, binary, args...)
 var output bytes.Buffer
 cmd.Stdout = &output
 cmd.Stderr = &output
 if err := cmd.Run(); err != nil {
  message := strings.TrimSpace(output.String())
  if message != "" { return fmt.Errorf("caddy %s: %w: %s", args[0], err, message) }
  return fmt.Errorf("caddy %s: %w", args[0], err)
 }
 return nil
}
