package forwardproxy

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
