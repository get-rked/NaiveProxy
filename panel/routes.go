package main

import (
 "io/fs"
 "net/http"
)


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

func (s *server) routes() http.Handler {
 mux := http.NewServeMux()
 mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
  writeJSON(w, http.StatusOK, map[string]string{"status":"ok"})
 })
 mux.HandleFunc("POST /api/login", s.auth.login)
 mux.HandleFunc("GET /login", s.loginPage)
 mux.HandleFunc("GET /{$}", s.homePage)
 distAssets, err := fs.Sub(webAssets, "web/dist/assets")
 if err != nil { panic(err) }
 // Hashed Vite assets are public so the React login route can load before authentication.
 mux.Handle("GET /assets/", http.StripPrefix("/assets/", http.FileServer(http.FS(distAssets))))
 mux.Handle("GET /api/status", s.auth.require(http.HandlerFunc(s.status)))
 mux.Handle("GET /api/manager/health", s.auth.require(http.HandlerFunc(s.managerHealth)))
 mux.Handle("GET /api/users", s.auth.require(http.HandlerFunc(s.users)))
 mux.Handle("GET /api/users/{username}/clients", s.auth.require(http.HandlerFunc(s.userClientBundle)))
 mux.Handle("GET /api/connections", s.auth.require(http.HandlerFunc(s.connections)))
 mux.Handle("POST /api/connection/update", s.auth.require(s.auth.csrf(http.HandlerFunc(s.updateConnection))))
 mux.Handle("POST /api/users/create", s.auth.require(s.auth.csrf(http.HandlerFunc(s.createUser))))
 mux.Handle("POST /api/users/delete", s.auth.require(s.auth.csrf(http.HandlerFunc(s.deleteUser))))
 mux.Handle("POST /api/users/rotate", s.auth.require(s.auth.csrf(http.HandlerFunc(s.rotateUser))))
 mux.Handle("GET /api/operations/{id}", s.auth.require(http.HandlerFunc(s.operationStatus)))
 mux.Handle("GET /api/backups", s.auth.require(http.HandlerFunc(s.listBackups)))
 mux.Handle("POST /api/backups/create", s.auth.require(s.auth.csrf(http.HandlerFunc(s.createBackup))))
 mux.Handle("POST /api/backups/restore", s.auth.require(s.auth.csrf(http.HandlerFunc(s.restoreBackup))))
 mux.Handle("GET /api/connection/diagnostics", s.auth.require(http.HandlerFunc(s.connectionDiagnostics)))
 mux.Handle("GET /api/diagnostics/selfcheck", s.auth.require(http.HandlerFunc(s.selfCheck)))
 mux.Handle("POST /api/logout", s.auth.require(s.auth.csrf(http.HandlerFunc(s.auth.logout))))
 mux.Handle("POST /api/account", s.auth.require(s.auth.csrf(http.HandlerFunc(s.auth.changeCredentials))))
 return securityHeaders(mux)
}
