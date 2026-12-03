package users
import("crypto/rand";"encoding/base64";"database/sql";"encoding/hex";"fmt";"regexp";"strings";"time";"net/url";"github.com/get-rked/NaiveProxy/internal/secretstore";"github.com/get-rked/NaiveProxy/internal/legacyconfig";"golang.org/x/crypto/argon2")
var usernamePattern=regexp.MustCompile("^[a-zA-Z0-9_.@-]{3,64}$")
type Service struct{db *sql.DB;secrets *secretstore.Store}
func New(db *sql.DB,secrets *secretstore.Store)*Service{return &Service{db:db,secrets:secrets}}
func(s *Service)Create(username,password,expiresAt string,limit int64)(User,error){
 username=strings.TrimSpace(username);if !usernamePattern.MatchString(username){return User{},fmt.Errorf("недопустимый логин")}
 if len(password)<12||len(password)>1024{return User{},fmt.Errorf("пароль должен содержать от 12 до 1024 байт")}
 if limit<0{return User{},fmt.Errorf("лимит не может быть отрицательным")}
 if expiresAt!=""{t,e:=time.Parse(time.RFC3339,expiresAt);if e!=nil||!t.After(time.Now()){return User{},fmt.Errorf("срок должен быть будущей датой RFC3339")}}
 if s.secrets==nil{return User{},fmt.Errorf("хранилище секретов не настроено")}
 idb:=make([]byte,16);salt:=make([]byte,16);if _,e:=rand.Read(idb);e!=nil{return User{},e};if _,e:=rand.Read(salt);e!=nil{return User{},e}
 id:=hex.EncodeToString(idb);hash:=argon2.IDKey([]byte(password),salt,3,64*1024,2,32);encoded:=fmt.Sprintf("$argon2id$v=19$m=65536,t=3,p=2$%s$%s",hex.EncodeToString(salt),hex.EncodeToString(hash))
 encrypted,e:=s.secrets.Encrypt([]byte(password));if e!=nil{return User{},e};now:=time.Now().UTC().Format(time.RFC3339Nano)
 _,e=s.db.Exec("INSERT INTO users(id,username,password_hash,password_ciphertext,status,expires_at,traffic_limit_bytes,created_at,updated_at) VALUES(?,?,?,?,'active',?,?,?,?)",id,username,encoded,encrypted,nullString(expiresAt),limit,now,now)
 if e!=nil{return User{},fmt.Errorf("создать пользователя: %w",e)}
 return User{ID:id,Username:username,Status:"active",ExpiresAt:expiresAt,TrafficLimitBytes:limit,CreatedAt:now,UpdatedAt:now},nil
}
func nullString(v string)any{if v==""{return nil};return v}
func(s *Service)Get(id string)(User,error){var u User;e:=s.db.QueryRow("SELECT id,username,status,COALESCE(expires_at,''),traffic_limit_bytes,traffic_used_bytes,created_at,updated_at FROM users WHERE id=?",id).Scan(&u.ID,&u.Username,&u.Status,&u.ExpiresAt,&u.TrafficLimitBytes,&u.TrafficUsedBytes,&u.CreatedAt,&u.UpdatedAt);if e==sql.ErrNoRows{return User{},fmt.Errorf("пользователь не найден")};if e!=nil{return User{},e};return u,nil}
func(s *Service)List()([]User,error){rows,e:=s.db.Query("SELECT id,username,status,COALESCE(expires_at,''),traffic_limit_bytes,traffic_used_bytes,created_at,updated_at FROM users ORDER BY created_at DESC");if e!=nil{return nil,e};defer rows.Close();out:=make([]User,0);for rows.Next(){var u User;if e:=rows.Scan(&u.ID,&u.Username,&u.Status,&u.ExpiresAt,&u.TrafficLimitBytes,&u.TrafficUsedBytes,&u.CreatedAt,&u.UpdatedAt);e!=nil{return nil,e};out=append(out,u)};return out,rows.Err()}
func(s *Service)Credentials()([]Credential,error){if s.secrets==nil{return nil,fmt.Errorf("хранилище секретов не настроено")};rows,e:=s.db.Query("SELECT id,username,password_ciphertext,COALESCE(expires_at,''),traffic_limit_bytes,traffic_used_bytes FROM users WHERE status='active' AND password_ciphertext IS NOT NULL");if e!=nil{return nil,e};defer rows.Close();out:=make([]Credential,0);now:=time.Now();for rows.Next(){var id,name,expiry string;var cipher []byte;var limit,used int64;if e:=rows.Scan(&id,&name,&cipher,&expiry,&limit,&used);e!=nil{return nil,e};if expiry!=""{t,e:=time.Parse(time.RFC3339,expiry);if e!=nil||!t.After(now){continue}};if limit>0&&used>=limit{continue};plain,e:=s.secrets.Decrypt(cipher);if e!=nil{return nil,fmt.Errorf("расшифровать credential %q: %w",name,e)};out=append(out,Credential{ID:id,Username:name,Password:string(plain),TrafficLimitBytes:limit,TrafficUsedBytes:used})};return out,rows.Err()}
func(s *Service)SetStatus(id,status string)error{
 if status!="active"&&status!="disabled"{return fmt.Errorf("недопустимый статус")}
 tx,e:=s.db.Begin();if e!=nil{return e};defer tx.Rollback()
 if status=="active"{
  var expiry sql.NullString;var limit,used int64
  e=tx.QueryRow("SELECT expires_at,traffic_limit_bytes,traffic_used_bytes FROM users WHERE id=?",id).Scan(&expiry,&limit,&used)
  if e==sql.ErrNoRows{return fmt.Errorf("пользователь не найден")};if e!=nil{return e}
  if expiry.Valid{t,parseErr:=time.Parse(time.RFC3339,expiry.String);if parseErr!=nil{return fmt.Errorf("у пользователя некорректный срок действия: %w",parseErr)};if !t.After(time.Now()){return fmt.Errorf("нельзя включить пользователя: срок действия истёк")}}
  if limit>0&&used>=limit{return fmt.Errorf("нельзя включить пользователя: лимит трафика исчерпан")}
 }
 res,e:=tx.Exec("UPDATE users SET status=?,updated_at=? WHERE id=?",status,time.Now().UTC().Format(time.RFC3339Nano),id);if e!=nil{return e}
 n,e:=res.RowsAffected();if e!=nil{return e};if n==0{return fmt.Errorf("пользователь не найден")}
 return tx.Commit()
}
func(s *Service)Delete(id string)error{res,e:=s.db.Exec("DELETE FROM users WHERE id=?",id);if e!=nil{return e};n,e:=res.RowsAffected();if e!=nil{return e};if n==0{return fmt.Errorf("пользователь не найден")};return nil}
func(s *Service)ChangePassword(id,password string)error{if s.secrets==nil{return fmt.Errorf("хранилище секретов не настроено")};if len(password)<12||len(password)>1024{return fmt.Errorf("пароль должен содержать от 12 до 1024 байт")};salt:=make([]byte,16);if _,e:=rand.Read(salt);e!=nil{return e};hash:=argon2.IDKey([]byte(password),salt,3,64*1024,2,32);encoded:=fmt.Sprintf("$argon2id$v=19$m=65536,t=3,p=2$%s$%s",hex.EncodeToString(salt),hex.EncodeToString(hash));cipher,e:=s.secrets.Encrypt([]byte(password));if e!=nil{return e};res,e:=s.db.Exec("UPDATE users SET password_hash=?,password_ciphertext=?,updated_at=? WHERE id=?",encoded,cipher,time.Now().UTC().Format(time.RFC3339Nano),id);if e!=nil{return e};n,e:=res.RowsAffected();if e!=nil{return e};if n==0{return fmt.Errorf("пользователь не найден")};return nil}
func(s *Service)SetTrafficLimit(id string,limit int64)error{if limit<0{return fmt.Errorf("лимит не может быть отрицательным")};res,e:=s.db.Exec("UPDATE users SET traffic_limit_bytes=?,status=CASE WHEN ?>0 AND traffic_used_bytes>=? THEN 'disabled' ELSE status END,updated_at=? WHERE id=?",limit,limit,limit,time.Now().UTC().Format(time.RFC3339Nano),id);if e!=nil{return e};n,e:=res.RowsAffected();if e!=nil{return e};if n==0{return fmt.Errorf("пользователь не найден")};return nil}

