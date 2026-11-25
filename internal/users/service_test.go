package users

import (
 "database/sql"
 "testing"
 _ "github.com/mattn/go-sqlite3"
 "github.com/get-rked/NaiveProxy/internal/database"
)
func testService(t *testing.T)*Service{
 t.Helper();db,err:=sql.Open("sqlite3",":memory:");if err!=nil{t.Fatal(err)}
 db.SetMaxOpenConns(1);t.Cleanup(func(){db.Close()})
 if err:=database.Migrate(db);err!=nil{t.Fatal(err)};return New(db)
}
func TestCreateAndList(t *testing.T){
 s:=testService(t);u,err:=s.Create("alice","correct-horse-battery");if err!=nil{t.Fatal(err)}
 if u.Username!="alice"||u.Status!="active"{t.Fatalf("unexpected user: %+v",u)}
 list,err:=s.List();if err!=nil||len(list)!=1{t.Fatalf("list=%v err=%v",list,err)}
}
func TestRejectWeakPassword(t *testing.T){if _,err:=testService(t).Create("alice","short");err==nil{t.Fatal("expected weak password rejection")}}
func TestDuplicateUsername(t *testing.T){
 s:=testService(t);if _,err:=s.Create("Alice","correct-horse-battery");err!=nil{t.Fatal(err)}
 if _,err:=s.Create("alice","another-correct-password");err==nil{t.Fatal("expected unique username constraint")}
}
func TestDisableAndUnknownUser(t *testing.T){
 s:=testService(t);u,err:=s.Create("alice","correct-horse-battery");if err!=nil{t.Fatal(err)}
 if err:=s.SetStatus(u.ID,"disabled");err!=nil{t.Fatal(err)}
 if err:=s.SetStatus("missing","disabled");err==nil{t.Fatal("expected not found")}
}
