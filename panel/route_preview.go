package main

import (
 "encoding/json"
 "errors"
 "net/netip"
 "strings"
)

type routePrediction struct {
 Action string `json:"action"`
 Reason string `json:"reason"`
 Partial bool `json:"partial"`
}

func matchesPrefix(ip netip.Addr,values []string) bool {
 for _,value:=range values {
  prefix,err:=netip.ParsePrefix(value)
  if err==nil && prefix.Contains(ip) {return true}
 }
 return false
}

// Evaluate the emitted rules, not a second version of the editor. Never
// resolve a supplied hostname or make requests to a target during preview.
func predictTCP(raw json.RawMessage,target string,g *geoCache)(routePrediction,error){
 var cfg struct{ Route struct{ Rules []struct{
  Network,Protocol,Action,Outbound string
  Suffix []string `json:"domain_suffix"`
  CIDR []string `json:"ip_cidr"`
  Private bool `json:"ip_is_private"`
  Sets []string `json:"rule_set"`
 } } }
 result:=routePrediction{Action:"proxy",Reason:"Правило по умолчанию"}
 if err:=json.Unmarshal(raw,&cfg);err!=nil{return result,err}
 name:=strings.ToLower(strings.TrimSuffix(strings.TrimSpace(target),"."))
 if name=="" {return routePrediction{},nil}
 ip,err:=netip.ParseAddr(name)
 if err!=nil && !validDNSName(name) || ip.Zone()!="" {return result,errors.New("invalid target")}
 ip=ip.Unmap()
 for _,r:=range cfg.Route.Rules {
  if r.Network=="udp" || r.Protocol!="" || r.Outbound=="subscription-direct" || (r.Action!="route" && r.Action!="reject") {continue}
  match:=""
  if !ip.IsValid(){
   for _,v:=range r.Suffix {
    if name==v||strings.HasSuffix(name,"."+v){match="Доменная зона "+v;break}
   }
   if r.Private||len(r.CIDR)>0||len(r.Sets)>0 {result.Partial=true}
  }else{
   if r.Private && (ip.IsPrivate()||ip.IsLoopback()||ip.IsLinkLocalUnicast()||ip.IsUnspecified()) {match="Локальный IP"}
   for _,v:=range r.CIDR {
    if matchesPrefix(ip,[]string{v}){match="Сеть "+v;break}
   }
   for _,tag:=range r.Sets {
    if strings.HasPrefix(tag,"geosite-") || tag=="apple" || tag=="ads" {continue}
    prefixes,ok:=g.rule(tag)
    if !ok {result.Partial=true;continue}
    if matchesPrefix(ip,prefixes){match="Набор "+tag;break}
   }
  }
  if match=="" {continue}
  result.Reason=match
  if r.Action=="reject"{result.Action="block"}else if r.Outbound=="direct"{result.Action="direct"}
  return result,nil
 }
 return result,nil
}