func(s *Service)ExpireDue()(int64,error){
 rows,err:=s.db.Query("SELECT id,expires_at FROM users WHERE status='active' AND expires_at IS NOT NULL")
 if err!=nil{return 0,err}
 now:=time.Now();expired:=make([]string,0)
 for rows.Next(){var id,raw string;if err:=rows.Scan(&id,&raw);err!=nil{rows.Close();return 0,err};expiry,err:=time.Parse(time.RFC3339,raw);if err!=nil{rows.Close();return 0,fmt.Errorf("у пользователя %s некорректный срок действия: %w",id,err)};if !expiry.After(now){expired=append(expired,id)}}
 if err:=rows.Err();err!=nil{rows.Close();return 0,err};rows.Close()
 if len(expired)==0{return 0,nil}
 tx,err:=s.db.Begin();if err!=nil{return 0,err};defer tx.Rollback()
 nowText:=now.UTC().Format(time.RFC3339Nano);var count int64
 for _,id:=range expired{res,err:=tx.Exec("UPDATE users SET status='disabled',updated_at=? WHERE id=? AND status='active'",nowText,id);if err!=nil{return count,err};n,err:=res.RowsAffected();if err!=nil{return count,err};count+=n}
 if err:=tx.Commit();err!=nil{return count,err};return count,nil
}

