package forwardproxy

import (
 "strings"
 "time"
)

func expiredActivation(first int64,days int,now int64)bool{
 return first>0 && days>0 && now>=first+int64(days)*86400
}

func allowIP(active map[string]int64,ip string,limit int)bool{
 if limit<=0{return true}
 if ip==""{return false}
 unique:=map[string]bool{}
 for key,n:=range active{
  if n<=0{continue}
  addr,_,_:=strings.Cut(key,"\x00")
  if addr==ip{return true}
  unique[addr]=true
 }
 return len(unique)<limit
}

// Reserve time against one timeline per account and direction. Waiting
// happens outside the quota and traffic locks, including on parallel streams.
func (c *trafficCounter) pace(now time.Time,n,mbps int,upload bool)time.Duration{
 if n<=0||mbps<=0{return 0}
 c.mu.Lock()
 defer c.mu.Unlock()
 next:=&c.nextDown
 if upload{next=&c.nextUp}
 if next.Before(now){*next=now}
 *next=next.Add(time.Duration(int64(n)*8000/int64(mbps)))
 return next.Sub(now)
}

func (s *accountingStore) revokeExpired(){
 s.authMu.RLock()
 names:=map[string]bool{}
 for q:=range s.sessions{names[q.username]=true}
 s.authMu.RUnlock()
 for name:=range names{
  p,err:=s.policy(s.policyPath,name)
  names[name]=err!=nil
  if p.TrafficLimitBytes>0{
   if raw,ok:=s.counters.Load(name);ok{
    c:=raw.(*trafficCounter)
    c.mu.Lock()
    names[name]=names[name]||c.used>=p.TrafficLimitBytes
    c.mu.Unlock()
   }
  }
 }
 s.authMu.Lock()
 defer s.authMu.Unlock()
 for q:=range s.sessions{
  if names[q.username]&&q.revoked!=nil{select{case <-q.revoked:default:close(q.revoked)}}
 }
}
