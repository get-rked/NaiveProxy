package database

import (
	"database/sql"
	"fmt"
)

type migration struct {
	version int
	apply   func(*sql.Tx) error
}

func Migrate(db *sql.DB) error {
	if db == nil {
		return fmt.Errorf("database is required")
	}
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (
		version INTEGER PRIMARY KEY,
		applied_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
	)`); err != nil {
		return fmt.Errorf("create migration ledger: %w", err)
	}

	for _, item := range migrations() {
		var applied int
		err := db.QueryRow("SELECT version FROM schema_migrations WHERE version = ?", item.version).Scan(&applied)
		if err == nil {
			continue
		}
		if err != sql.ErrNoRows {
			return fmt.Errorf("read migration %d state: %w", item.version, err)
		}

		tx, err := db.Begin()
		if err != nil {
			return fmt.Errorf("begin migration %d: %w", item.version, err)
		}
		if err = item.apply(tx); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("apply migration %d: %w", item.version, err)
		}
		if _, err = tx.Exec("INSERT INTO schema_migrations(version) VALUES(?)", item.version); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("record migration %d: %w", item.version, err)
		}
		if err = tx.Commit(); err != nil {
			return fmt.Errorf("commit migration %d: %w", item.version, err)
		}
	}
	return nil
}

func migrations() []migration {
	return []migration{
		{version: 1, apply: func(tx *sql.Tx) error {
			_, err := tx.Exec(`
				CREATE TABLE IF NOT EXISTS users (
					id TEXT PRIMARY KEY,
					username TEXT NOT NULL COLLATE NOCASE UNIQUE,
					password_hash TEXT NOT NULL,
					status TEXT NOT NULL CHECK(status IN ('active','disabled')),
					created_at TEXT NOT NULL,
					updated_at TEXT NOT NULL
				);
				CREATE INDEX IF NOT EXISTS idx_users_status ON users(status);
			`)
			return err
		}},
		{version: 2, apply: func(tx *sql.Tx) error {
			columns := []struct{ name, definition string }{
				{"password_ciphertext", "BLOB"},
				{"expires_at", "TEXT"},
				{"traffic_limit_bytes", "INTEGER NOT NULL DEFAULT 0"},
				{"traffic_used_bytes", "INTEGER NOT NULL DEFAULT 0"},
			}
			for _, column := range columns {
				if err := ensureColumn(tx, "users", column.name, column.definition); err != nil {
					return err
				}
			}
			_, err := tx.Exec("CREATE INDEX IF NOT EXISTS idx_users_expiry ON users(expires_at)")
			return err
		}},
		{version: 3, apply: func(tx *sql.Tx) error {
			_, err := tx.Exec(`
				CREATE TABLE IF NOT EXISTS domain_profiles (
					id TEXT PRIMARY KEY,
					hostname TEXT NOT NULL COLLATE NOCASE UNIQUE,
					probe_domain TEXT NOT NULL,
					expected_ips TEXT NOT NULL,
					resolved_ips TEXT NOT NULL,
					status TEXT NOT NULL CHECK(status IN ('ready','disabled')),
					created_at TEXT NOT NULL,
					updated_at TEXT NOT NULL
				)
			`)
			return err
		}},
		{version: 4, apply: func(tx *sql.Tx) error {
			return ensureColumn(tx, "domain_profiles", "probe_resolved_ips", "TEXT NOT NULL DEFAULT '[]'")
		}},
		{version: 5, apply: func(tx *sql.Tx) error {
			_, err := tx.Exec(`
				CREATE TABLE IF NOT EXISTS tls_certificates (
					id TEXT PRIMARY KEY,
					name TEXT NOT NULL UNIQUE,
					domains_json TEXT NOT NULL,
					cert_path TEXT NOT NULL,
					key_path TEXT NOT NULL,
					not_before TEXT NOT NULL,
					not_after TEXT NOT NULL,
					fingerprint_sha256 TEXT NOT NULL,
					created_at TEXT NOT NULL
				)
			`)
			return err
		}},
		{version: 6, apply: func(tx *sql.Tx) error {
			_, err := tx.Exec(`
				CREATE TABLE IF NOT EXISTS domain_tls_assignments (
					domain_id TEXT PRIMARY KEY REFERENCES domain_profiles(id) ON DELETE CASCADE,
					certificate_id TEXT NOT NULL REFERENCES tls_certificates(id) ON DELETE RESTRICT,
					assigned_at TEXT NOT NULL
				)
			`)
			return err
		}},
		{version: 7, apply: func(tx *sql.Tx) error {
			_, err := tx.Exec(`
				CREATE TABLE IF NOT EXISTS traffic_events (
					event_id TEXT PRIMARY KEY,
					username TEXT NOT NULL,
					upload_bytes INTEGER NOT NULL,
					download_bytes INTEGER NOT NULL,
					created_at TEXT NOT NULL
				);
				CREATE TABLE IF NOT EXISTS traffic_state (
					id INTEGER PRIMARY KEY CHECK(id=1),
					offset_bytes INTEGER NOT NULL DEFAULT 0
				);
			`)
			return err
		}},
		{version: 8, apply: func(tx *sql.Tx) error {
			if err := ensureColumn(tx, "traffic_events", "user_id", "TEXT NOT NULL DEFAULT ''"); err != nil {
				return err
			}
			_, err := tx.Exec("CREATE INDEX IF NOT EXISTS idx_traffic_events_user_id ON traffic_events(user_id)")
			return err
		}},
		{version: 9, apply: func(tx *sql.Tx) error {
			if _, err := tx.Exec(`
				CREATE TABLE IF NOT EXISTS domain_names (
					name TEXT PRIMARY KEY COLLATE NOCASE,
					profile_id TEXT NOT NULL REFERENCES domain_profiles(id) ON DELETE CASCADE
				)
			`); err != nil {
				return err
			}
			if _, err := tx.Exec("INSERT OR IGNORE INTO domain_names(name, profile_id) SELECT hostname, id FROM domain_profiles"); err != nil {
				return err
			}
			_, err := tx.Exec("INSERT OR IGNORE INTO domain_names(name, profile_id) SELECT probe_domain, id FROM domain_profiles")
			return err
		}},
		{version: 10, apply: func(tx *sql.Tx) error {
			return ensureColumn(tx, "domain_profiles", "carrier_mode", "TEXT NOT NULL DEFAULT 'https'")
		}},
		{version: 11, apply: func(tx *sql.Tx) error {
			_, err := tx.Exec(`
				CREATE TABLE IF NOT EXISTS public_upstreams (
					id TEXT PRIMARY KEY,
					hostname TEXT NOT NULL COLLATE NOCASE UNIQUE,
					port INTEGER NOT NULL CHECK(port BETWEEN 1024 AND 65535),
					expected_ips TEXT NOT NULL,
					resolved_ips TEXT NOT NULL,
					status TEXT NOT NULL CHECK(status IN ('healthy','unhealthy')),
					http_status INTEGER NOT NULL,
					created_at TEXT NOT NULL,
					updated_at TEXT NOT NULL
				)
			`)
			return err
		}},
		{version: 12, apply: func(tx *sql.Tx) error {
			_, err := tx.Exec(`CREATE TABLE IF NOT EXISTS runtime_settings (
				id INTEGER PRIMARY KEY CHECK(id=1),
				settings_json TEXT NOT NULL,
				updated_at TEXT NOT NULL
			)`)
			return err
		}},
		{version: 13, apply: func(tx *sql.Tx) error {
			var oldExists, newExists int
			if err := tx.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='legacy_runtime_settings'").Scan(&oldExists); err != nil { return err }
			if oldExists == 0 { return nil }
			if err := tx.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='runtime_settings'").Scan(&newExists); err != nil { return err }
			if newExists == 0 {
				_, err := tx.Exec("ALTER TABLE legacy_runtime_settings RENAME TO runtime_settings")
				return err
			}
			if _, err := tx.Exec("INSERT OR REPLACE INTO runtime_settings SELECT * FROM legacy_runtime_settings"); err != nil { return err }
			_, err := tx.Exec("DROP TABLE legacy_runtime_settings")
			return err
		}},
	}
}

type queryer interface {
	Query(string, ...any) (*sql.Rows, error)
}

func ensureColumn(tx *sql.Tx, table, name, definition string) error {
	exists, err := hasColumn(tx, table, name)
	if err != nil {
		return err
	}
	if exists {
		return nil
	}
	if _, err := tx.Exec("ALTER TABLE " + table + " ADD COLUMN " + name + " " + definition); err != nil {
		return fmt.Errorf("add column %s.%s: %w", table, name, err)
	}
	return nil
}

func hasColumn(q queryer, table, name string) (bool, error) {
	rows, err := q.Query("PRAGMA table_info(" + table + ")")
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var cid, notNull, primaryKey int
		var column, dataType string
		var defaultValue any
		if err := rows.Scan(&cid, &column, &dataType, &notNull, &defaultValue, &primaryKey); err != nil {
			return false, err
		}
		if column == name {
			return true, nil
		}
	}
	return false, rows.Err()
}
