package domains
import("context";"crypto/rand";"database/sql";"encoding/hex";"encoding/json";"fmt";"net";"regexp";"strings";"time")
type Resolver interface{LookupIP(context.Context,string,string)([]net.IP,error)}
type netResolver struct{}
func(netResolver)LookupIP(ctx context.Context,n,h string)([]net.IP,error){return net.DefaultResolver.LookupIP(ctx,n,h)}
type Profile struct{
 ID string `json:"id"`
 Hostname string `json:"hostname"`
 ProbeDomain string `json:"probe_domain"`
 ExpectedIPs []string `json:"expected_ips"`
 ResolvedIPs []string `json:"resolved_ips"`
 Status string `json:"status"`
 CreatedAt string `json:"created_at"`
 UpdatedAt string `json:"updated_at"`
}
type Service struct{db *sql.DB;resolver Resolver}
var labelPattern=regexp.MustCompile("^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$")
func New(db *sql.DB,r Resolver)*Service{if r==nil{r=netResolver{}};return &Service{db,r}}
func(s *Service)Validate(ctx context.Context,host,probe string,expected []string)(Profile,error){
 host=strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host),"."));probe=strings.ToLower(strings.TrimSuffix(strings.TrimSpace(probe),"."))
 if e:=validDomain(host);e!=nil{return Profile{},fmt.Errorf("домен подключения: %w",e)};if e:=validDomain(probe);e!=nil{return Profile{},fmt.Errorf("probe-домен: %w",e)}
 if len(expected)==0{return Profile{},fmt.Errorf("укажите ожидаемые IP сервера")}
 set:=map[string]bool{};exp:=make([]string,0,len(expected))
 for _,v:=range expected{ip:=net.ParseIP(strings.TrimSpace(v));if ip==nil{return Profile{},fmt.Errorf("некорректный ожидаемый IP %q",v)};v=ip.String();if !set[v]{set[v]=true;exp=append(exp,v)}}
 ips,e:=s.resolver.LookupIP(ctx,"ip",host);if e!=nil{return Profile{},fmt.Errorf("DNS lookup %s: %w",host,e)};if len(ips)==0{return Profile{},fmt.Errorf("DNS не вернул A/AAAA записи")}
 resolvedSet:=map[string]bool{};resolved:=make([]string,0,len(ips))
 for _,ip:=range ips{if ip==nil{continue};v:=ip.String();if !resolvedSet[v]{resolvedSet[v]=true;resolved=append(resolved,v)};if !set[v]{return Profile{},fmt.Errorf("DNS %s возвращает %s, адрес не входит в IP сервера",host,v)}}
 if len(resolved)==0{return Profile{},fmt.Errorf("DNS не вернул корректных IP")}
 return Profile{Hostname:host,ProbeDomain:probe,ExpectedIPs:exp,ResolvedIPs:resolved,Status:"ready"},nil
}
func(s *Service)Add(ctx context.Context,host,probe string,expected []string)(Profile,error){
 p,e:=s.Validate(ctx,host,probe,expected);if e!=nil{return Profile{},e};b:=make([]byte,16);if _,e:=rand.Read(b);e!=nil{return Profile{},e};p.ID=hex.EncodeToString(b);now:=time.Now().UTC().Format(time.RFC3339Nano);p.CreatedAt=now;p.UpdatedAt=now
 ex,_:=json.Marshal(p.ExpectedIPs);re,_:=json.Marshal(p.ResolvedIPs);_,e=s.db.Exec("INSERT INTO domain_profiles(id,hostname,probe_domain,expected_ips,resolved_ips,status,created_at,updated_at) VALUES(?,?,?,?,?,'ready',?,?)",p.ID,p.Hostname,p.ProbeDomain,string(ex),string(re),now,now);if e!=nil{return Profile{},fmt.Errorf("сохранить домен: %w",e)};return p,nil
}
func(s *Service)List()([]Profile,error){rows,e:=s.db.Query("SELECT id,hostname,probe_domain,expected_ips,resolved_ips,status,created_at,updated_at FROM domain_profiles ORDER BY created_at DESC");if e!=nil{return nil,e};defer rows.Close();out:=make([]Profile,0);for rows.Next(){var p Profile;var ex,re string;if e:=rows.Scan(&p.ID,&p.Hostname,&p.ProbeDomain,&ex,&re,&p.Status,&p.CreatedAt,&p.UpdatedAt);e!=nil{return nil,e};if e:=json.Unmarshal([]byte(ex),&p.ExpectedIPs);e!=nil{return nil,e};if e:=json.Unmarshal([]byte(re),&p.ResolvedIPs);e!=nil{return nil,e};out=append(out,p)};return out,rows.Err()}
func(s *Service)Delete(id string)error{r,e:=s.db.Exec("DELETE FROM domain_profiles WHERE id=?",id);if e!=nil{return e};n,e:=r.RowsAffected();if e!=nil{return e};if n==0{return fmt.Errorf("профиль домена не найден")};return nil}
func validDomain(v string)error{if v==""||len(v)>253||!strings.Contains(v,".")||net.ParseIP(v)!=nil{return fmt.Errorf("ожидалось полное DNS-имя")};for _,l:=range strings.Split(v,"."){if !labelPattern.MatchString(l){return fmt.Errorf("недопустимое DNS-имя")}};return nil}
