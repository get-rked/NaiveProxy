package caddy

import (
 "context"
 "net/http"
 "net/http/httptest"
 "os"
 "path/filepath"
 "strings"
 "testing"
)

func TestRuntimeValidateAndReloadInvokeCaddy(t *testing.T) {
 dir:=t.TempDir();log:=filepath.Join(dir,"args.log");binary:=filepath.Join(dir,"fake-caddy")
 script:="#!/bin/sh\nprintf '%s\\n' \"$*\" >> "+log+"\n"
 if err:=os.WriteFile(binary,[]byte(script),0700);err!=nil{t.Fatal(err)}
 r:=Runtime{Binary:binary}
 if err:=r.Validate(context.Background(),"/etc/caddy/Caddyfile");err!=nil{t.Fatal(err)}
 if err:=r.Reload(context.Background(),"/etc/caddy/Caddyfile");err!=nil{t.Fatal(err)}
 data,err:=os.ReadFile(log);if err!=nil{t.Fatal(err)};text:=string(data)
 if !strings.Contains(text,"validate --config /etc/caddy/Caddyfile --adapter caddyfile")||!strings.Contains(text,"reload --config /etc/caddy/Caddyfile --adapter caddyfile"){t.Fatalf("unexpected command args: %s",text)}
}
func TestRuntimeReturnsCaddyDiagnostics(t *testing.T) {
 dir:=t.TempDir();binary:=filepath.Join(dir,"fake-caddy")
 if err:=os.WriteFile(binary,[]byte("#!/bin/sh\necho 'invalid Caddyfile' >&2\nexit 1\n"),0700);err!=nil{t.Fatal(err)}
 err:=(Runtime{Binary:binary}).Validate(context.Background(),"/tmp/Caddyfile")
 if err==nil||!strings.Contains(err.Error(),"invalid Caddyfile"){t.Fatalf("expected useful diagnostic, got %v",err)}
}
func TestRuntimeHealthCheck(t *testing.T) {
 server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){if r.URL.Path!="/config/"{t.Errorf("unexpected health endpoint %s",r.URL.Path)};w.WriteHeader(http.StatusOK)}))
 defer server.Close()
 if err:=(Runtime{AdminEndpoint:server.URL+"/config/"}).HealthCheck(context.Background());err!=nil{t.Fatal(err)}
}


func TestRuntimeStopUsesCaddyAdminStopEndpoint(t *testing.T) {
 called:=false
 server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  if r.Method!=http.MethodPost||r.URL.Path!="/stop"{t.Errorf("unexpected stop request: %s %s",r.Method,r.URL.Path)}
  called=true
  w.WriteHeader(http.StatusOK)
 }))
 defer server.Close()
 if err:=(Runtime{AdminEndpoint:server.URL+"/config/"}).Stop(context.Background());err!=nil{t.Fatal(err)}
 if !called{t.Fatal("Caddy stop endpoint was not called")}
}


func TestRuntimeReloadStartsStoppedServiceButNotAnActiveService(t *testing.T) {
 t.Run("stopped",func(t *testing.T){
  dir:=t.TempDir()
  caddy:=filepath.Join(dir,"caddy")
  systemctl:=filepath.Join(dir,"systemctl")
  log:=filepath.Join(dir,"systemctl.log")
  if err:=os.WriteFile(caddy,[]byte("#!/bin/sh\nexit 1\n"),0700);err!=nil{t.Fatal(err)}
  script:="#!/bin/sh\necho \"$*\" >> \""+log+"\"\ncase \"$1\" in is-active) exit 3;; start) exit 0;; esac\nexit 2\n"
  if err:=os.WriteFile(systemctl,[]byte(script),0700);err!=nil{t.Fatal(err)}
  t.Setenv("PATH",dir)
  if err:=(Runtime{Binary:caddy}).Reload(context.Background(),"/tmp/Caddyfile");err!=nil{t.Fatal(err)}
  data,err:=os.ReadFile(log);if err!=nil{t.Fatal(err)}
  if !strings.Contains(string(data),"is-active --quiet naiveproxy-caddy.service")||!strings.Contains(string(data),"start naiveproxy-caddy.service"){t.Fatalf("stopped service was not started: %s",data)}
 })
 t.Run("active",func(t *testing.T){
  dir:=t.TempDir()
  caddy:=filepath.Join(dir,"caddy")
  systemctl:=filepath.Join(dir,"systemctl")
  log:=filepath.Join(dir,"systemctl.log")
  if err:=os.WriteFile(caddy,[]byte("#!/bin/sh\nexit 1\n"),0700);err!=nil{t.Fatal(err)}
  script:="#!/bin/sh\necho \"$*\" >> \""+log+"\"\ncase \"$1\" in is-active) exit 0;; start) exit 0;; esac\nexit 2\n"
  if err:=os.WriteFile(systemctl,[]byte(script),0700);err!=nil{t.Fatal(err)}
  t.Setenv("PATH",dir)
  if err:=(Runtime{Binary:caddy}).Reload(context.Background(),"/tmp/Caddyfile");err==nil{t.Fatal("reload failure was hidden for an already active service")}
  data,err:=os.ReadFile(log);if err!=nil{t.Fatal(err)}
  if strings.Contains(string(data),"start naiveproxy-caddy.service"){t.Fatalf("active service was incorrectly started as if reload succeeded: %s",data)}
 })
}
