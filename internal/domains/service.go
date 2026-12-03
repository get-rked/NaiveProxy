package domains
import("context";"crypto/rand";"database/sql";"encoding/hex";"encoding/json";"fmt";"net";"regexp";"strings";"time")
type Resolver interface{LookupIP(context.Context,string,string)([]net.IP,error)}
type netResolver struct{}
func(netResolver)LookupIP(ctx context.Context,n,h string)([]net.IP,error){return net.DefaultResolver.LookupIP(ctx,n,h)}
type Profile struct{
 ID string `json:"id"`
 Hostname string `json:"hostname"`
 ProbeDomain string `json:"probe_domain"`
 CarrierMode string `json:"carrier_mode"`
 ExpectedIPs []string `json:"expected_ips"`
 ResolvedIPs []string `json:"resolved_ips"`
 ProbeResolvedIPs []string `json:"probe_resolved_ips"`
 Status string `json:"status"`
 CreatedAt string `json:"created_at"`
 UpdatedAt string `json:"updated_at"`
}
type Service struct{db *sql.DB;resolver Resolver}
var labelPattern=regexp.MustCompile("^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$")
func New(db *sql.DB,r Resolver)*Service{if r==nil{r=netResolver{}};return &Service{db,r}}
func(s *Service)Validate(ctx context.Context,host,probe string,expected []string)(Profile,error){return s.ValidateWithCarrier(ctx,host,probe,expected,"https")}
func(s *Service)ValidateWithCarrier(ctx context.Context,host,probe string,expected []string,carrier string)(Profile,error){
 host=strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host),"."));probe=strings.ToLower(strings.TrimSuffix(strings.TrimSpace(probe),"."))
 carrier=strings.ToLower(strings.TrimSpace(carrier));if carrier==""{carrier="https"};if !validCarrierMode(carrier){return Profile{},fmt.Errorf("carrier mode должен быть https, quic или both")}
 if e:=validDomain(host);e!=nil{return Profile{},fmt.Errorf("домен подключения: %w",e)};if e:=validDomain(probe);e!=nil{return Profile{},fmt.Errorf("probe-домен: %w",e)};if host==probe{return Profile{},fmt.Errorf("домен подключения и probe-домен должны различаться")}
 if len(expected)==0{return Profile{},fmt.Errorf("укажите ожидаемые IP сервера")}
 set:=map[string]bool{};exp:=make([]string,0,len(expected))
 for _,v:=range expected{ip:=net.ParseIP(strings.TrimSpace(v));if ip==nil{return Profile{},fmt.Errorf("некорректный ожидаемый IP %q",v)};v=ip.String();if !set[v]{set[v]=true;exp=append(exp,v)}}
 resolved,e:=s.resolve(ctx,host,set);if e!=nil{return Profile{},fmt.Errorf("домен подключения: %w",e)}
 probeResolved,e:=s.resolve(ctx,probe,set);if e!=nil{return Profile{},fmt.Errorf("probe-домен: %w",e)}
 return Profile{Hostname:host,ProbeDomain:probe,CarrierMode:carrier,ExpectedIPs:exp,ResolvedIPs:resolved,ProbeResolvedIPs:probeResolved,Status:"ready"},nil
}
func(s *Service)resolve(ctx context.Context,host string,expected map[string]bool)([]string,error){
 ips,e:=s.resolver.LookupIP(ctx,"ip",host);if e!=nil{return nil,fmt.Errorf("DNS lookup %s: %w",host,e)};if len(ips)==0{return nil,fmt.Errorf("DNS не вернул A/AAAA записи для %s",host)}
 seen:=map[string]bool{};out:=make([]string,0,len(ips))
 for _,ip:=range ips{if ip==nil{continue};v:=ip.String();if !seen[v]{seen[v]=true;out=append(out,v)};if !expected[v]{return nil,fmt.Errorf("DNS %s возвращает %s, адрес не входит в IP сервера",host,v)}}
 if len(out)==0{return nil,fmt.Errorf("DNS не вернул корректных IP для %s",host)};return out,nil
}
func(s *Service)Add(ctx context.Context,host,probe string,expected []string)(Profile,error){return s.AddWithCarrier(ctx,host,probe,expected,"https")}
func(s *Service)AddWithCarrier(ctx context.Context,host,probe string,expected []string,carrier string)(Profile,error){
 p,e:=s.ValidateWithCarrier(ctx,host,probe,expected,carrier);if e!=nil{return Profile{},e}
 var existingID string
 if lookupErr:=s.db.QueryRow("SELECT id FROM domain_profiles WHERE hostname=? COLLATE NOCASE",p.Hostname).Scan(&existingID);lookupErr==nil{return Profile{},fmt.Errorf("домен %s уже добавлен в профиль %s",p.Hostname,existingID)}else if lookupErr!=sql.ErrNoRows{return Profile{},lookupErr}
 b:=make([]byte,16);if _,e:=rand.Read(b);e!=nil{return Profile{},e}
 p.ID=hex.EncodeToString(b);now:=time.Now().UTC().Format(time.RFC3339Nano);p.CreatedAt=now;p.UpdatedAt=now
 ex,_:=json.Marshal(p.ExpectedIPs);re,_:=json.Marshal(p.ResolvedIPs);pr,_:=json.Marshal(p.ProbeResolvedIPs)
 tx,e:=s.db.Begin();if e!=nil{return Profile{},e}
 defer tx.Rollback()
 _,e=tx.Exec("INSERT INTO domain_profiles(id,hostname,probe_domain,carrier_mode,expected_ips,resolved_ips,probe_resolved_ips,status,created_at,updated_at) VALUES(?,?,?,?,?,?,?,'ready',?,?)",p.ID,p.Hostname,p.ProbeDomain,p.CarrierMode,string(ex),string(re),string(pr),now,now)
 if e!=nil{return Profile{},fmt.Errorf("сохранить домен: %w",e)}
 for _,name:=range []string{p.Hostname,p.ProbeDomain}{
  if _,e=tx.Exec("INSERT INTO domain_names(name,profile_id) VALUES(?,?)",name,p.ID);e!=nil{return Profile{},fmt.Errorf("имя %s уже используется другим доменным профилем",name)}
 }
 if e=tx.Commit();e!=nil{return Profile{},fmt.Errorf("зафиксировать доменный профиль: %w",e)}
 return p,nil
}
// EnsureWithCarrier makes installer domain provisioning idempotent. An existing
// profile with the same primary hostname keeps its ID and is updated atomically.
func(s *Service)EnsureWithCarrier(ctx context.Context,host,probe string,expected []string,carrier string)(Profile,error){
 p,err:=s.ValidateWithCarrier(ctx,host,probe,expected,carrier)
 if err!=nil{return Profile{},err}
 var id string
 err=s.db.QueryRow("SELECT id FROM domain_profiles WHERE hostname=? COLLATE NOCASE",p.Hostname).Scan(&id)
 if err==sql.ErrNoRows{return s.AddWithCarrier(ctx,p.Hostname,p.ProbeDomain,p.ExpectedIPs,p.CarrierMode)}
 if err!=nil{return Profile{},err}
 p.ID=id
 now:=time.Now().UTC().Format(time.RFC3339Nano)
 var created string
 if err=s.db.QueryRow("SELECT created_at FROM domain_profiles WHERE id=?",id).Scan(&created);err!=nil{return Profile{},err}
 p.CreatedAt=created;p.UpdatedAt=now
 ex,_:=json.Marshal(p.ExpectedIPs);re,_:=json.Marshal(p.ResolvedIPs);pr,_:=json.Marshal(p.ProbeResolvedIPs)
 tx,err:=s.db.Begin();if err!=nil{return Profile{},err};defer tx.Rollback()
 if _,err=tx.Exec("DELETE FROM domain_names WHERE profile_id=?",id);err!=nil{return Profile{},err}
 for _,name:=range []string{p.Hostname,p.ProbeDomain}{
  if _,err=tx.Exec("INSERT INTO domain_names(name,profile_id) VALUES(?,?)",name,id);err!=nil{
   return Profile{},fmt.Errorf("домен %s уже используется другим профилем: %w",name,err)
  }
 }
 _,err=tx.Exec("UPDATE domain_profiles SET hostname=?,probe_domain=?,carrier_mode=?,expected_ips=?,resolved_ips=?,probe_resolved_ips=?,status='ready',updated_at=? WHERE id=?",p.Hostname,p.ProbeDomain,p.CarrierMode,string(ex),string(re),string(pr),now,id)
 if err!=nil{return Profile{},fmt.Errorf("обновить доменный профиль: %w",err)}
 if err=tx.Commit();err!=nil{return Profile{},fmt.Errorf("зафиксировать доменный профиль: %w",err)}
 return p,nil
}