func(s *Service)ProxyURL(id,hostname string)(string,error){return s.ProxyURLForCarrier(id,hostname,"https")}

// ProxyURLForShadowrocket returns the native HTTPS-proxy share URI used by
// Shadowrocket subscriptions. This is deliberately distinct from the
// naive+https:// URI consumed by NaiveProxy/sing-box clients.
func(s *Service)ProxyURLForShadowrocket(id,hostname string)(string,error){
 if s.secrets==nil{return "",fmt.Errorf("хранилище секретов не настроено")}
 if hostname==""||strings.ContainsAny(hostname,"/:@?#"){return "",fmt.Errorf("некорректный домен подключения")}
 var username,status,expires string
 var cipher []byte
 var limit,used int64
 err:=s.db.QueryRow("SELECT username,status,COALESCE(expires_at,''),password_ciphertext,traffic_limit_bytes,traffic_used_bytes FROM users WHERE id=?",id).Scan(&username,&status,&expires,&cipher,&limit,&used)
 if err==sql.ErrNoRows{return "",fmt.Errorf("пользователь не найден")}
 if err!=nil{return "",err}
 if status!="active"{return "",fmt.Errorf("пользователь отключён")}
 if expires!=""{expiry,e:=time.Parse(time.RFC3339,expires);if e!=nil||!expiry.After(time.Now()){return "",fmt.Errorf("срок действия пользователя истёк")}}
 if limit>0&&used>=limit{return "",fmt.Errorf("лимит трафика исчерпан")}
 password,err:=s.secrets.Decrypt(cipher);if err!=nil{return "",fmt.Errorf("расшифровать пароль пользователя: %w",err)}
 credentials:=username+":"+string(password)+"@"+hostname+":443"
 encoded:=base64.RawURLEncoding.EncodeToString([]byte(credentials))
 return "https://"+encoded+"?padding=1&uot=2&method=auto&tfo=1#"+url.PathEscape(username),nil
}
func(s *Service)ProxyURLForCarrier(id,hostname,carrier string)(string,error){
 if carrier!="https"&&carrier!="quic"{return "",fmt.Errorf("неподдерживаемый carrier mode %q",carrier)}
 if s.secrets==nil{return "",fmt.Errorf("хранилище секретов не настроено")}
 if hostname==""||strings.ContainsAny(hostname,"/:@?#"){return "",fmt.Errorf("некорректный домен подключения")}
 var username,status,expires string
 var cipher []byte
 var limit,used int64
 err:=s.db.QueryRow("SELECT username,status,COALESCE(expires_at,''),password_ciphertext,traffic_limit_bytes,traffic_used_bytes FROM users WHERE id=?",id).Scan(&username,&status,&expires,&cipher,&limit,&used)
 if err==sql.ErrNoRows{return "",fmt.Errorf("пользователь не найден")}
 if err!=nil{return "",err}
 if status!="active"{return "",fmt.Errorf("пользователь отключён")}
 if expires!=""{expiry,e:=time.Parse(time.RFC3339,expires);if e!=nil||!expiry.After(time.Now()){return "",fmt.Errorf("срок действия пользователя истёк")}}
 if limit>0&&used>=limit{return "",fmt.Errorf("лимит трафика исчерпан")}
 password,err:=s.secrets.Decrypt(cipher);if err!=nil{return "",fmt.Errorf("расшифровать пароль пользователя: %w",err)}
 scheme:="naive+https"
 if carrier=="quic"{scheme="naive+quic"}
 link:=url.URL{Scheme:scheme,User:url.UserPassword(username,string(password)),Host:hostname+":443",RawQuery:"padding=true",Fragment:"MyServer"}
 return link.String(),nil
}

