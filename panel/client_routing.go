package main

import (
 "encoding/json"
 "io"
 "net/http"
)

func (s *server) clientRouting(w http.ResponseWriter,r *http.Request) {
 w.Header().Set("Cache-Control","no-store")
 var input any
 op:="routing.get"
 if r.Method==http.MethodPost {
  r.Body=http.MaxBytesReader(w,r.Body,16384)
  var payload json.RawMessage
  d:=json.NewDecoder(r.Body)
  if d.Decode(&payload)!=nil || d.Decode(new(any))!=io.EOF {writeJSON(w,http.StatusBadRequest,map[string]string{"error":"invalid routing settings"});return}
  if err:=validateGeoASNSettings(payload,s.geo);err!=nil {writeJSON(w,http.StatusBadRequest,map[string]string{"error":err.Error()});return}
  input=payload;op="routing.update"
 }
 var result json.RawMessage
 if err:=(panelServices{manager:s.manager}).call(r.Context(),op,input,&result);err!=nil {
  status:=http.StatusServiceUnavailable
  if r.Method==http.MethodPost {status=http.StatusBadRequest}
  writeJSON(w,status,map[string]string{"error":"client routing operation failed"});return
 }
 writeJSON(w,http.StatusOK,result)
}
