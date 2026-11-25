package backup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/hex"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	_ "github.com/mattn/go-sqlite3"
)

func TestCreateAndRestore(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil { t.Fatal(err) }
	dbPath := filepath.Join(dir, "manager.db")
	db, err := sql.Open("sqlite3", dbPath)
	if err != nil { t.Fatal(err) }
	if _, err = db.Exec("CREATE TABLE sample(value TEXT); INSERT INTO sample(value) VALUES('before')"); err != nil { t.Fatal(err) }
	if err = os.WriteFile(dbPath+".key", make([]byte, 32), 0600); err != nil { t.Fatal(err) }
	for _, name := range []string{"certificates", "traffic", "caddy", "caddy-home", "caddy-data", "caddy-config", "sites/site-one", "sites/site-two", "caddy-data/acme"} {
		if err = os.MkdirAll(filepath.Join(dir, name), 0700); err != nil { t.Fatal(err) }
	}
	files := map[string]string{
		"sites/site-one/index.html": "northstar",
		"sites/site-two/index.html": "fieldnotes",
		"certificates/cert.pem": "certificate",
		"traffic/events.jsonl": "events",
		"Caddyfile": "secret config",
		"caddy-data/acme/account.json": "acme state",
		"caddy-config/config.json": "caddy config",
	}
	for name, value := range files {
		if err = os.WriteFile(filepath.Join(dir, name), []byte(value), 0600); err != nil { t.Fatal(err) }
	}
	svc, err := New(db, dbPath, dir)
	if err != nil { t.Fatal(err) }
	key := bytes.Repeat([]byte{0x42}, 32)
	if err = svc.SetEncryptionKey(key); err != nil { t.Fatal(err) }
	archive := filepath.Join(dir, "backups", "test.tar.gz.enc")
	if err = svc.Create(context.Background(), archive); err != nil { t.Fatal(err) }
	rawArchive, err := os.ReadFile(archive)
	if err != nil { t.Fatal(err) }
	if bytes.HasPrefix(rawArchive, []byte{0x1f, 0x8b}) || bytes.Contains(rawArchive, []byte("secret config")) { t.Fatal("backup archive is not encrypted") }
	if _, err = db.Exec("UPDATE sample SET value='after'"); err != nil { t.Fatal(err) }
	if err = os.Remove(filepath.Join(dir, "certificates", "cert.pem")); err != nil { t.Fatal(err) }
	if err = db.Close(); err != nil { t.Fatal(err) }
	if err = RestoreWithKey(archive, dbPath, dir, key); err != nil { t.Fatal(err) }
	restored, err := sql.Open("sqlite3", dbPath)
	if err != nil { t.Fatal(err) }
	defer restored.Close()
	var value string
	if err = restored.QueryRow("SELECT value FROM sample").Scan(&value); err != nil { t.Fatal(err) }
	if value != "before" { t.Fatalf("restored DB value=%q", value) }
	archives, err := svc.List()
	if err != nil { t.Fatal(err) }
	if len(archives) < 2 { t.Fatalf("expected original and automatic pre-restore backups, got %d", len(archives)) }
	for name, want := range files {
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || string(raw) != want { t.Fatalf("restored %s=%q err=%v", name, raw, err) }
	}
}

func TestRestoreRejectsTraversal(t *testing.T) {
	dir := t.TempDir()
	archive := filepath.Join(dir, "bad.tar.gz")
	f, err := os.Create(archive)
	if err != nil { t.Fatal(err) }
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	if err = tw.WriteHeader(&tar.Header{Name: "../escape", Mode: 0600, Size: 1, Typeflag: tar.TypeReg}); err != nil { t.Fatal(err) }
	_, _ = tw.Write([]byte("x"))
	_ = tw.Close()
	_ = gz.Close()
	_ = f.Close()
	dataDir := filepath.Join(dir, "data")
	if err = os.Mkdir(dataDir, 0700); err != nil { t.Fatal(err) }
	if err = RestoreWithKey(archive, filepath.Join(dataDir, "manager.db"), dataDir, nil); err == nil { t.Fatal("expected traversal rejection") }
	if _, err = os.Stat(filepath.Join(dir, "escape")); !os.IsNotExist(err) { t.Fatalf("traversal created outside file: %v", err) }
}

func TestRestoreRefusesWhileCaddyIsRunning(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil { t.Fatal(err) }
	archive := filepath.Join(dir, "backup.tar.gz")
	if err := os.WriteFile(archive, []byte("not a valid archive"), 0600); err != nil { t.Fatal(err) }
	lock, err := os.OpenFile(filepath.Join(dir, ".caddy.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil { t.Fatal(err) }
	defer lock.Close()
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil { t.Fatal(err) }
	defer syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
	if err = RestoreWithKey(archive, filepath.Join(dir, "manager.db"), dir, nil); err == nil { t.Fatal("restore must refuse while Caddy lock is held") }
}

func TestEncryptedBackupRejectsWrongKeyAndTampering(t *testing.T) {
	dir := t.TempDir()
	_ = os.Chmod(dir, 0700)
	dbPath := filepath.Join(dir, "manager.db")
	db, err := sql.Open("sqlite3", dbPath)
	if err != nil { t.Fatal(err) }
	if _, err = db.Exec("CREATE TABLE sample(value TEXT); INSERT INTO sample(value) VALUES('private-data')"); err != nil { t.Fatal(err) }
	if err = os.WriteFile(dbPath+".key", make([]byte, 32), 0600); err != nil { t.Fatal(err) }
	svc, err := New(db, dbPath, dir)
	if err != nil { t.Fatal(err) }
	key := bytes.Repeat([]byte{0x11}, 32)
	if err = svc.SetEncryptionKey(key); err != nil { t.Fatal(err) }
	archive := filepath.Join(dir, "backups", "secure.tar.gz.enc")
	if err = svc.Create(context.Background(), archive); err != nil { t.Fatal(err) }
	_ = db.Close()
	wrong := bytes.Repeat([]byte{0x22}, 32)
	if err = RestoreWithKey(archive, dbPath, dir, wrong); err == nil { t.Fatal("wrong backup key was accepted") }
	raw, err := os.ReadFile(archive)
	if err != nil { t.Fatal(err) }
	raw[len(raw)/2] ^= 0x80
	tampered := filepath.Join(dir, "tampered.tar.gz.enc")
	if err = os.WriteFile(tampered, raw, 0600); err != nil { t.Fatal(err) }
	if err = RestoreWithKey(tampered, dbPath, dir, key); err == nil { t.Fatal("tampered backup was accepted") }
}

func TestLoadEncryptionKeyChecksPermissionsAndParsesHex(t *testing.T) {
	path := filepath.Join(t.TempDir(), "backup.key")
	want := bytes.Repeat([]byte{0x5a}, 32)
	if err := os.WriteFile(path, []byte(hex.EncodeToString(want)+"\n"), 0640); err != nil { t.Fatal(err) }
	got, err := LoadEncryptionKey(path)
	if err != nil { t.Fatal(err) }
	if !bytes.Equal(got, want) { t.Fatal("loaded key does not match") }
	if err := os.Chmod(path, 0644); err != nil { t.Fatal(err) }
	if _, err := LoadEncryptionKey(path); err == nil { t.Fatal("world-readable key file was accepted") }
}
