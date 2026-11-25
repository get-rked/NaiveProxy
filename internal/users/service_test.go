package users

import (
 "database/sql"
 "testing"
 _ "github.com/mattn/go-sqlite3"
 "github.com/get-rked/NaiveProxy/internal/database"
)
func testService(t *testing.T)*Service{
 t.Helper()
 db,err:=sql.Open("sqlite3","file:"+t.Name()+"?mode=memory&cache=shared")
 if err!=nil{t.Fatal(err)}
 db.SetMaxOpenConns(1)
 t.Cleanup(func(){db.Close()})
 if err:=database.Migrate(db);err!=nil{t.Fatal(err)}
 return New(db)
}
func TestCreateAndList(t *testing.T){
 s:=testService(t);u,err:=s.Create("alice","correct-horse-battery");if err!=nil{t.Fatal(err)}
 if u.Username!="alice"||u.Status!="active"{t.Fatalf("unexpected: %+v",u)}
 list,err:=s.List();if err!=nil||len(list)!=1{t.Fatalf("list=%v err=%v",list,err)}
}
func TestRejectInvalidInput(t *testing.T){
 s:=testService(t)
 for _,tc:=range []struct{name,password string}{{"ab","correct-horse-battery"},{"bad name","correct-horse-battery"},{"alice","short"}}{
  if _,err:=s.Create(tc.name,tc.password);err==nil{t.Fatalf("expected validation error for %q",tc.name)}
 }
}
func TestDuplicateUsername(t *testing.T){
 s:=testService(t);if _,err:=s.Create("Alice","correct-horse-battery");err!=nil{t.Fatal(err)}
 if _,err:=s.Create("alice","another-correct-password");err==nil{t.Fatal("expected unique constraint")}
}
func TestStatusDeleteAndNotFound(t *testing.T){
 s:=testService(t);u,err:=s.Create("alice","correct-horse-battery");if err!=nil{t.Fatal(err)}
 if err:=s.SetStatus(u.ID,"disabled");err!=nil{t.Fatal(err)}
 if _,err:=s.Get(u.ID);err!=nil{t.Fatal(err)}
 if err:=s.SetStatus("missing","disabled");err==nil{t.Fatal("expected not found")}
 if err:=s.Delete(u.ID);err!=nil{t.Fatal(err)}
 if err:=s.Delete(u.ID);err==nil{t.Fatal("expected missing on second delete")}
}
func TestChangePassword(t *testing.T){
 s:=testService(t);u,err:=s.Create("alice","correct-horse-battery");if err!=nil{t.Fatal(err)}
 if err:=s.ChangePassword(u.ID,"another-correct-password");err!=nil{t.Fatal(err)}
 if err:=s.ChangePassword("missing","another-correct-password");err==nil{t.Fatal("expected not found")}
}
