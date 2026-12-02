package users

import (
 "database/sql"
 "encoding/base64"
 "net/url"
 "strings"
 "testing"

 _ "github.com/mattn/go-sqlite3"
 "github.com/get-rked/NaiveProxy/internal/database"
 "github.com/get-rked/NaiveProxy/internal/secretstore"
)

func TestProxyURLForShadowrocketUsesHTTP2AndUoT(t *testing.T) {
 db,err:=sql.Open("sqlite3",":memory:")
 if err!=nil { t.Fatal(err) }
 defer db.Close()
 if err=database.Migrate(db);err!=nil { t.Fatal(err) }
 secrets,err:=secretstore.Open(t.TempDir()+"/manager.key")
 if err!=nil { t.Fatal(err) }
 service:=New(db,secrets)
 created,err:=service.Create("alice","LongEnoughPassword123","",0)
 if err!=nil { t.Fatal(err) }
 link,err:=service.ProxyURLForShadowrocket(created.ID,"proxy.example.com")
 if err!=nil { t.Fatal(err) }
 if !strings.HasPrefix(link,"http2://") { t.Fatalf("unexpected scheme: %s",link) }
 parsed,err:=url.Parse(link)
 if err!=nil { t.Fatal(err) }
 decoded,err:=base64.StdEncoding.DecodeString(strings.TrimPrefix(parsed.Host,""))
 if err!=nil { t.Fatalf("decode credentials: %v",err) }
 if got,want:=string(decoded),"alice:LongEnoughPassword123@proxy.example.com:443";got!=want { t.Fatalf("credentials = %q, want %q",got,want) }
 if parsed.Query().Get("peer")!="proxy.example.com" { t.Fatalf("peer = %q",parsed.Query().Get("peer")) }
 if parsed.Query().Get("uot")!="1" { t.Fatalf("uot = %q",parsed.Query().Get("uot")) }
 if parsed.Query().Get("tfo")!="1" { t.Fatalf("tfo = %q",parsed.Query().Get("tfo")) }
 if parsed.Fragment!="alice" { t.Fatalf("fragment = %q",parsed.Fragment) }
}

func TestProxyURLForCarrierUsesNaiveShareScheme(t *testing.T) {
 db,err:=sql.Open("sqlite3",":memory:")
 if err!=nil { t.Fatal(err) }
 defer db.Close()
 if err=database.Migrate(db);err!=nil { t.Fatal(err) }
 secrets,err:=secretstore.Open(t.TempDir()+"/manager.key")
 if err!=nil { t.Fatal(err) }
 service:=New(db,secrets)
 created,err:=service.Create("bob","AnotherLongPassword123","",0)
 if err!=nil { t.Fatal(err) }
 link,err:=service.ProxyURLForCarrier(created.ID,"proxy.example.com","https")
 if err!=nil { t.Fatal(err) }
 parsed,err:=url.Parse(link)
 if err!=nil { t.Fatal(err) }
 if parsed.Scheme!="naive+https" { t.Fatalf("scheme = %q",parsed.Scheme) }
 if parsed.User.Username()!="bob" { t.Fatalf("username = %q",parsed.User.Username()) }
 password,ok:=parsed.User.Password()
 if !ok||password!="AnotherLongPassword123" { t.Fatalf("password = %q",password) }
 if parsed.Query().Get("padding")!="true" { t.Fatalf("padding = %q",parsed.Query().Get("padding")) }
 if parsed.Fragment!="bob" { t.Fatalf("fragment = %q",parsed.Fragment) }
}
