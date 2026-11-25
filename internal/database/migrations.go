package database
import("database/sql";"fmt")
func Migrate(db *sql.DB)error{
 const schema="CREATE TABLE IF NOT EXISTS schema_migrations(version INTEGER PRIMARY KEY,applied_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP);\n"+
 "CREATE TABLE IF NOT EXISTS users(id TEXT PRIMARY KEY,username TEXT NOT NULL COLLATE NOCASE UNIQUE,password_hash TEXT NOT NULL,password_ciphertext BLOB,status TEXT NOT NULL CHECK(status IN ('active','disabled')),expires_at TEXT,traffic_limit_bytes INTEGER NOT NULL DEFAULT 0 CHECK(traffic_limit_bytes>=0),traffic_used_bytes INTEGER NOT NULL DEFAULT 0 CHECK(traffic_used_bytes>=0),created_at TEXT NOT NULL,updated_at TEXT NOT NULL);\n"+
 "CREATE INDEX IF NOT EXISTS idx_users_status ON users(status);\nCREATE INDEX IF NOT EXISTS idx_users_expiry ON users(expires_at);\n"+
 "CREATE TABLE IF NOT EXISTS domain_profiles(id TEXT PRIMARY KEY,hostname TEXT NOT NULL COLLATE NOCASE UNIQUE,probe_domain TEXT NOT NULL,expected_ips TEXT NOT NULL,resolved_ips TEXT NOT NULL,status TEXT NOT NULL CHECK(status IN ('ready','disabled')),created_at TEXT NOT NULL,updated_at TEXT NOT NULL);"
 if _,e:=db.Exec(schema);e!=nil{return fmt.Errorf("создать схему: %w",e)}
 cols:=[]struct{name,def string}{{"password_ciphertext","BLOB"},{"expires_at","TEXT"},{"traffic_limit_bytes","INTEGER NOT NULL DEFAULT 0"},{"traffic_used_bytes","INTEGER NOT NULL DEFAULT 0"}}
 for _,c:=range cols{ok,e:=hasColumn(db,"users",c.name);if e!=nil{return e};if !ok{if _,e=db.Exec("ALTER TABLE users ADD COLUMN "+c.name+" "+c.def);e!=nil{return fmt.Errorf("добавить колонку %s: %w",c.name,e)}}}
 if _,e:=db.Exec("INSERT OR IGNORE INTO schema_migrations(version) VALUES(1),(2),(3)");e!=nil{return fmt.Errorf("зафиксировать миграции: %w",e)};return nil
}
func hasColumn(db *sql.DB,table,name string)(bool,error){rows,e:=db.Query("PRAGMA table_info("+table+")");if e!=nil{return false,e};defer rows.Close();for rows.Next(){var cid,nn,pk int;var n,typ string;var def any;if e:=rows.Scan(&cid,&n,&typ,&nn,&def,&pk);e!=nil{return false,e};if n==name{return true,nil}};return false,rows.Err()}
