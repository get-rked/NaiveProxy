package main

import (
 "encoding/json"
 "io"
 "net/http"
 "regexp"
)

var backupIDPattern = regexp.MustCompile(`^[a-f0-9]{32}$`)

func (s *server) listBackups(w http.ResponseWriter,r *http.Request){
 backups,err:=(panelServices{manager:s.manager}).ListBackups(r.Context())
 if err!=nil{writeJSON(w,http.StatusServiceUnavailable,map[string]string{"error":"backup inventory is unavailable"});return}
 writeJSON(w,http.StatusOK,map[string]any{"backups":backups})
}
func (s *server) createBackup(w http.ResponseWriter,r *http.Request){
 r.Body=http.MaxBytesReader(w,r.Body,1024)
 var input struct{}
 d:=json.NewDecoder(r.Body);d.DisallowUnknownFields()
 if d.Decode(&input)!=nil||d.Decode(new(any))!=io.EOF{writeJSON(w,http.StatusBadRequest,map[string]string{"error":"invalid request"});return}
 result,err:=(panelServices{manager:s.manager}).StartBackup(r.Context(),"backups.create","")
 if err!=nil{writeJSON(w,http.StatusServiceUnavailable,map[string]string{"error":"backup creation could not be started"});return}
 writeJSON(w,http.StatusAccepted,result)
}
func (s *server) restoreBackup(w http.ResponseWriter,r *http.Request){
 r.Body=http.MaxBytesReader(w,r.Body,1024)
 var input struct{ID string `json:"id"`}
 d:=json.NewDecoder(r.Body);d.DisallowUnknownFields()
 if d.Decode(&input)!=nil||d.Decode(new(any))!=io.EOF||!backupIDPattern.MatchString(input.ID){writeJSON(w,http.StatusBadRequest,map[string]string{"error":"invalid backup identifier"});return}
 result,err:=(panelServices{manager:s.manager}).StartBackup(r.Context(),"backups.restore",input.ID)
 if err!=nil{writeJSON(w,http.StatusServiceUnavailable,map[string]string{"error":"backup restore could not be started"});return}
 writeJSON(w,http.StatusAccepted,result)
}

func (s *server) deleteBackup(w http.ResponseWriter,r *http.Request){
 r.Body=http.MaxBytesReader(w,r.Body,1024)
 var input struct{ID string `json:"id"`}
 d:=json.NewDecoder(r.Body);d.DisallowUnknownFields()
 if d.Decode(&input)!=nil||d.Decode(new(any))!=io.EOF||!backupIDPattern.MatchString(input.ID){writeJSON(w,http.StatusBadRequest,map[string]string{"error":"invalid backup identifier"});return}
 result,err:=(panelServices{manager:s.manager}).StartBackup(r.Context(),"backups.delete",input.ID)
 if err!=nil{writeJSON(w,http.StatusServiceUnavailable,map[string]string{"error":"backup deletion could not be started"});return}
 writeJSON(w,http.StatusAccepted,result)
}
