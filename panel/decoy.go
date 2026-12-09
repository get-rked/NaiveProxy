package main

import (
 "encoding/json"
 "io"
 "net/http"
 "strings"
 "unicode/utf8"
)

func (s *server) decoyConfig(w http.ResponseWriter,r *http.Request){
 value,err:=(panelServices{manager:s.manager}).DecoyConfig(r.Context())
 if err!=nil{writeJSON(w,http.StatusServiceUnavailable,map[string]string{"error":"decoy configuration is unavailable"});return}
 writeJSON(w,http.StatusOK,value)
}
func (s *server) updateDecoy(w http.ResponseWriter,r *http.Request){
 r.Body=http.MaxBytesReader(w,r.Body,60*1024)
 var input panelDecoyConfig
 d:=json.NewDecoder(r.Body);d.DisallowUnknownFields()
 if d.Decode(&input)!=nil||d.Decode(new(any))!=io.EOF{writeJSON(w,http.StatusBadRequest,map[string]string{"error":"invalid decoy configuration"});return}
 input.Domain=strings.ToLower(strings.TrimSuffix(strings.TrimSpace(input.Domain),"."))
 if !validConnectionDomain(input.Domain)||!utf8.ValidString(input.HTML)||len(input.HTML)==0||len(input.HTML)>48*1024||strings.ContainsRune(input.HTML,0){writeJSON(w,http.StatusBadRequest,map[string]string{"error":"invalid domain or HTML content"});return}
 result,err:=(panelServices{manager:s.manager}).UpdateDecoy(r.Context(),input)
 if err!=nil{writeJSON(w,http.StatusServiceUnavailable,map[string]string{"error":"decoy configuration change could not be started"});return}
 writeJSON(w,http.StatusAccepted,result)
}
