package main

import "testing"

func TestValidateDecoyConfig(t *testing.T) {
 valid:=[]decoyConfig{
  {Mode:"static",Title:"Welcome"},
  {Mode:"reverse_proxy",Title:"Welcome",Upstream:"https://example.com"},
  {Mode:"redirect",Title:"Welcome",Redirect:"https://example.com/path"},
  {Mode:"respond",Title:"Welcome"},
 }
 for _,value:=range valid{if !validateDecoyConfig(value){t.Errorf("valid decoy config rejected: %+v",value)}}
 invalid:=[]decoyConfig{
  {Mode:"unknown",Title:"Welcome"},
  {Mode:"static",Title:"bad\nheader"},
  {Mode:"reverse_proxy",Title:"Welcome",Upstream:"http://example.com"},
  {Mode:"reverse_proxy",Title:"Welcome",Upstream:"https://user:pass@example.com"},
  {Mode:"redirect",Title:"Welcome",Redirect:"https://example.com",Upstream:"https://other.example"},
 }
 for _,value:=range invalid{if validateDecoyConfig(value){t.Errorf("invalid decoy config accepted: %+v",value)}}
}
