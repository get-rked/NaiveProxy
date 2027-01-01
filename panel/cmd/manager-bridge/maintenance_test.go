package main

import (
 "testing"
 "encoding/json"
)

func TestMaintenanceRejectsArbitraryTargets(t *testing.T){
 for _,key:=range []string{"ssh","panel.service","caddy --now","../panel",""}{if managedUnit(key)!=""{t.Fatal(key)}}
 for _,key:=range []string{"panel","caddy","bridge","fail2ban"}{if managedUnit(key)==""{t.Fatal(key)}}
 b:=bridge{operations:newOperationRegistry(),installRoot:t.TempDir()}
 for _,raw:=range []string{`{"commit":"bad"}`,`{"branch":"main"}`,`{"url":"https://example.org"}`}{
  if b.maintenance(request{Operation:"maintenance.install",Payload:json.RawMessage(raw)}).OK{t.Fatal(raw)}
 }
}
