package main

import (
 "encoding/json"
 "io"
 "log"
 "net/http"
)

type forwardProxyACLResponse struct {
 Rules []forwardProxyACLRule `json:"rules"`
 Preset string `json:"preset"`
}

func validACLPreset(value string)bool{return value=="basic"||value=="balanced"||value=="maximum"}

func (s *server) forwardProxyACL(w http.ResponseWriter, r *http.Request) {
 result, err := (panelServices{manager:s.manager}).ForwardProxyACL(r.Context())
 if err != nil {
  log.Printf("read forwardproxy ACL: %v", err)
  writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error":"Не удалось прочитать фактические ACL-правила forwardproxy"})
  return
 }
 writeJSON(w, http.StatusOK, result)
}

func (s *server) updateForwardProxyACL(w http.ResponseWriter,r *http.Request){
 r.Body=http.MaxBytesReader(w,r.Body,4096)
 var payload struct{Preset string `json:"preset"`}
 d:=json.NewDecoder(r.Body);d.DisallowUnknownFields()
 if d.Decode(&payload)!=nil||d.Decode(new(any))!=io.EOF||!validACLPreset(payload.Preset){
  writeJSON(w,http.StatusBadRequest,map[string]string{"error":"Некорректный пресет ACL"});return
 }
 result,err:=(panelServices{manager:s.manager}).UpdateForwardProxyACL(r.Context(),payload.Preset)
 if err!=nil{writeJSON(w,http.StatusServiceUnavailable,map[string]string{"error":"Не удалось запустить изменение ACL"});return}
 writeJSON(w,http.StatusAccepted,result)
}
