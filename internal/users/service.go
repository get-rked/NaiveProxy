package users

import (
 "crypto/rand"
 "database/sql"
 "encoding/hex"
 "fmt"
 "strings"
 "time"

 "golang.org/x/crypto/argon2"
)

type Service struct { db *sql.DB }
func New(db *sql.DB) *Service { return &Service{db:db} }

func (s *Service) Create(username, password string) (User,error) {
 username=strings.TrimSpace(username)
 if len(username)<3||len(username)>64{return User{},fmt.Errorf("логин должен содержать от 3 до 64 символов")}
 if strings.ContainsAny(username," \t\r\n"){return User{},fmt.Errorf("логин не должен содержать пробелы")}
 if len(password)<12||len(password)>1024{return User{},fmt.Errorf("пароль должен содержать от 12 до 1024 байт")}
 idBytes:=make([]byte,16);salt:=make([]byte,16)
 if _,err:=rand.Read(idBytes);err!=nil{return User{},fmt.Errorf("сгенерировать ID: %w",err)}
 if _,err:=rand.Read(salt);err!=nil{return User{},fmt.Errorf("сгенерировать соль: %w",err)}
 id:=hex.EncodeToString(idBytes)
 hash:=argon2.IDKey([]byte(password),salt,3,64*1024,2,32)
 stored:=fmt.Sprintf("$argon2id$v=19$m=65536,t=3,p=2$%s$%s",hex.EncodeToString(salt),hex.EncodeToString(hash))
 now:=time.Now().UTC().Format(time.RFC3339Nano)
 _,err:=s.db.Exec("INSERT INTO users(id,username,password_hash,status,created_at,updated_at) VALUES(?,?,?,'active',?,?)",id,username,stored,now,now)
 if err!=nil{return User{},fmt.Errorf("создать пользователя: %w",err)}
 return User{ID:id,Username:username,Status:"active",CreatedAt:now,UpdatedAt:now},nil
}

func (s *Service) Get(id string)(User,error){
 var u User
 err:=s.db.QueryRow("SELECT id,username,status,created_at,updated_at FROM users WHERE id=?",id).Scan(&u.ID,&u.Username,&u.Status,&u.CreatedAt,&u.UpdatedAt)
 if err==sql.ErrNoRows{return User{},fmt.Errorf("пользователь не найден")}
 if err!=nil{return User{},fmt.Errorf("получить пользователя: %w",err)}
 return u,nil
}

func (s *Service) List()([]User,error){
 rows,err:=s.db.Query("SELECT id,username,status,created_at,updated_at FROM users ORDER BY created_at DESC")
 if err!=nil{return nil,fmt.Errorf("получить пользователей: %w",err)}
 defer rows.Close();result:=make([]User,0)
 for rows.Next(){var u User;if err:=rows.Scan(&u.ID,&u.Username,&u.Status,&u.CreatedAt,&u.UpdatedAt);err!=nil{return nil,err};result=append(result,u)}
 if err:=rows.Err();err!=nil{return nil,err};return result,nil
}

func (s *Service) SetStatus(id,status string)error{
 if status!="active"&&status!="disabled"{return fmt.Errorf("недопустимый статус пользователя")}
 res,err:=s.db.Exec("UPDATE users SET status=?,updated_at=? WHERE id=?",status,time.Now().UTC().Format(time.RFC3339Nano),id)
 if err!=nil{return fmt.Errorf("изменить статус: %w",err)}
 n,err:=res.RowsAffected();if err!=nil{return err};if n==0{return fmt.Errorf("пользователь не найден")};return nil
}

func (s *Service) Delete(id string)error{
 res,err:=s.db.Exec("DELETE FROM users WHERE id=?",id)
 if err!=nil{return fmt.Errorf("удалить пользователя: %w",err)}
 n,err:=res.RowsAffected();if err!=nil{return err};if n==0{return fmt.Errorf("пользователь не найден")};return nil
}

func (s *Service) ChangePassword(id,password string)error{
 if len(password)<12||len(password)>1024{return fmt.Errorf("пароль должен содержать от 12 до 1024 байт")}
 salt:=make([]byte,16);if _,err:=rand.Read(salt);err!=nil{return fmt.Errorf("сгенерировать соль: %w",err)}
 hash:=argon2.IDKey([]byte(password),salt,3,64*1024,2,32)
 stored:=fmt.Sprintf("$argon2id$v=19$m=65536,t=3,p=2$%s$%s",hex.EncodeToString(salt),hex.EncodeToString(hash))
 res,err:=s.db.Exec("UPDATE users SET password_hash=?,updated_at=? WHERE id=?",stored,time.Now().UTC().Format(time.RFC3339Nano),id)
 if err!=nil{return fmt.Errorf("сменить пароль: %w",err)}
 n,err:=res.RowsAffected();if err!=nil{return err};if n==0{return fmt.Errorf("пользователь не найден")};return nil
}