func(s *Service)List()([]Profile,error){rows,e:=s.db.Query("SELECT id,hostname,probe_domain,carrier_mode,expected_ips,resolved_ips,probe_resolved_ips,status,created_at,updated_at FROM domain_profiles ORDER BY created_at DESC");if e!=nil{return nil,e};defer rows.Close();out:=make([]Profile,0);for rows.Next(){var p Profile;var ex,re,pr string;if e:=rows.Scan(&p.ID,&p.Hostname,&p.ProbeDomain,&p.CarrierMode,&ex,&re,&pr,&p.Status,&p.CreatedAt,&p.UpdatedAt);e!=nil{return nil,e};if e:=json.Unmarshal([]byte(ex),&p.ExpectedIPs);e!=nil{return nil,e};if e:=json.Unmarshal([]byte(re),&p.ResolvedIPs);e!=nil{return nil,e};if e:=json.Unmarshal([]byte(pr),&p.ProbeResolvedIPs);e!=nil{return nil,e};out=append(out,p)};return out,rows.Err()}
func(s *Service)Delete(id string)error{tx,e:=s.db.Begin();if e!=nil{return e};defer tx.Rollback();if _,e=tx.Exec("DELETE FROM domain_names WHERE profile_id=?",id);e!=nil{return e};r,e:=tx.Exec("DELETE FROM domain_profiles WHERE id=?",id);if e!=nil{return e};n,e:=r.RowsAffected();if e!=nil{return e};if n==0{return fmt.Errorf("профиль домена не найден")};return tx.Commit()}
func validDomain(v string)error{if v==""||len(v)>253||!strings.Contains(v,".")||net.ParseIP(v)!=nil{return fmt.Errorf("ожидалось полное DNS-имя")};for _,l:=range strings.Split(v,"."){if !labelPattern.MatchString(l){return fmt.Errorf("недопустимое DNS-имя")}};return nil}

func(s *Service)Get(id string)(Profile,error){
 var p Profile;var expected,resolved,probeResolved string
 err:=s.db.QueryRow("SELECT id,hostname,probe_domain,carrier_mode,expected_ips,resolved_ips,probe_resolved_ips,status,created_at,updated_at FROM domain_profiles WHERE id=?",id).Scan(&p.ID,&p.Hostname,&p.ProbeDomain,&p.CarrierMode,&expected,&resolved,&probeResolved,&p.Status,&p.CreatedAt,&p.UpdatedAt)
 if err==sql.ErrNoRows{return Profile{},fmt.Errorf("профиль домена не найден")};if err!=nil{return Profile{},err}
 if err:=json.Unmarshal([]byte(expected),&p.ExpectedIPs);err!=nil{return Profile{},err};if err:=json.Unmarshal([]byte(resolved),&p.ResolvedIPs);err!=nil{return Profile{},err};if err:=json.Unmarshal([]byte(probeResolved),&p.ProbeResolvedIPs);err!=nil{return Profile{},err};return p,nil
}

func validCarrierMode(value string)bool{return value=="https"||value=="quic"||value=="both"}
