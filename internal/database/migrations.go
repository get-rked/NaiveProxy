package database

import (
 "database/sql"
 "fmt"
)

func Migrate(db *sql.DB) error {
 const schema = `
CREATE TABLE IF NOT EXISTS schema_migrations(version INTEGER PRIMARY KEY, applied_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP);
CREATE TABLE IF NOT EXISTS users(
 id TEXT PRIMARY KEY,
 username TEXT NOT NULL COLLATE NOCASE UNIQUE,
 password_hash TEXT NOT NULL,
 password_ciphertext BLOB,
 status TEXT NOT NULL CHECK(status IN ('active','disabled')),
 expires_at TEXT,
 traffic_limit_bytes INTEGER NOT NULL DEFAULT 0 CHECK(traffic_limit_bytes>=0),
 traffic_used_bytes INTEGER NOT NULL DEFAULT 0 CHECK(traffic_used_bytes>=0),
 created_at TEXT NOT NULL,
 updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_users_status ON users(status);
CREATE INDEX IF NOT EXISTS idx_users_expiry ON users(expires_at);
CREATE TABLE IF NOT EXISTS domain_profiles(
 id TEXT PRIMARY KEY,
 hostname TEXT NOT NULL COLLATE NOCASE UNIQUE,
 probe_domain TEXT NOT NULL,
 carrier_mode TEXT NOT NULL DEFAULT 'https',
 expected_ips TEXT NOT NULL,
 resolved_ips TEXT NOT NULL,
 probe_resolved_ips TEXT NOT NULL DEFAULT '[]',
 status TEXT NOT NULL CHECK(status IN ('ready','disabled')),
 created_at TEXT NOT NULL,
 updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS public_upstreams(
 id TEXT PRIMARY KEY,
 hostname TEXT NOT NULL COLLATE NOCASE UNIQUE,
 port INTEGER NOT NULL CHECK(port BETWEEN 1024 AND 65535),
 expected_ips TEXT NOT NULL,
 resolved_ips TEXT NOT NULL,
 status TEXT NOT NULL CHECK(status IN ('healthy','unhealthy')),
 http_status INTEGER NOT NULL,
 created_at TEXT NOT NULL,
 updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS domain_names(
 name TEXT PRIMARY KEY COLLATE NOCASE,
 profile_id TEXT NOT NULL REFERENCES domain_profiles(id) ON DELETE CASCADE
);
INSERT OR IGNORE INTO domain_names(name,profile_id) SELECT hostname,id FROM domain_profiles;
INSERT OR IGNORE INTO domain_names(name,profile_id) SELECT probe_domain,id FROM domain_profiles;
CREATE TABLE IF NOT EXISTS tls_certificates(
 id TEXT PRIMARY KEY,
 name TEXT NOT NULL UNIQUE,
 domains_json TEXT NOT NULL,
 cert_path TEXT NOT NULL,
 key_path TEXT NOT NULL,
 not_before TEXT NOT NULL,
 not_after TEXT NOT NULL,
 fingerprint_sha256 TEXT NOT NULL,
 created_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS domain_tls_assignments(
 domain_id TEXT PRIMARY KEY REFERENCES domain_profiles(id) ON DELETE CASCADE,
 certificate_id TEXT NOT NULL REFERENCES tls_certificates(id) ON DELETE RESTRICT,
 assigned_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS traffic_events(
 event_id TEXT PRIMARY KEY,
 user_id TEXT NOT NULL DEFAULT '',
 username TEXT NOT NULL,
 upload_bytes INTEGER NOT NULL,
 download_bytes INTEGER NOT NULL,
 created_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS traffic_state(id INTEGER PRIMARY KEY CHECK(id=1), offset_bytes INTEGER NOT NULL DEFAULT 0);
`
 if _, err := db.Exec(schema); err != nil { return fmt.Errorf("создать схему: %w", err) }
 cols := []struct{ table, name, def string }{
  {"users","password_ciphertext","BLOB"},
  {"users","expires_at","TEXT"},
  {"users","traffic_limit_bytes","INTEGER NOT NULL DEFAULT 0"},
  {"users","traffic_used_bytes","INTEGER NOT NULL DEFAULT 0"},
  {"domain_profiles","probe_resolved_ips","TEXT NOT NULL DEFAULT '[]'"},
  {"domain_profiles","carrier_mode","TEXT NOT NULL DEFAULT 'https'"},
  {"traffic_events","user_id","TEXT NOT NULL DEFAULT ''"},
 }
 for _, c := range cols {
  ok, err := hasColumn(db,c.table,c.name); if err != nil { return err }
  if !ok { if _,err = db.Exec("ALTER TABLE "+c.table+" ADD COLUMN "+c.name+" "+c.def); err != nil { return fmt.Errorf("добавить колонку %s.%s: %w",c.table,c.name,err) } }
 }
 if _,err := db.Exec("CREATE INDEX IF NOT EXISTS idx_traffic_events_user_id ON traffic_events(user_id)"); err != nil { return err }
 if _,err := db.Exec("INSERT OR IGNORE INTO schema_migrations(version) VALUES(1),(2),(3),(4),(5),(6),(7),(8),(9),(10),(11)"); err != nil { return fmt.Errorf("зафиксировать миграции: %w",err) }
 return nil
}

func hasColumn(db *sql.DB, table, name string) (bool,error) {
 rows,err := db.Query("PRAGMA table_info("+table+")"); if err != nil { return false,err }; defer rows.Close()
 for rows.Next() {
  var cid,nn,pk int; var n,typ string; var def any
  if err := rows.Scan(&cid,&n,&typ,&nn,&def,&pk); err != nil { return false,err }
  if n == name { return true,nil }
 }
 return false,rows.Err()
}
