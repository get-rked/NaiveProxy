package secretstore
import("os";"path/filepath";"testing")
func TestEncryptDecryptAndTamper(t *testing.T){s,e:=Open(filepath.Join(t.TempDir(),"key"));if e!=nil{t.Fatal(e)};a,e:=s.Encrypt([]byte("secret"));if e!=nil{t.Fatal(e)};b,e:=s.Decrypt(a);if e!=nil||string(b)!="secret"{t.Fatalf("%s %v",b,e)};a[len(a)-1]^=1;if _,e=s.Decrypt(a);e==nil{t.Fatal("tampering accepted")}}
func TestRejectWeakPermissionsAndKeyLength(t *testing.T){p:=filepath.Join(t.TempDir(),"key");if e:=os.WriteFile(p,make([]byte,32),0644);e!=nil{t.Fatal(e)};if _,e:=Open(p);e==nil{t.Fatal("weak permissions accepted")};p2:=filepath.Join(t.TempDir(),"key2");if e:=os.WriteFile(p2,[]byte("bad"),0600);e!=nil{t.Fatal(e)};if _,e:=Open(p2);e==nil{t.Fatal("bad key length accepted")}}
