package secretstore
import("crypto/aes";"crypto/cipher";"crypto/rand";"fmt";"io";"os")
type Store struct{aead cipher.AEAD}
func Open(path string)(*Store,error){
 if path==""{return nil,fmt.Errorf("путь к ключу не задан")}
 f,err:=os.OpenFile(path,os.O_WRONLY|os.O_CREATE|os.O_EXCL,0600)
 var key []byte
 if err==nil{
  key=make([]byte,32);if _,err=io.ReadFull(rand.Reader,key);err!=nil{f.Close();os.Remove(path);return nil,err}
  if _,err=f.Write(key);err!=nil{f.Close();os.Remove(path);return nil,err}
  if err=f.Sync();err!=nil{f.Close();return nil,err};if err=f.Close();err!=nil{return nil,err}
 }else if os.IsExist(err){
  info,e:=os.Lstat(path);if e!=nil{return nil,e};if !info.Mode().IsRegular()||info.Mode().Perm()&0077!=0{return nil,fmt.Errorf("ключ должен быть обычным файлом с правами не шире 0600")}
  key,e=os.ReadFile(path);if e!=nil{return nil,e};if len(key)!=32{return nil,fmt.Errorf("ключ должен содержать ровно 32 байта")}
 }else{return nil,fmt.Errorf("создать ключ: %w",err)}
 block,err:=aes.NewCipher(key);if err!=nil{return nil,err};aead,err:=cipher.NewGCM(block);if err!=nil{return nil,err};return &Store{aead:aead},nil
}
func(s *Store)Encrypt(plain []byte)([]byte,error){nonce:=make([]byte,s.aead.NonceSize());if _,err:=io.ReadFull(rand.Reader,nonce);err!=nil{return nil,err};return s.aead.Seal(nonce,nonce,plain,nil),nil}
func(s *Store)Decrypt(data []byte)([]byte,error){n:=s.aead.NonceSize();if len(data)<n+s.aead.Overhead(){return nil,fmt.Errorf("повреждённый ciphertext")};plain,err:=s.aead.Open(nil,data[:n],data[n:],nil);if err!=nil{return nil,fmt.Errorf("ошибка расшифровки")};return plain,nil}
