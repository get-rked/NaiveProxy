package database

import (
	"database/sql"
	"path/filepath"
	"testing"

	_ "github.com/mattn/go-sqlite3"
)

func openMigrationDB(t *testing.T) *sql.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "manager.db")
	db, err := sql.Open("sqlite3", path+"?_foreign_keys=on&_busy_timeout=5000")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestMigrateAppliesEveryVersionAndIsIdempotent(t *testing.T) {
	db := openMigrationDB(t)
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(db); err != nil {
		t.Fatalf("second migration run: %v", err)
	}
	var count, max int
	if err := db.QueryRow("SELECT COUNT(*), MAX(version) FROM schema_migrations").Scan(&count, &max); err != nil {
		t.Fatal(err)
	}
	expected := len(migrations())
	if count != expected || max != expected {
		t.Fatalf("migration ledger count=%d max=%d, want %d/%d", count, max, expected, expected)
	}
	for _, table := range []string{"users", "domain_profiles", "tls_certificates", "domain_tls_assignments", "traffic_events", "traffic_state", "domain_names", "public_upstreams", "runtime_settings"} {
		var name string
		if err := db.QueryRow("SELECT name FROM sqlite_master WHERE type='table' AND name=?", table).Scan(&name); err != nil {
			t.Fatalf("table %s missing: %v", table, err)
		}
	}
}


func TestMigrateRenamesInternalRuntimeSettingsTable(t *testing.T) {
	db := openMigrationDB(t)
	if _, err := db.Exec(`
		CREATE TABLE schema_migrations(version INTEGER PRIMARY KEY, applied_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP);
		CREATE TABLE legacy_runtime_settings(id INTEGER PRIMARY KEY CHECK(id=1), settings_json TEXT NOT NULL, updated_at TEXT NOT NULL);
		INSERT INTO legacy_runtime_settings(id,settings_json,updated_at) VALUES(1,'{"server":{"domain":"proxy.example.com"}}','2026-12-04T00:00:00Z');
	`); err != nil {
		t.Fatal(err)
	}
	for version := 1; version <= 12; version++ {
		if _, err := db.Exec("INSERT INTO schema_migrations(version) VALUES(?)", version); err != nil {
			t.Fatal(err)
		}
	}
	if err := Migrate(db); err != nil {
		t.Fatalf("rename runtime settings table: %v", err)
	}
	var raw string
	if err := db.QueryRow("SELECT settings_json FROM runtime_settings WHERE id=1").Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if raw != `{"server":{"domain":"proxy.example.com"}}` {
		t.Fatalf("runtime settings were changed: %s", raw)
	}
	var oldCount int
	if err := db.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='legacy_runtime_settings'").Scan(&oldCount); err != nil {
		t.Fatal(err)
	}
	if oldCount != 0 {
		t.Fatal("old internal table name still exists")
	}
}

func TestMigrateUpgradesVersionOneDatabaseWithoutLosingUsers(t *testing.T) {
	db := openMigrationDB(t)
	_, err := db.Exec(`
		CREATE TABLE schema_migrations(version INTEGER PRIMARY KEY, applied_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP);
		CREATE TABLE users (
			id TEXT PRIMARY KEY,
			username TEXT NOT NULL COLLATE NOCASE UNIQUE,
			password_hash TEXT NOT NULL,
			status TEXT NOT NULL CHECK(status IN ('active','disabled')),
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		);
		CREATE INDEX idx_users_status ON users(status);
		INSERT INTO users(id,username,password_hash,status,created_at,updated_at)
		VALUES('user-1','alice','argon-hash','active','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z');
		INSERT INTO schema_migrations(version) VALUES(1);
	`)
	if err != nil {
		t.Fatal(err)
	}
	if err := Migrate(db); err != nil {
		t.Fatalf("upgrade version 1 database: %v", err)
	}
	var username, passwordHash, status string
	var trafficLimit, trafficUsed int64
	if err := db.QueryRow("SELECT username,password_hash,status,traffic_limit_bytes,traffic_used_bytes FROM users WHERE id='user-1'").Scan(&username, &passwordHash, &status, &trafficLimit, &trafficUsed); err != nil {
		t.Fatal(err)
	}
	if username != "alice" || passwordHash != "argon-hash" || status != "active" || trafficLimit != 0 || trafficUsed != 0 {
		t.Fatalf("legacy user changed during migration: %q %q %q %d %d", username, passwordHash, status, trafficLimit, trafficUsed)
	}
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM schema_migrations").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if expected := len(migrations()); count != expected {
		t.Fatalf("expected all %d migrations recorded, got %d", expected, count)
	}
}

func TestMigrateBootstrapsUnversionedLegacyDatabase(t *testing.T) {
	db := openMigrationDB(t)
	_, err := db.Exec(`
		CREATE TABLE users (
			id TEXT PRIMARY KEY,
			username TEXT NOT NULL COLLATE NOCASE UNIQUE,
			password_hash TEXT NOT NULL,
			status TEXT NOT NULL CHECK(status IN ('active','disabled')),
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		);
		CREATE INDEX idx_users_status ON users(status);
		INSERT INTO users(id,username,password_hash,status,created_at,updated_at)
		VALUES('user-2','bob','legacy-hash','disabled','2026-02-01T00:00:00Z','2026-02-01T00:00:00Z');
	`)
	if err != nil {
		t.Fatal(err)
	}
	if err := Migrate(db); err != nil {
		t.Fatalf("bootstrap unversioned database: %v", err)
	}
	var status string
	if err := db.QueryRow("SELECT status FROM users WHERE id='user-2'").Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "disabled" {
		t.Fatalf("legacy user status changed: %s", status)
	}
}

func TestFailedMigrationDoesNotAdvanceLedger(t *testing.T) {
	db := openMigrationDB(t)
	_, err := db.Exec(`
		CREATE TABLE schema_migrations(version INTEGER PRIMARY KEY, applied_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP);
		CREATE VIEW users AS SELECT 'view' AS id, 'view' AS username, 'hash' AS password_hash, 'active' AS status, 'now' AS created_at, 'now' AS updated_at;
	`)
	if err != nil {
		t.Fatal(err)
	}
	if err := Migrate(db); err == nil {
		t.Fatal("migration unexpectedly accepted a view named users")
	}
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM schema_migrations").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("failed migration was recorded: %d rows", count)
	}
}
