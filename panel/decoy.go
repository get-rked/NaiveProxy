package main

import (
 "encoding/json"
 "io"
 "net/http"
 "strings"
)

type decoyConfigResponse struct {
 Mode string `json:"mode"`
 Title string `json:"title"`
 Upstream string `json:"upstream"`
 Redirect string `json:"redirect"`
}
func (s *server) decoyConfig(w http.ResponseWriter,r *http.Request){
 value,err:=(panelServices{manager:s.manager}).DecoyConfig(r.Context())
 if err!=nil{writeJSON(w,http.StatusServiceUnavailable,map[string]string{"error":"decoy configuration is unavailable"});return}
 writeJSON(w,http.StatusOK,value)
}
func (s *server) updateDecoy(w http.ResponseWriter,r *http.Request){
 r.Body=http.MaxBytesReader(w,r.Body,4096)
 var input decoyConfigResponse
 d:=json.NewDecoder(r.Body);d.DisallowUnknownFields()
 if d.Decode(&input)!=nil||d.Decode(new(any))!=io.EOF{writeJSON(w,http.StatusBadRequest,map[string]string{"error":"invalid decoy configuration"});return}
 input.Mode=strings.TrimSpace(input.Mode);input.Title=strings.TrimSpace(input.Title)
 if input.Title==""{input.Title="Welcome"}
 if input.Mode!="static"&&input.Mode!="reverse_proxy"&&input.Mode!="redirect"&&input.Mode!="respond"{writeJSON(w,http.StatusBadRequest,map[string]string{"error":"invalid decoy mode"});return}
 result,err:=(panelServices{manager:s.manager}).UpdateDecoy(r.Context(),input)
 if err!=nil{writeJSON(w,http.StatusServiceUnavailable,map[string]string{"error":"decoy configuration change could not be started"});return}
 writeJSON(w,http.StatusAccepted,result)
}
