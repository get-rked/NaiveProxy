package caddy

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRuntimeValidateAndReloadInvokeCaddy(t *testing.T) {
	dir:=t.TempDir()
	log:=filepath.Join(dir,"args.log")
	binary:=filepath.Join(dir,"fake-caddy")
	script:="#!/bin/sh\nprintf '%s\\n' \"$*\" >> "+log+"\n"
	if err:=os.WriteFile(binary,[]byte(script),0700);err!=nil{t.Fatal(err)}
	r:=Runtime{Binary:binary}
	if err:=r.Validate(context.Background(),"/etc/caddy/Caddyfile");err!=nil{t.Fatal(err)}
	if err:=r.Reload(context.Background(),"/etc/caddy/Caddyfile");err!=nil{t.Fatal(err)}
	data,err:=os.ReadFile(log);if err!=nil{t.Fatal(err)}
	text:=string(data)
	if !strings.Contains(text,"validate --config /etc/caddy/Caddyfile --adapter caddyfile")||!strings.Contains(text,"reload --config /etc/caddy/Caddyfile --adapter caddyfile"){t.Fatalf("unexpected command args: %s",text)}
}

func TestRuntimeReturnsCaddyDiagnostics(t *testing.T) {
	dir:=t.TempDir();binary:=filepath.Join(dir,"fake-caddy")
	if err:=os.WriteFile(binary,[]byte("#!/bin/sh\necho 'invalid Caddyfile' >&2\nexit 1\n"),0700);err!=nil{t.Fatal(err)}
	err:=(Runtime{Binary:binary}).Validate(context.Background(),"/tmp/Caddyfile")
	if err==nil||!strings.Contains(err.Error(),"invalid Caddyfile"){t.Fatalf("expected useful diagnostic, got %v",err)}
}
