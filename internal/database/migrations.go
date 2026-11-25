package database
import("database/sql";"fmt")
func Migrate(db *sql.DB)error{
 const schema="CREATE TABLE IF NOT EXISTS schema_migrations(version INTEGER PRIMARY KEY,applied_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP);\n"+
 "CREATE TABLE IF NOT EXISTS users(id TEXT PRIMARY KEY,username TEXT NOT NULL COLLATE NOCASE UNIQUE,password_hash TEXT NOT NULL,password_ciphertext BLOB,status TEXT NOT NULL CHECK(status IN ('active','disabled')),expires_at TEXT,traffic_limit_bytes INTEGER NOT NULL DEFAULT 0 CHECK(traffic_limit_bytes>=0),traffic_used_bytes INTEGER NOT NULL DEFAULT 0 CHECK(traffic_used_bytes>=0),created_at TEXT NOT NULL,updated_at TEXT NOT NULL);\n"+
 "CREATE INDEX IF NOT EXISTS idx_users_status ON users(status);\nCREATE INDEX IF NOT EXISTS idx_users_expiry ON users(expires_at);\n"+
 "CREATE TABLE IF NOT EXISTS domain_profiles(id TEXT PRIMARY KEY,hostname TEXT NOT NULL COLLATE NOCASE UNIQUE,probe_domain TEXT NOT NULL,expected_ips TEXT NOT NULL,resolved_ips TEXT NOT NULL,probe_resolved_ips TEXT NOT NULL DEFAULT '[]',status TEXT NOT NULL CHECK(status IN ('ready','disabled')),created_at TEXT NOT NULL,updated_at TEXT NOT NULL);\n"+
 "CREATE TABLE IF NOT EXISTS tls_certificates(id TEXT PRIMARY KEY,name TEXT NOT NULL UNIQUE,domains_json TEXT NOT NULL,cert_path TEXT NOT NULL,key_path TEXT NOT NULL,not_before TEXT NOT NULL,not_after TEXT NOT NULL,fingerprint_sha256 TEXT NOT NULL,created_at TEXT NOT NULL);\n"+
 "CREATE TABLE IF NOT EXISTS domain_tls_assignments(domain_id TEXT PRIMARY KEY REFERENCES domain_profiles(id) ON DELETE CASCADE,certificate_id TEXT NOT NULL REFERENCES tls_certificates(id) ON DELETE RESTRICT,assigned_at TEXT NOT NULL);"
 if _,e:=db.Exec(schema);e!=nil{return fmt.Errorf("создать схему: %w",e)}
 cols:=[]struct{table,name,def string}{{"users","password_ciphertext","BLOB"},{"users","expires_at","TEXT"},{"users","traffic_limit_bytes","INTEGER NOT NULL DEFAULT 0"},{"users","traffic_used_bytes","INTEGER NOT NULL DEFAULT 0"},{"domain_profiles","probe_resolved_ips","TEXT NOT NULL DEFAULT '[]'"}}
 for _,c:=range cols{ok,e:=hasColumn(db,c.table,c.name);if e!=nil{return e};if !ok{if _,e=db.Exec("ALTER TABLE "+c.table+" ADD COLUMN "+c.name+" "+c.def);e!=nil{return fmt.Errorf("добавить колонку %s.%s: %w",c.table,c.name,e)}}}
 if _,e:=db.Exec("INSERT OR IGNORE INTO schema_migrations(version) VALUES(1),(2),(3),(4),(5),(6)");e!=nil{return fmt.Errorf("зафиксировать миграции: %w",e)};return nil
}
func hasColumn(db *sql.DB,table,name string)(bool,error){rows,e:=db.Query("PRAGMA table_info("+table+")");if e!=nil{return false,e};defer rows.Close();for rows.Next(){var cid,nn,pk int;var n,typ string;var def any;if e:=rows.Scan(&cid,&n,&typ,&nn,&def,&pk);e!=nil{return false,e};if n==name{return true,nil}};return false,rows.Err()}