func(s *Service)SetExpiry(id,expiresAt string)error{
 expiresAt=strings.TrimSpace(expiresAt)
 if expiresAt!=""{expiry,err:=time.Parse(time.RFC3339,expiresAt);if err!=nil||!expiry.After(time.Now()){return fmt.Errorf("срок должен быть будущей датой RFC3339 или пустым")}}
 res,err:=s.db.Exec("UPDATE users SET expires_at=?,updated_at=? WHERE id=?",nullString(expiresAt),time.Now().UTC().Format(time.RFC3339Nano),id)
 if err!=nil{return fmt.Errorf("обновить срок действия: %w",err)}
 n,err:=res.RowsAffected();if err!=nil{return err};if n==0{return fmt.Errorf("пользователь не найден")};return nil
}


// Snapshot captures the complete persisted user record so a failed runtime
// update can restore the database without losing encrypted credentials or
// traffic counters. Callers must serialize it with traffic processing.
type Snapshot struct {
 ID string
 Username string
 PasswordHash string
 PasswordCiphertext []byte
 Status string
 ExpiresAt sql.NullString
 TrafficLimitBytes int64
 TrafficUsedBytes int64
 CreatedAt string
 UpdatedAt string
}

func (s *Service) Snapshot(id string) (Snapshot, error) {
 var v Snapshot
 err := s.db.QueryRow(`SELECT id,username,password_hash,password_ciphertext,status,expires_at,
  traffic_limit_bytes,traffic_used_bytes,created_at,updated_at FROM users WHERE id=?`, id).
  Scan(&v.ID,&v.Username,&v.PasswordHash,&v.PasswordCiphertext,&v.Status,&v.ExpiresAt,
   &v.TrafficLimitBytes,&v.TrafficUsedBytes,&v.CreatedAt,&v.UpdatedAt)
 if err == sql.ErrNoRows { return Snapshot{}, fmt.Errorf("пользователь не найден") }
 if err != nil { return Snapshot{}, err }
 return v,nil
}

