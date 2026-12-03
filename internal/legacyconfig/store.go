package legacyconfig

import (
	"database/sql"
	"encoding/json"
	"strings"
	"fmt"
)

// Save persists the validated legacy runtime configuration as one atomic
// singleton record. The JSON contains no user passwords.
func Save(db *sql.DB, settings Settings) error {
	if db == nil { return fmt.Errorf("database is required") }
	if err := settings.Validate(); err != nil { return err }
	raw, err := settings.MarshalCanonical()
	if err != nil { return fmt.Errorf("encode legacy settings: %w", err) }
	return SaveTx(db, settings)
}

// SaveTx stores settings in the caller transaction for atomic legacy migration.
func SaveTx(tx *sql.Tx, settings Settings) error {
	if tx == nil { return fmt.Errorf("transaction is required") }
	if err := settings.Validate(); err != nil { return err }
	raw, err := settings.MarshalCanonical()
	if err != nil { return fmt.Errorf("encode legacy settings: %w", err) }
	_, err = tx.Exec(`INSERT INTO legacy_runtime_settings(id,settings_json,updated_at)
		VALUES(1,?,CURRENT_TIMESTAMP)
		ON CONFLICT(id) DO UPDATE SET settings_json=excluded.settings_json,updated_at=CURRENT_TIMESTAMP`, string(raw))
	if err != nil { return fmt.Errorf("save legacy runtime settings: %w", err) }
	return nil
}

// Load returns nil when no legacy settings have been imported.
func Load(db *sql.DB) (*Settings, error) {
	if db == nil { return nil, fmt.Errorf("database is required") }
	var raw string
	err := db.QueryRow("SELECT settings_json FROM legacy_runtime_settings WHERE id=1").Scan(&raw)
	if err == sql.ErrNoRows { return nil, nil }
	if err != nil { return nil, fmt.Errorf("load legacy runtime settings: %w", err) }
	var settings Settings
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&settings); err != nil { return nil, fmt.Errorf("decode stored legacy runtime settings: %w", err) }
	if err := settings.Validate(); err != nil { return nil, fmt.Errorf("stored legacy runtime settings are invalid: %w", err) }
	return &settings, nil
}
