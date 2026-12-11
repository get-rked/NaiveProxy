package main

import (
 "crypto/rand"
 "crypto/rsa"
 "crypto/sha256"
 "encoding/base64"
 "crypto/x509"
 "encoding/json"
 "encoding/pem"
 "os"
 "path/filepath"
 "strings"
 "testing"
)

func TestAdminRecoveryEncryptionAndRotation(t *testing.T) {
 dir:=t.TempDir()
 key,err:=rsa.GenerateKey(rand.Reader,3072);if err!=nil{t.Fatal(err)}
 public,err:=x509.MarshalPKIXPublicKey(&key.PublicKey);if err!=nil{t.Fatal(err)}
 private,err:=x509.MarshalPKCS8PrivateKey(key);if err!=nil{t.Fatal(err)}
 pub,priv:=filepath.Join(dir,"public.pem"),filepath.Join(dir,"private.pem")
 if err=os.WriteFile(pub,pem.EncodeToMemory(&pem.Block{Type:"PUBLIC KEY",Bytes:public}),0644);err!=nil{t.Fatal(err)}
 if err=os.WriteFile(priv,pem.EncodeToMemory(&pem.Block{Type:"PRIVATE KEY",Bytes:private}),0600);err!=nil{t.Fatal(err)}
 old:=adminRecoveryPublicKey;t.Cleanup(func(){adminRecoveryPublicKey=old})
 authPath:=filepath.Join(dir,"auth.json")
 // Legacy accounts have no reversible password, even after key creation.
 adminRecoveryPublicKey=""
 original,err:=initializeAdmin(authPath);if err!=nil{t.Fatal(err)}
 adminRecoveryPublicKey=pub
 if os.Geteuid()==0 {
  got,err:=showAdminCredentials(authPath,priv);if err!=nil||got.Password!=""||got.Username!=original.Username{t.Fatalf("legacy recovery: %v",err)}
 }
 pass:=strings.Repeat("x",256)
 if err=updateAdminCredentials(authPath,"new-admin",pass);err!=nil{t.Fatal(err)}
 raw,err:=os.ReadFile(authPath);if err!=nil{t.Fatal(err)}
 var record authFile
 if err=json.Unmarshal(raw,&record);err!=nil{t.Fatal(err)}
 if record.RecoveryCiphertext==""||strings.Contains(string(raw),pass)||!passwordMatchesRecord(record,pass){t.Fatal("unsafe or missing recovery record")}
 encrypted,err:=base64.RawStdEncoding.DecodeString(record.RecoveryCiphertext);if err!=nil{t.Fatal(err)}
 decoded,err:=rsa.DecryptOAEP(sha256.New(),rand.Reader,key,encrypted,[]byte("naiveproxy-admin-recovery-v1"));if err!=nil||string(decoded)!=pass{t.Fatal("ciphertext cannot be recovered")}
 if os.Geteuid()!=0 {
  if _,err=showAdminCredentials(authPath,priv);err==nil{t.Fatal("non-root recovery allowed")}
  return
 }
 got,err:=showAdminCredentials(authPath,priv);if err!=nil||got.Password!=pass||got.Username!="new-admin"{t.Fatalf("recovery failed: %v",err)}
 if err=os.Chmod(priv,0644);err!=nil{t.Fatal(err)}
 if _,err=showAdminCredentials(authPath,priv);err==nil{t.Fatal("insecure key accepted")}
}
