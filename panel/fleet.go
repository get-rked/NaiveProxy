package main

import (
 "context"
 "crypto/tls"
 "crypto/x509"
 "encoding/json"
 "fmt"
 "io"
 "net"
 "net/http"
 "os"
 "strings"
 "sync"
 "time"
)

// Peer status and explicitly pinned controllers are separate from web sessions.
// All peers are provisioned by the system administrator, never by URL input.
type fleetPeer struct{Name,Address,Pin string}
type fleetConfig struct {
 Controllers []string
 Listen string
 Peers []fleetPeer
}
type fleetEntry struct {
 Name, Version string
 Reachable,Managed bool
 Users, Online int
 Latency int64
}
type fleetState struct {
 config fleetConfig
 client *http.Client
}
func (s *server) localEntry(ctx context.Context) fleetEntry {
 e:=fleetEntry{Name:"Этот сервер",Version:s.installedRelease().Commit}
 users,err:=s.streamUsers(ctx)
 if err!=nil{return e}
 e.Reachable=true
 e.Users=len(users)
 for _,u:=range users{if u.Online{e.Online++}}
 return e
}

func (s *server) initFleet()error{
 const root="/etc/naiveproxy-fleet/"
 raw,err:=os.ReadFile(root+"nodes.json")
 if os.IsNotExist(err){return nil}
 var cfg fleetConfig
 if err!=nil || len(raw)>32768 || json.Unmarshal(raw,&cfg)!=nil || len(cfg.Peers)>32 {return fmt.Errorf("invalid fleet configuration")}
 names:=map[string]bool{"Этот сервер":true}
 for _,pin:=range cfg.Controllers{if !validPin(pin){return fmt.Errorf("invalid controller pin")}}
 for _,p:=range cfg.Peers {
  if len(p.Name)>96||p.Name==""||names[p.Name]||p.Pin!=""&&!validPin(p.Pin){return fmt.Errorf("invalid peer name or pin")}
  names[p.Name]=true
  host,port,e:=net.SplitHostPort(p.Address)
  if e!=nil || host=="" || port=="" || strings.ContainsAny(p.Address,"/?#@% ") {return fmt.Errorf("invalid peer")}
 }
 cert,err:=tls.LoadX509KeyPair(root+"node.crt",root+"node.key")
 if err!=nil{return err}
 ca,err:=os.ReadFile(root+"ca.crt")
 pool:=x509.NewCertPool()
 if err!=nil || !pool.AppendCertsFromPEM(ca){return fmt.Errorf("invalid fleet CA")}
 base:=&tls.Config{Certificates:[]tls.Certificate{cert},RootCAs:pool,MinVersion:tls.VersionTLS13}
 s.fleet=fleetState{config:cfg,client:&http.Client{
  Timeout:4*time.Second,Transport:&http.Transport{TLSClientConfig:base,IdleConnTimeout:time.Minute},
  CheckRedirect:func(*http.Request,[]*http.Request)error{return http.ErrUseLastResponse},
 }}
 if cfg.Listen==""{return nil}
 host,_,err:=net.SplitHostPort(cfg.Listen)
 if ip:=net.ParseIP(host);err!=nil || ip==nil || !(ip.IsPrivate() || ip.IsLoopback()){return fmt.Errorf("private listener required")}
 serverTLS:=base.Clone()
 serverTLS.ClientAuth=tls.RequireAndVerifyClientCert
 serverTLS.ClientCAs=pool
 mux:=http.NewServeMux()
 if len(cfg.Controllers)>0{mux.HandleFunc("POST /v1/action",s.acceptFleet)}
 mux.HandleFunc("GET /v1/status",func(w http.ResponseWriter,r *http.Request){writeJSON(w,200,s.localEntry(r.Context()))})
 listener,err:=tls.Listen("tcp",cfg.Listen,serverTLS)
 if err!=nil{return err}
 srv:=http.Server{Handler:mux,ReadTimeout:5*time.Second,WriteTimeout:40*time.Second,IdleTimeout:30*time.Second}
 go srv.Serve(listener)
 return nil
}

func (s *server) fleetAPI(w http.ResponseWriter,r *http.Request){
 w.Header().Set("Cache-Control","no-store")
 writeJSON(w,200,s.fleetSnapshot(r.Context()))
}

func(s *server)fleetSnapshot(ctx context.Context)[]fleetEntry{
 entries:=make([]fleetEntry,len(s.fleet.config.Peers)+1)
 var group sync.WaitGroup
 for i,p:=range s.fleet.config.Peers {
  group.Add(1)
  go func(){
   defer group.Done()
   entry:=&entries[i+1];entry.Name=p.Name;entry.Managed=p.Pin!=""
   start:=time.Now()
   req,err:=http.NewRequestWithContext(ctx,"GET","https://"+p.Address+"/v1/status",nil)
   if err!=nil{return}
   res,err:=s.fleet.client.Do(req);if err!=nil{return};defer res.Body.Close()
   var v fleetEntry
   if res.StatusCode!=200 || json.NewDecoder(io.LimitReader(res.Body,4096)).Decode(&v)!=nil{return}
   v.Managed=p.Pin!=""&&hasPin(res.TLS,p.Pin);v.Name=p.Name;v.Latency=time.Since(start).Milliseconds();*entry=v
  }()
 }
 entries[0]=s.localEntry(ctx);group.Wait()
 return entries
}
