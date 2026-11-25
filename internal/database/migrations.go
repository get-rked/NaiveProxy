package database

import (
 "database/sql"
 "fmt"
)
func Migrate(db *sql.DB) error {
 const schema = `
CREATE TABLE IF NOT EXISTS schema_migrations (
 version INTEGER PRIMARY KEY,
 applied_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE TABLE IF NOT EXISTS users (
 id TEXT PRIMARY KEY,
 username TEXT NOT NULL COLLATE NOCASE UNIQUE,
 password_hash TEXT NOT NULL,
 status TEXT NOT NULL CHECK(status IN ('active','disabled')),
 created_at TEXT NOT NULL,
 updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_users_status ON users(status);
`
 if _, err := db.Exec(schema); err != nil { return fmt.Errorf("применить миграции: %w", err) }
 if _, err := db.Exec("INSERT OR IGNORE INTO schema_migrations(version) VALUES (1)"); err != nil { return fmt.Errorf("зафиксировать миграцию: %w", err) }
 return nil
}
