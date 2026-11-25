package app

import (
 "database/sql"
 "fmt"
 _ "github.com/mattn/go-sqlite3"
 "github.com/get-rked/NaiveProxy/internal/database"
 "github.com/get-rked/NaiveProxy/internal/users"
)

type App struct { db *sql.DB; Users *users.Service }
func Open(path string) (*App, error) {
 if path == "" { return nil, fmt.Errorf("путь к базе не задан") }
 db, err := sql.Open("sqlite3", path+"?_foreign_keys=on&_journal_mode=WAL&_busy_timeout=5000")
 if err != nil { return nil, fmt.Errorf("открыть SQLite: %w", err) }
 db.SetMaxOpenConns(1)
 if err := db.Ping(); err != nil { db.Close(); return nil, fmt.Errorf("проверить SQLite: %w", err) }
 if err := database.Migrate(db); err != nil { db.Close(); return nil, err }
 return &App{db:db, Users:users.New(db)}, nil
}
func (a *App) Close() error { return a.db.Close() }
