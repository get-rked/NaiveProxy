package app
import("os";"path/filepath";"testing")
func TestOpenLockedPreventsConcurrentManager(t *testing.T){
 dir:=t.TempDir();if err:=os.Chmod(dir,0700);err!=nil{t.Fatal(err)}
 dbPath:=filepath.Join(dir,"manager.db")
 first,err:=OpenLocked(dbPath);if err!=nil{t.Fatal(err)}
 if _,err:=OpenLocked(dbPath);err==nil{t.Fatal("expected second manager lock to fail")}
 if err:=first.Close();err!=nil{t.Fatal(err)}
 third,err:=OpenLocked(dbPath);if err!=nil{t.Fatalf("lock was not released: %v",err)}
 if err:=third.Close();err!=nil{t.Fatal(err)}
}
