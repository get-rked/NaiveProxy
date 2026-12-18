package main

import (
 "encoding/json"
 "io"
 "net/http"
)

func (s *server) clientRouting(w http.ResponseWriter,r *http.Request) {
 w.Header().Set("Cache-Control","no-store")
 var input any
 var target string
 op:="routing.get"
 if r.Method==http.MethodPost {
  r.Body=http.MaxBytesReader(w,r.Body,96<<10)
  var payload json.RawMessage
  d:=json.NewDecoder(r.Body)
  if d.Decode(&payload)!=nil || d.Decode(new(any))!=io.EOF {writeJSON(w,http.StatusBadRequest,map[string]string{"error":"invalid routing settings"});return}
  if r.URL.Path=="/api/routing/preview" {
   var draft struct {Settings json.RawMessage;Target string}
   if json.Unmarshal(payload,&draft)!=nil || len(draft.Settings)==0 || len(draft.Target)>253 {
    http.Error(w,"invalid draft",400);return
   }
   payload=draft.Settings
   target=draft.Target
  }
  if err:=validateGeoASNSettings(payload,s.geo);err!=nil {writeJSON(w,http.StatusBadRequest,map[string]string{"error":err.Error()});return}
  input=payload;op="routing.update"
  if r.URL.Path=="/api/routing/preview"{op="routing.preview"}
 }
 var result json.RawMessage
 if err:=(panelServices{manager:s.manager}).call(r.Context(),op,input,&result);err!=nil {
  status:=http.StatusServiceUnavailable
  if r.Method==http.MethodPost {status=http.StatusBadRequest}
  writeJSON(w,status,map[string]string{"error":"client routing operation failed"});return
 }
 if op=="routing.preview" {
  prediction,err:=predictTCP(result,target,s.geo)
  if err!=nil {http.Error(w,"Укажите домен или IP без порта и протокола",400);return}
  writeJSON(w,200,map[string]any{"profile":result,"prediction":prediction})
  return
 }
 writeJSON(w,http.StatusOK,result)
}
