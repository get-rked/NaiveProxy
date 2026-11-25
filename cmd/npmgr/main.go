package main

import (
 "flag"
 "fmt"
 "os"
 "github.com/get-rked/NaiveProxy/internal/app"
)

func main() {
 if err := run(os.Args[1:]); err != nil { fmt.Fprintln(os.Stderr, "ошибка:", err); os.Exit(1) }
}
func run(args []string) error {
 fs := flag.NewFlagSet("npmgr", flag.ContinueOnError)
 dbPath := fs.String("db", "data/manager.db", "путь к SQLite базе")
 if err := fs.Parse(args); err != nil { return err }
 if fs.NArg() == 0 { return fmt.Errorf("укажите команду: init-db, user-create, user-list, user-disable") }
 svc, err := app.Open(*dbPath); if err != nil { return err }; defer svc.Close()
 switch fs.Arg(0) {
 case "init-db": fmt.Println("База данных готова"); return nil
 case "user-list":
  users, err := svc.Users.List(); if err != nil { return err }
  for _, u := range users { fmt.Printf("%s\t%s\t%s\n", u.ID, u.Username, u.Status) }; return nil
 case "user-create":
  cmd := flag.NewFlagSet("user-create", flag.ContinueOnError)
  username := cmd.String("username", "", "логин")
  password := cmd.String("password", "", "пароль; не использовать на production в аргументах командной строки")
  if err := cmd.Parse(fs.Args()[1:]); err != nil { return err }
  u, err := svc.Users.Create(*username, *password); if err != nil { return err }; fmt.Println(u.ID); return nil
 case "user-disable":
  cmd := flag.NewFlagSet("user-disable", flag.ContinueOnError)
  id := cmd.String("id", "", "ID пользователя")
  if err := cmd.Parse(fs.Args()[1:]); err != nil { return err }
  return svc.Users.SetStatus(*id, "disabled")
 default: return fmt.Errorf("неизвестная команда %q", fs.Arg(0))
 }
}
