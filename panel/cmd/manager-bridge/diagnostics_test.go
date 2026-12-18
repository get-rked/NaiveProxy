package main

import (
 "os"
 "path/filepath"
 "testing"
 "time"
)

func TestCaddyDiagnosticsUsesManagedEnvironment(t *testing.T){
 root:=t.TempDir()
 bin:=filepath.Join(root,"bin")
 if err:=os.Mkdir(bin,0700);err!=nil{t.Fatal(err)}
 t.Setenv("NAIVEPROXY_LIVE_SOCKET","/run/naiveproxy-live/users.sock")
 t.Setenv("HOME","")
 t.Setenv("XDG_CONFIG_HOME","")
 t.Setenv("XDG_DATA_HOME","")
 t.Setenv("EXPECTED_CADDY_HOME",filepath.Join(root,"data","caddy"))
 script:=`#!/bin/sh
[ "$HOME" = "$EXPECTED_CADDY_HOME" ] &&
[ "$XDG_CONFIG_HOME" = "$HOME" ] &&
[ "$XDG_DATA_HOME" = "$HOME" ] &&
[ -z "$NAIVEPROXY_LIVE_SOCKET" ] &&
[ "$1" = validate ]
`
 if err:=os.WriteFile(filepath.Join(bin,"caddy"),[]byte(script),0700);err!=nil{t.Fatal(err)}
 if err:=validateCaddyConfig(root);err!=nil{t.Fatal(err)}
 if err:=validateCaddyConfigWithin(root,30*time.Second);err!=nil{t.Fatal(err)}
 if os.Getenv("HOME")!=""||os.Getenv("XDG_CONFIG_HOME")!=""||os.Getenv("XDG_DATA_HOME")!=""{t.Fatal("diagnostics modified global environment")}
 if err:=os.WriteFile(filepath.Join(bin,"caddy"),[]byte("#!/bin/sh\nexit 19\n"),0700);err!=nil{t.Fatal(err)}
 if err:=validateCaddyConfig(root);err==nil{t.Fatal("validation failure ignored")}
 if err:=validateCaddyConfigWithin(root,30*time.Second);err==nil{t.Fatal("backup validation failure ignored")}
}
