package main

import (
 "encoding/json"
 "io"
 "net/http"
 "regexp"
 "strings"
 "unicode/utf8"
)

var decoyDomainPattern=regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)+package main

import (
 "encoding/json"
 "io"
 "net/http"
 "regexp"
 "strings"
 "unicode/utf8"
)

)

func validDecoyDomain(domain string)bool{
 if len(domain)<4||len(domain)>253||!decoyDomainPattern.MatchString(domain){return false}
 for _,label:=range strings.Split(domain,"."){if len(label)>63{return false}}
 return true
}

func (s *server) decoyConfig(w http.ResponseWriter,r *http.Request){
 value,err:=(panelServices{manager:s.manager}).DecoyConfig(r.Context())
 if err!=nil{writeJSON(w,http.StatusServiceUnavailable,map[string]string{"error":"decoy configuration is unavailable"});return}
 writeJSON(w,http.StatusOK,value)
}
func (s *server) updateDecoy(w http.ResponseWriter,r *http.Request){
 r.Body=http.MaxBytesReader(w,r.Body,110*1024)
 var input panelDecoyConfig
 d:=json.NewDecoder(r.Body);d.DisallowUnknownFields()
 if d.Decode(&input)!=nil||d.Decode(new(any))!=io.EOF{writeJSON(w,http.StatusBadRequest,map[string]string{"error":"invalid decoy configuration"});return}
 input.Domain=strings.ToLower(strings.TrimSuffix(strings.TrimSpace(input.Domain),"."))
 if !validDecoyDomain(input.Domain)||!utf8.ValidString(input.HTML)||len(input.HTML)==0||len(input.HTML)>48*1024||strings.ContainsRune(input.HTML,0){writeJSON(w,http.StatusBadRequest,map[string]string{"error":"invalid domain or HTML content"});return}
 result,err:=(panelServices{manager:s.manager}).UpdateDecoy(r.Context(),input)
 if err!=nil{writeJSON(w,http.StatusServiceUnavailable,map[string]string{"error":"decoy configuration change could not be started"});return}
 writeJSON(w,http.StatusAccepted,result)
}
