package upstreams

import (
	"context"
	"database/sql"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

type testResolver struct{ips []net.IP;err error}
func(r testResolver)LookupIP(context.Context,string,string)([]net.IP,error){return r.ips,r.err}
type testScanner struct{ports []int;err error}
func(s testScanner)ListeningPorts(context.Context)([]int,error){return s.ports,s.err}
func testService(t *testing.T,r Resolver,scanner PortScanner)*Service{
 t.Helper();db,e:=sql.Open("sqlite3",":memory:");if e!=nil{t.Fatal(e)};db.SetMaxOpenConns(1);t.Cleanup(func(){_ = db.Close()})
 _,e=db.Exec("CREATE TABLE domain_names(name TEXT PRIMARY KEY COLLATE NOCASE,profile_id TEXT NOT NULL); CREATE TABLE public_upstreams(id TEXT PRIMARY KEY,hostname TEXT NOT NULL UNIQUE,port INTEGER NOT NULL,expected_ips TEXT NOT NULL,resolved_ips TEXT NOT NULL,status TEXT NOT NULL,http_status INTEGER NOT NULL,created_at TEXT NOT NULL,updated_at TEXT NOT NULL);");if e!=nil{t.Fatal(e)}
 return &Service{db:db,resolver:r,scanner:scanner,client:&http.Client{Timeout:2*time.Second,Transport:&http.Transport{Proxy:nil}}}
}
func TestDiscoverFindsHTTPPortsAndDeduplicates(t *testing.T){
 server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){w.WriteHeader(http.StatusOK)}));defer server.Close()
 _,p,_:=net.SplitHostPort(server.Listener.Addr().String());port,_:=strconv.Atoi(p)
 s:=testService(t,nil,testScanner{ports:[]int{port,port,80,443,22}})
 got,e:=s.Discover(context.Background());if e!=nil{t.Fatal(e)}
 if len(got)!=1||got[0].Port!=port||got[0].HTTPStatus!=200||!got[0].Healthy{t.Fatalf("unexpected candidates: %+v",got)}
}
func TestAddValidatesDNSHTTPAndPersists(t *testing.T){
 server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){w.WriteHeader(http.StatusNoContent)}));defer server.Close()
 _,p,_:=net.SplitHostPort(server.Listener.Addr().String());port,_:=strconv.Atoi(p)
 s:=testService(t,testResolver{ips:[]net.IP{net.ParseIP("192.0.2.10")}},testScanner{})
 item,e:=s.Add(context.Background(),"app.example.com",port,[]string{"192.0.2.10"});if e!=nil{t.Fatal(e)}
 if item.Status!="healthy"||item.HTTPStatus!=204||item.TargetURL!="http://127.0.0.1:"+p{t.Fatalf("unexpected upstream: %+v",item)}
 list,e:=s.List();if e!=nil||len(list)!=1||list[0].ID!=item.ID{t.Fatalf("list: %+v %v",list,e)}
 deleted,e:=s.Delete(item.ID);if e!=nil||deleted.ID!=item.ID{t.Fatalf("delete: %+v %v",deleted,e)}
 if _,e=s.Get(item.ID);e==nil{t.Fatal("deleted upstream still exists")}
}
func TestAddRejectsDNSMismatchAndUnhealthySocket(t *testing.T){
 s:=testService(t,testResolver{ips:[]net.IP{net.ParseIP("203.0.113.10")}},testScanner{})
 if _,e:=s.Add(context.Background(),"app.example.com",3000,[]string{"192.0.2.10"});e==nil{t.Fatal("DNS mismatch accepted")}
 s.resolver=testResolver{ips:[]net.IP{net.ParseIP("192.0.2.10")}}
 l,e:=net.Listen("tcp","127.0.0.1:0");if e!=nil{t.Fatal(e)};_,p,_:=net.SplitHostPort(l.Addr().String());port,_:=strconv.Atoi(p);_ = l.Close()
 if _,e:=s.Add(context.Background(),"app.example.com",port,[]string{"192.0.2.10"});e==nil{t.Fatal("unreachable HTTP upstream accepted")}
}
func TestAddRejectsDomainAlreadyUsedByProxyProfile(t *testing.T){
 server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){w.WriteHeader(http.StatusOK)}));defer server.Close()
 _,p,_:=net.SplitHostPort(server.Listener.Addr().String());port,_:=strconv.Atoi(p)
 s:=testService(t,testResolver{ips:[]net.IP{net.ParseIP("192.0.2.10")}},testScanner{})
 if _,e:=s.db.Exec("INSERT INTO domain_names(name,profile_id) VALUES(?,?)","app.example.com","profile");e!=nil{t.Fatal(e)}
 if _,e:=s.Add(context.Background(),"app.example.com",port,[]string{"192.0.2.10"});e==nil{t.Fatal("domain collision accepted")}
}
func TestDiscoverPropagatesScannerError(t *testing.T){s:=testService(t,nil,testScanner{err:errors.New("ss unavailable")});if _,e:=s.Discover(context.Background());e==nil{t.Fatal("scanner error ignored")}}

func TestEmptyDiscoveryAndListReturnEmptySlices(t *testing.T){
 s:=testService(t,nil,testScanner{})
 candidates,err:=s.Discover(context.Background());if err!=nil{t.Fatal(err)}
 if candidates==nil||len(candidates)!=0{t.Fatalf("empty discovery should be an empty slice: %#v",candidates)}
 items,err:=s.List();if err!=nil{t.Fatal(err)}
 if items==nil||len(items)!=0{t.Fatalf("empty list should be an empty slice: %#v",items)}
}
