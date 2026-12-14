package main

import (
 "net/http"
 "net/netip"
 "strings"
 "sync"
 "time"
)

// Independent budgets keep public traffic from exhausting administrative slots.
type requestClass int
const (
 requestLogin requestClass=iota
 requestAnonymous
 requestRead
 requestWrite
 requestPublic
 requestAssets
 requestDecoy
 requestClassCount
)
type requestPolicy struct{ipRate,ipBurst,globalRate,globalBurst float64;parallel int}
var requestPolicies=[requestClassCount]requestPolicy{
 {12,12,60,24,4},
 {60,60,240,100,8},
 {240,60,1200,160,16},
 {60,30,240,60,8},
 {120,40,600,100,12},
 {240,80,1200,240,24},
 // Bound memory use for large authenticated HTML uploads and reads.
 {60,12,120,24,1},
}
const maxRateClients=4096
type requestBucket struct{tokens float64;last time.Time}
func(b *requestBucket)refill(now time.Time,rate,burst float64){
 if b.last.IsZero(){b.tokens=burst;b.last=now;return}
 elapsed:=now.Sub(b.last).Seconds()
 if elapsed>0{b.tokens+=elapsed*rate/60;if b.tokens>burst{b.tokens=burst};b.last=now}
}
type classBudget struct{
 global requestBucket
 clients map[string]requestBucket
 lastSweep time.Time
 active int
}
type requestGuard struct{mu sync.Mutex;classes [requestClassCount]classBudget}
func(g *requestGuard)admit(c requestClass,key string,now time.Time)(func(),int){
 p:=requestPolicies[c]
 g.mu.Lock()
 b:=&g.classes[c]
 if b.active>=p.parallel{g.mu.Unlock();return nil,http.StatusServiceUnavailable}
 b.global.refill(now,p.globalRate,p.globalBurst)
 if b.global.tokens<1{g.mu.Unlock();return nil,http.StatusTooManyRequests}
 if b.clients==nil{b.clients=make(map[string]requestBucket)}
 if b.lastSweep.IsZero()||now.Sub(b.lastSweep)>=time.Minute{
  for k,v:=range b.clients{if now.Sub(v.last)>=10*time.Minute{delete(b.clients,k)}}
  b.lastSweep=now
 }
 local,exists:=b.clients[key]
 if !exists&&len(b.clients)>=maxRateClients{g.mu.Unlock();return nil,http.StatusTooManyRequests}
 local.refill(now,p.ipRate,p.ipBurst)
 if local.tokens<1{b.clients[key]=local;g.mu.Unlock();return nil,http.StatusTooManyRequests}
 local.tokens--;b.clients[key]=local;b.global.tokens--;b.active++
 g.mu.Unlock()
 return func(){g.mu.Lock();b.active--;g.mu.Unlock()},0
}
func requestIPKey(r *http.Request)string{
 ip,err:=netip.ParseAddr(clientIP(r))
 if err!=nil{return "unknown"}
 ip=ip.Unmap().WithZone("")
 if ip.Is6(){return netip.PrefixFrom(ip,64).Masked().String()}
 return ip.String()
}
func(s *server)classifyRequest(r *http.Request)requestClass{
 path:=r.URL.Path
 if path=="/api/login"{return requestLogin}
 if strings.HasPrefix(path,"/sub/")||strings.HasPrefix(path,"/geo/"){return requestPublic}
 if strings.HasPrefix(path,"/assets/")||path=="/"||path=="/login"||path=="/api/health"{return requestAssets}
 if strings.HasPrefix(path,"/api/"){
  if _,_,ok:=s.auth.session(r);ok{
   if path=="/api/decoy"||path=="/api/decoy/update"{return requestDecoy}
   if r.Method==http.MethodGet||r.Method==http.MethodHead{return requestRead}
   return requestWrite
  }
 }
 return requestAnonymous
}
func(s *server)protectHTTP(next http.Handler)http.Handler{
 return http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  class:=s.classifyRequest(r)
  done,status:=s.requestGuard.admit(class,requestIPKey(r),time.Now())
  if status!=0{
   w.Header().Set("Retry-After","5")
   http.Error(w,http.StatusText(status),status);return
  }
  defer done()
  // Browser metadata is defense in depth, not a substitute for CSRF.
  if strings.HasPrefix(r.URL.Path,"/api/")&&r.URL.Path!="/api/health"{
   site:=r.Header.Get("Sec-Fetch-Site")
   if site=="cross-site"||site=="same-site"||r.Header.Get("Origin")=="null"{
    http.Error(w,"cross-origin API request denied",http.StatusForbidden);return
   }
  }
  if r.Method!=http.MethodGet&&r.Method!=http.MethodHead{
   limit:=int64(64*1024)
   if r.URL.Path=="/api/login"{limit=4096}
   if r.URL.Path=="/api/decoy/update"{limit=decoyBodyLimit(r)}
   if r.ContentLength>limit{http.Error(w,"request body too large",http.StatusRequestEntityTooLarge);return}
   r.Body=http.MaxBytesReader(w,r.Body,limit)
  }
  next.ServeHTTP(w,r)
 })
}
