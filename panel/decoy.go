package main

import (
 "encoding/json"
 "io"
 "log"
 "net/http"
 "regexp"
 "strings"
 "unicode/utf8"
)

var decoyDomainPattern=regexp.MustCompile("^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)+$")

func validDecoyDomain(domain string)bool{
 if len(domain)<4||len(domain)>253||!decoyDomainPattern.MatchString(domain){return false}
 for _,label:=range strings.Split(domain,"."){if len(label)>63{return false}}
 return true
}

func (s *server) decoyConfig(w http.ResponseWriter,r *http.Request){
 value,err:=(panelServices{manager:s.manager}).DecoyConfig(r.Context())
 if err!=nil{log.Printf("read decoy configuration: %v",err);writeJSON(w,http.StatusServiceUnavailable,map[string]string{"error":"Не удалось прочитать HTML-заглушки"});return}
 writeJSON(w,http.StatusOK,value)
}
func (s *server) updateDecoy(w http.ResponseWriter,r *http.Request){
 r.Body=http.MaxBytesReader(w,r.Body,320*1024)
 var input panelDecoyUpdate
 d:=json.NewDecoder(r.Body);d.DisallowUnknownFields()
 if d.Decode(&input)!=nil||d.Decode(new(any))!=io.EOF{writeJSON(w,http.StatusBadRequest,map[string]string{"error":"invalid decoy configuration"});return}
 input.Domain=strings.ToLower(strings.TrimSuffix(strings.TrimSpace(input.Domain),"."))
 if !validDecoyDomain(input.Domain)||!utf8.ValidString(input.HTML)||len(input.HTML)==0||len(input.HTML)>48*1024||strings.ContainsRune(input.HTML,0){writeJSON(w,http.StatusBadRequest,map[string]string{"error":"invalid domain or HTML content"});return}
 result,err:=(panelServices{manager:s.manager}).UpdateDecoy(r.Context(),input)
 if err!=nil{log.Printf("start decoy change: %v",err);writeJSON(w,http.StatusServiceUnavailable,map[string]string{"error":"Не удалось запустить применение HTML-заглушки"});return}
 writeJSON(w,http.StatusAccepted,result)
}
