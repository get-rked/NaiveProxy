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
 return r.run(ctx, "reload", "--config", configPath, "--adapter", "caddyfile")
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
