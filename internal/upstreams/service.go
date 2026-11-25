package upstreams

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

type Resolver interface { LookupIP(context.Context,string,string)([]net.IP,error) }
type PortScanner interface { ListeningPorts(context.Context)([]int,error) }
type netResolver struct{}
func(netResolver)LookupIP(ctx context.Context,network,host string)([]net.IP,error){return net.DefaultResolver.LookupIP(ctx,network,host)}
type ssScanner struct{}
func(ssScanner)ListeningPorts(ctx context.Context)([]int,error){
 out,err:=exec.CommandContext(ctx,"ss","-H","-ltn").Output();if err!=nil{return nil,fmt.Errorf("обнаружить TCP-порты через ss: %w",err)}
 seen:=map[int]bool{};var ports []int
 for _,line:=range strings.Split(string(out),"\n"){f:=strings.Fields(line);if len(f)<4{continue};local:=f[3];i:=strings.LastIndex(local,":");if i<0{continue};host:=strings.Trim(local[:i],"[]")
  if host!=""&&host!="*"&&host!="0.0.0.0"&&host!="::"&&host!="127.0.0.1"&&host!="::1"&&!strings.HasPrefix(host,"127."){continue}
  port,e:=strconv.Atoi(local[i+1:]);if e!=nil||port<1024||port>65535||reservedPort(port)||seen[port]{continue};seen[port]=true;ports=append(ports,port)
 }
 sort.Ints(ports);return ports,nil
}
type Candidate struct {
 Port int `json:"port"`
 URL string `json:"url"`
 HTTPStatus int `json:"http_status"`
 Healthy bool `json:"healthy"`
 Error string `json:"error,omitempty"`
}
type Upstream struct {
 ID string `json:"id"`
 Hostname string `json:"hostname"`
 Port int `json:"port"`
 TargetURL string `json:"target_url"`
 Status string `json:"status"`
 HTTPStatus int `json:"http_status"`
 ExpectedIPs []string `json:"expected_ips"`
 ResolvedIPs []string `json:"resolved_ips"`
 CreatedAt string `json:"created_at"`
 UpdatedAt string `json:"updated_at"`
}
type Service struct{db *sql.DB;resolver Resolver;scanner PortScanner;client *http.Client}
var domainLabel=regexp.MustCompile("^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$")
func New(db *sql.DB,r Resolver)*Service{if r==nil{r=netResolver{}};return &Service{db:db,resolver:r,scanner:ssScanner{},client:&http.Client{Timeout:3*time.Second,Transport:&http.Transport{Proxy:nil}}}}
func(s *Service)Discover(ctx context.Context)([]Candidate,error){
 ports,e:=s.scanner.ListeningPorts(ctx);if e!=nil{return nil,e};seen:=map[int]bool{};out:=make([]Candidate,0)
 for _,p:=range ports{if p<1024||p>65535||reservedPort(p)||seen[p]{continue};seen[p]=true;c:=Candidate{Port:p,URL:fmt.Sprintf("http://127.0.0.1:%d",p)};status,err:=s.checkHTTP(ctx,p);if err!=nil{c.Error=err.Error()}else{c.HTTPStatus=status;c.Healthy=status<500};out=append(out,c)}
 sort.Slice(out,func(i,j int)bool{return out[i].Port<out[j].Port});return out,nil
}
func(s *Service)Add(ctx context.Context,host string,port int,expectedIPs []string)(Upstream,error){
 host=strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host),"."));if e:=validateDomain(host);e!=nil{return Upstream{},e}
 if port<1024||port>65535||reservedPort(port){return Upstream{},fmt.Errorf("порт локального HTTP-приложения должен быть от 1024 до 65535 и не должен быть системным")}
 expected,set,e:=normalizeIPs(expectedIPs);if e!=nil{return Upstream{},e};resolved,e:=s.resolve(ctx,host,set);if e!=nil{return Upstream{},e}
 status,e:=s.checkHTTP(ctx,port);if e!=nil{return Upstream{},fmt.Errorf("локальное приложение http://127.0.0.1:%d не отвечает по HTTP: %w",port,e)}
 b:=make([]byte,16);if _,e=rand.Read(b);e!=nil{return Upstream{},e};id:=hex.EncodeToString(b);now:=time.Now().UTC().Format(time.RFC3339Nano)
 ex,_:=json.Marshal(expected);re,_:=json.Marshal(resolved);state:="healthy";if status>=500{state="unhealthy"}
 tx,e:=s.db.Begin();if e!=nil{return Upstream{},e};defer tx.Rollback()
 var conflict string;e=tx.QueryRow("SELECT name FROM domain_names WHERE name=? COLLATE NOCASE",host).Scan(&conflict);if e==nil{return Upstream{},fmt.Errorf("домен %s уже занят доменным профилем",host)};if e!=sql.ErrNoRows{return Upstream{},e}
 _,e=tx.Exec("INSERT INTO public_upstreams(id,hostname,port,expected_ips,resolved_ips,status,http_status,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?)",id,host,port,string(ex),string(re),state,status,now,now);if e!=nil{return Upstream{},fmt.Errorf("добавить public_upstream: %w",e)}
 if e=tx.Commit();e!=nil{return Upstream{},e}
 return Upstream{ID:id,Hostname:host,Port:port,TargetURL:fmt.Sprintf("http://127.0.0.1:%d",port),Status:state,HTTPStatus:status,ExpectedIPs:expected,ResolvedIPs:resolved,CreatedAt:now,UpdatedAt:now},nil
}
func(s *Service)List()([]Upstream,error){
 rows,e:=s.db.Query("SELECT id,hostname,port,expected_ips,resolved_ips,status,http_status,created_at,updated_at FROM public_upstreams ORDER BY created_at DESC");if e!=nil{return nil,e};defer rows.Close();out:=make([]Upstream,0)
 for rows.Next(){var x Upstream;var ex,re string;if e:=rows.Scan(&x.ID,&x.Hostname,&x.Port,&ex,&re,&x.Status,&x.HTTPStatus,&x.CreatedAt,&x.UpdatedAt);e!=nil{return nil,e};if e:=json.Unmarshal([]byte(ex),&x.ExpectedIPs);e!=nil{return nil,e};if e:=json.Unmarshal([]byte(re),&x.ResolvedIPs);e!=nil{return nil,e};x.TargetURL=fmt.Sprintf("http://127.0.0.1:%d",x.Port);out=append(out,x)}
 return out,rows.Err()
}
func(s *Service)Get(id string)(Upstream,error){
 var x Upstream;var ex,re string;e:=s.db.QueryRow("SELECT id,hostname,port,expected_ips,resolved_ips,status,http_status,created_at,updated_at FROM public_upstreams WHERE id=?",id).Scan(&x.ID,&x.Hostname,&x.Port,&ex,&re,&x.Status,&x.HTTPStatus,&x.CreatedAt,&x.UpdatedAt)
 if e==sql.ErrNoRows{return Upstream{},fmt.Errorf("public_upstream не найден")};if e!=nil{return Upstream{},e};if e=json.Unmarshal([]byte(ex),&x.ExpectedIPs);e!=nil{return Upstream{},e};if e=json.Unmarshal([]byte(re),&x.ResolvedIPs);e!=nil{return Upstream{},e};x.TargetURL=fmt.Sprintf("http://127.0.0.1:%d",x.Port);return x,nil
}
func(s *Service)Delete(id string)(Upstream,error){x,e:=s.Get(id);if e!=nil{return Upstream{},e};res,e:=s.db.Exec("DELETE FROM public_upstreams WHERE id=?",id);if e!=nil{return Upstream{},e};n,e:=res.RowsAffected();if e!=nil{return Upstream{},e};if n==0{return Upstream{},fmt.Errorf("public_upstream не найден")};return x,nil}
func(s *Service)Restore(x Upstream)error{ex,_:=json.Marshal(x.ExpectedIPs);re,_:=json.Marshal(x.ResolvedIPs);_,e:=s.db.Exec("INSERT INTO public_upstreams(id,hostname,port,expected_ips,resolved_ips,status,http_status,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?)",x.ID,x.Hostname,x.Port,string(ex),string(re),x.Status,x.HTTPStatus,x.CreatedAt,x.UpdatedAt);return e}
func(s *Service)resolve(ctx context.Context,host string,expected map[string]bool)([]string,error){
 ips,e:=s.resolver.LookupIP(ctx,"ip",host);if e!=nil{return nil,fmt.Errorf("DNS lookup %s: %w",host,e)};if len(ips)==0{return nil,fmt.Errorf("DNS не вернул A/AAAA записи для %s",host)}
 seen:=map[string]bool{};var out []string;for _,ip:=range ips{if ip==nil{continue};v:=ip.String();if !expected[v]{return nil,fmt.Errorf("DNS %s возвращает %s, адрес не входит в IP сервера",host,v)};if !seen[v]{seen[v]=true;out=append(out,v)}};if len(out)==0{return nil,fmt.Errorf("DNS не вернул корректных IP для %s",host)};sort.Strings(out);return out,nil
}
func(s *Service)checkHTTP(ctx context.Context,port int)(int,error){req,e:=http.NewRequestWithContext(ctx,http.MethodGet,fmt.Sprintf("http://127.0.0.1:%d/",port),nil);if e!=nil{return 0,e};resp,e:=s.client.Do(req);if e!=nil{return 0,e};defer resp.Body.Close();return resp.StatusCode,nil}
func normalizeIPs(values []string)([]string,map[string]bool,error){if len(values)==0{return nil,nil,fmt.Errorf("укажите ожидаемые IPv4/IPv6 адреса сервера")};seen:=map[string]bool{};var out []string;for _,v:=range values{ip:=net.ParseIP(strings.TrimSpace(v));if ip==nil{return nil,nil,fmt.Errorf("некорректный IP адрес %q",v)};v=ip.String();if !seen[v]{seen[v]=true;out=append(out,v)}};sort.Strings(out);return out,seen,nil}
func validateDomain(v string)error{if v==""||len(v)>253||!strings.Contains(v,".")||net.ParseIP(v)!=nil{return fmt.Errorf("ожидалось полное DNS-имя")};for _,l:=range strings.Split(v,"."){if !domainLabel.MatchString(l){return fmt.Errorf("недопустимое DNS-имя")}};return nil}
func reservedPort(p int)bool{switch p{case 22,80,443,2019,8787:return true;default:return false}}