// Restore atomically reinstates a previously captured user record.
func (s *Service) Restore(v Snapshot) error {
 tx,err:=s.db.Begin()
 if err!=nil{return err}
 defer tx.Rollback()
 _,err=tx.Exec(`INSERT INTO users(id,username,password_hash,password_ciphertext,status,expires_at,
  traffic_limit_bytes,traffic_used_bytes,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?)
  ON CONFLICT(id) DO UPDATE SET username=excluded.username,password_hash=excluded.password_hash,
  password_ciphertext=excluded.password_ciphertext,status=excluded.status,expires_at=excluded.expires_at,
  traffic_limit_bytes=excluded.traffic_limit_bytes,traffic_used_bytes=excluded.traffic_used_bytes,
  created_at=excluded.created_at,updated_at=excluded.updated_at`,
  v.ID,v.Username,v.PasswordHash,v.PasswordCiphertext,v.Status,v.ExpiresAt,
  v.TrafficLimitBytes,v.TrafficUsedBytes,v.CreatedAt,v.UpdatedAt)
 if err!=nil{return fmt.Errorf("восстановить пользователя: %w",err)}
 return tx.Commit()
}

 
// ImportLegacyTx imports legacy credentials into an empty users table.
func (s *Service) ImportLegacyTx(tx *sql.Tx, legacy []legacyconfig.User) error {
 if tx == nil { return fmt.Errorf("transaction is required") }
 if s == nil || s.secrets == nil { return fmt.Errorf("хранилище секретов не настроено") }
 if len(legacy) == 0 || len(legacy) > 500 { return fmt.Errorf("legacy users count must be between 1 and 500") }
 type record struct { id, username, hash string; cipher []byte }
 prepared := make([]record, 0, len(legacy))
 seen := make(map[string]bool, len(legacy))
 now := time.Now().UTC().Format(time.RFC3339Nano)
 for _, item := range legacy {
  username := strings.TrimSpace(item.Username)
  if len(username) < 3 || !usernamePattern.MatchString(username) { return fmt.Errorf("legacy username is incompatible with the new panel: %q", username) }
  if len(item.Password) < 12 || len(item.Password) > 128 { return fmt.Errorf("legacy password length is invalid for user %q", username) }
  key := strings.ToLower(username)
  if seen[key] { return fmt.Errorf("legacy users contains duplicate username %q", username) }
  seen[key] = true
  idBytes, salt := make([]byte,16), make([]byte,16)
  if _,err:=rand.Read(idBytes);err!=nil{return err}
  if _,err:=rand.Read(salt);err!=nil{return err}
  digest:=argon2.IDKey([]byte(item.Password),salt,3,64*1024,2,32)
  encoded:=fmt.Sprintf("$argon2id$v=19$m=65536,t=3,p=2$%s$%s",hex.EncodeToString(salt),hex.EncodeToString(digest))
  cipher,err:=s.secrets.Encrypt([]byte(item.Password));if err!=nil{return fmt.Errorf("encrypt legacy credential for %q: %w",username,err)}
  prepared=append(prepared,record{id:hex.EncodeToString(idBytes),username:username,hash:encoded,cipher:cipher})
 }
 var existing int
 if err:=tx.QueryRow("SELECT COUNT(*) FROM users").Scan(&existing);err!=nil{return err}
 if existing!=0{return fmt.Errorf("legacy import requires an empty users table; refusing to overwrite existing users")}
 for _,item:=range prepared {
  if _,err:=tx.Exec("INSERT INTO users(id,username,password_hash,password_ciphertext,status,expires_at,traffic_limit_bytes,traffic_used_bytes,created_at,updated_at) VALUES(?,?,?,?,'active',NULL,0,0,?,?)",item.id,item.username,item.hash,item.cipher,now,now);err!=nil{return fmt.Errorf("import legacy user %q: %w",item.username,err)}
 }
 return nil
}
