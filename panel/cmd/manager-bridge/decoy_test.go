package main

import (
 "strings"
 "testing"
)

func TestValidDecoyHTML(t *testing.T) {
 valid:=[]string{"<!doctype html><html><body>ok</body></html>","<h1>Заглушка</h1>","<script>console.log('ok')</script>"}
 valid=append(valid,strings.Repeat("<",decoyHTMLLimit))
 for _,value:=range valid {if !validDecoyHTML(value){t.Errorf("valid HTML rejected: %q",value)}}
 invalid:=[]string{"",strings.Repeat("x",decoyHTMLLimit+1),"bad\x00html",string([]byte{0xff,0xfe})}
 for _,value:=range invalid {if validDecoyHTML(value){t.Errorf("invalid HTML accepted: %q",value[:min(len(value),24)])}}
}
