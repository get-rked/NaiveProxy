package main

import (
 "bufio"
 "flag"
 "fmt"
 "os"
 "strings"

 "github.com/get-rked/NaiveProxy/internal/app"
)

func main() {
 if err := run(os.Args[1:]); err != nil { fmt.Fprintln(os.Stderr, "ошибка:", err); os.Exit(1) }
}
func readPassword() (string,error) {
 fmt.Fprint(os.Stderr,"Пароль: ")
 value,err:=bufio.NewReader(os.Stdin).ReadString('\n')
 if err!=nil&&len(value)==0{return "",err}
 return strings.TrimRight(value,"\r\n"),nil
}
func run(args []string) error {
 fs:=flag.NewFlagSet("npmgr",flag.ContinueOnError)
 dbPath:=fs.String("db","data/manager.db","путь к SQLite базе")
 if err:=fs.Parse(args);err!=nil{return err}
 if fs.NArg()==0{return fmt.Errorf("команда: init-db, user-create, user-list, user-show, user-disable, user-enable, user-password, user-delete")}
 svc,err:=app.Open(*dbPath);if err!=nil{return err};defer svc.Close()
 switch fs.Arg(0) {
 case "init-db": fmt.Println("База данных готова");return nil
 case "user-list":
  list,err:=svc.Users.List();if err!=nil{return err}
  for _,u:=range list{fmt.Printf("%s\t%s\t%s\n",u.ID,u.Username,u.Status)};return nil
 case "user-show":
  cmd:=flag.NewFlagSet("user-show",flag.ContinueOnError);id:=cmd.String("id","","ID пользователя")
  if err:=cmd.Parse(fs.Args()[1:]);err!=nil{return err}
  u,err:=svc.Users.Get(*id);if err!=nil{return err}
  fmt.Printf("ID: %s\nЛогин: %s\nСтатус: %s\nСоздан: %s\nОбновлён: %s\n",u.ID,u.Username,u.Status,u.CreatedAt,u.UpdatedAt);return nil
 case "user-create":
  cmd:=flag.NewFlagSet("user-create",flag.ContinueOnError);username:=cmd.String("username","","логин")
  if err:=cmd.Parse(fs.Args()[1:]);err!=nil{return err}
  password,err:=readPassword();if err!=nil{return err}
  u,err:=svc.Users.Create(*username,password);if err!=nil{return err};fmt.Println(u.ID);return nil
 case "user-disable","user-enable":
  cmd:=flag.NewFlagSet(fs.Arg(0),flag.ContinueOnError);id:=cmd.String("id","","ID пользователя")
  if err:=cmd.Parse(fs.Args()[1:]);err!=nil{return err}
  status:="disabled";if fs.Arg(0)=="user-enable"{status="active"}
  return svc.Users.SetStatus(*id,status)
 case "user-password":
  cmd:=flag.NewFlagSet("user-password",flag.ContinueOnError);id:=cmd.String("id","","ID пользователя")
  if err:=cmd.Parse(fs.Args()[1:]);err!=nil{return err}
  password,err:=readPassword();if err!=nil{return err}
  return svc.Users.ChangePassword(*id,password)
 case "user-delete":
  cmd:=flag.NewFlagSet("user-delete",flag.ContinueOnError);id:=cmd.String("id","","ID пользователя")
  if err:=cmd.Parse(fs.Args()[1:]);err!=nil{return err}
  return svc.Users.Delete(*id)
 default:return fmt.Errorf("неизвестная команда %q",fs.Arg(0))
 }
}
