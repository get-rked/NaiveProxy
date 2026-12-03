package tlsmanager
import("crypto/rand";"crypto/sha256";"crypto/tls";"crypto/x509";"database/sql";"encoding/hex";"encoding/json";"encoding/pem";"fmt";"os";"path/filepath";"regexp";"strings";"time")
type Certificate struct{
 ID string `json:"id"`
 Name string `json:"name"`
 Domains []string `json:"domains"`
 NotBefore string `json:"not_before"`
 NotAfter string `json:"not_after"`
 Fingerprint string `json:"fingerprint_sha256"`
 CreatedAt string `json:"created_at"`
 certPath string
 keyPath string
}
type Service struct{db *sql.DB;dir string}
var namePattern=regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9_-]{0,47}$")
func New(db *sql.DB,dir string)(*Service,error){if db==nil||dir==""{return nil,fmt.Errorf("TLS manager: database и каталог обязательны")};if e:=os.MkdirAll(dir,0750);e!=nil{return nil,e};info,e:=os.Lstat(dir);if e!=nil{return nil,e};if !info.IsDir()||info.Mode()&os.ModeSymlink!=0||info.Mode().Perm()&0007!=0||info.Mode().Perm()&0020!=0{return nil,fmt.Errorf("каталог сертификатов должен быть обычным каталогом без доступа для остальных")};if e:=os.Chmod(dir,0750);e!=nil{return nil,e};return &Service{db,dir},nil}
func(s *Service)Import(name string,certPEM,keyPEM []byte,domains []string)(Certificate,error){
 name=strings.TrimSpace(name);if !namePattern.MatchString(name){return Certificate{},fmt.Errorf("недопустимое имя сертификата")}
 if len(certPEM)==0||len(certPEM)>1024*1024||len(keyPEM)==0||len(keyPEM)>1024*1024{return Certificate{},fmt.Errorf("размер PEM сертификата или ключа недопустим")}
 if len(domains)==0{return Certificate{},fmt.Errorf("укажите домены сертификата")}
 if _,e:=tls.X509KeyPair(certPEM,keyPEM);e!=nil{return Certificate{},fmt.Errorf("сертификат и ключ не совпадают или PEM повреждён: %w",e)}
 block,_:=pem.Decode(certPEM);if block==nil||block.Type!="CERTIFICATE"{return Certificate{},fmt.Errorf("не найден PEM-блок CERTIFICATE")}
 cert,e:=x509.ParseCertificate(block.Bytes);if e!=nil{return Certificate{},fmt.Errorf("разобрать сертификат: %w",e)}
 now:=time.Now();if now.Before(cert.NotBefore){return Certificate{},fmt.Errorf("сертификат ещё не действует")};if !now.Before(cert.NotAfter){return Certificate{},fmt.Errorf("сертификат истёк")}
 normalized:=make([]string,0,len(domains));seen:=map[string]bool{}
 for _,domain:=range domains{domain=strings.ToLower(strings.TrimSpace(domain));if domain==""||strings.ContainsAny(domain," \r\n"){return Certificate{},fmt.Errorf("недопустимое DNS-имя %q",domain)};if e:=cert.VerifyHostname(domain);e!=nil{return Certificate{},fmt.Errorf("сертификат не покрывает %s: %w",domain,e)};if !seen[domain]{seen[domain]=true;normalized=append(normalized,domain)}}
 idb:=make([]byte,16);if _,e:=rand.Read(idb);e!=nil{return Certificate{},e};id:=hex.EncodeToString(idb);target:=filepath.Join(s.dir,id);if e:=os.Mkdir(target,0750);e!=nil{return Certificate{},e};if e:=os.Chmod(target,0750);e!=nil{os.RemoveAll(target);return Certificate{},e}
 certPath:=filepath.Join(target,"cert.pem");keyPath:=filepath.Join(target,"key.pem")
 if e:=writePrivateFile(certPath,certPEM);e!=nil{os.RemoveAll(target);return Certificate{},e};if e:=writePrivateFile(keyPath,keyPEM);e!=nil{os.RemoveAll(target);return Certificate{},e}
 domainsJSON,_:=json.Marshal(normalized);fingerprint:=sha256.Sum256(cert.Raw);created:=now.UTC().Format(time.RFC3339Nano)
 _,e=s.db.Exec("INSERT INTO tls_certificates(id,name,domains_json,cert_path,key_path,not_before,not_after,fingerprint_sha256,created_at) VALUES(?,?,?,?,?,?,?,?,?)",id,name,string(domainsJSON),certPath,keyPath,cert.NotBefore.UTC().Format(time.RFC3339),cert.NotAfter.UTC().Format(time.RFC3339),hex.EncodeToString(fingerprint[:]),created)
 if e!=nil{os.RemoveAll(target);return Certificate{},fmt.Errorf("сохранить сертификат: %w",e)}
 return Certificate{ID:id,Name:name,Domains:normalized,NotBefore:cert.NotBefore.UTC().Format(time.RFC3339),NotAfter:cert.NotAfter.UTC().Format(time.RFC3339),Fingerprint:hex.EncodeToString(fingerprint[:]),CreatedAt:created,certPath:certPath,keyPath:keyPath},nil
}
func writePrivateFile(path string,data []byte)error{f,e:=os.OpenFile(path,os.O_WRONLY|os.O_CREATE|os.O_EXCL,0600);if e!=nil{return e};if _,e=f.Write(data);e!=nil{f.Close();os.Remove(path);return e};if e=f.Sync();e!=nil{f.Close();os.Remove(path);return e};if e=f.Close();e!=nil{os.Remove(path);return e};return os.Chmod(path,0640)}
func(s *Service)List()([]Certificate,error){rows,e:=s.db.Query("SELECT id,name,domains_json,not_before,not_after,fingerprint_sha256,created_at,cert_path,key_path FROM tls_certificates ORDER BY created_at DESC");if e!=nil{return nil,e};defer rows.Close();out:=make([]Certificate,0);for rows.Next(){var c Certificate;var d string;if e:=rows.Scan(&c.ID,&c.Name,&d,&c.NotBefore,&c.NotAfter,&c.Fingerprint,&c.CreatedAt,&c.certPath,&c.keyPath);e!=nil{return nil,e};if e:=json.Unmarshal([]byte(d),&c.Domains);e!=nil{return nil,e};out=append(out,c)};return out,rows.Err()}
func(s *Service)Paths(id string)(string,string,error){var cert,key string;e:=s.db.QueryRow("SELECT cert_path,key_path FROM tls_certificates WHERE id=?",id).Scan(&cert,&key);if e==sql.ErrNoRows{return "","",fmt.Errorf("сертификат не найден")};return cert,key,e}
func(s *Service)Delete(id string)error{var path string;e:=s.db.QueryRow("SELECT cert_path FROM tls_certificates WHERE id=?",id).Scan(&path);if e==sql.ErrNoRows{return fmt.Errorf("сертификат не найден")};if e!=nil{return e};if _,e=s.db.Exec("DELETE FROM tls_certificates WHERE id=?",id);e!=nil{return e};return os.RemoveAll(filepath.Dir(path))}

func(c Certificate)Paths()(string,string){return c.certPath,c.keyPath}
