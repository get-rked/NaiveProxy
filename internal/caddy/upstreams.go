package caddy

import (
	"fmt"
	"strings"
)

type PublicUpstreamRoute struct { Hostname string; Port int }

func AppendPublicUpstreamRoutes(content string,routes []PublicUpstreamRoute,reserved []string)(string,error){
 seen:=map[string]bool{}
 for _,name:=range reserved{name=strings.ToLower(strings.TrimSpace(name));if name!=""{seen[name]=true}}
 for _,route:=range routes{
  hostname:=strings.ToLower(strings.TrimSpace(route.Hostname))
  if err:=validateDomain(hostname);err!=nil{return "",fmt.Errorf("public_upstream domain: %w",err)}
  if route.Port<1024||route.Port>65535||route.Port==22||route.Port==80||route.Port==443||route.Port==2019||route.Port==8787{return "",fmt.Errorf("public_upstream %s has an invalid local port",hostname)}
  if seen[hostname]{return "",fmt.Errorf("hostname %s is already used by another Caddy route",hostname)}
  seen[hostname]=true
  content+=fmt.Sprintf("\n%s {\n\treverse_proxy 127.0.0.1:%d\n}\n",hostname,route.Port)
 }
 return content,nil
}
