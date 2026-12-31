package manager

import (
	"os"
	"path/filepath"
	"testing"
)

func TestManagedManifestDriftAndMutableFiles(t *testing.T) {
	root := t.TempDir()
	config, clients := filepath.Join(root, "config"), filepath.Join(root, "clients")
	for _, dir := range []string{config, clients} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	write := func(path, data string) {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	settings, profile, audit := filepath.Join(config, "settings"), filepath.Join(clients, "profile"), filepath.Join(config, "audit.jsonl.2")
	write(settings, "old")
	write(profile, "original")
	write(audit, "audit")
	out := filepath.Join(root, "manifest")
	if err := writeManagedManifest([]string{out, "version", config, config, clients, root}); err != nil {
		t.Fatal(err)
	}
	verify := func(exclude string) error { return verifyManagedManifest([]string{out, config, exclude}) }
	write(audit, "rotated")
	if err := verify(""); err != nil {
		t.Fatal(err)
	}
	write(profile, "new")
	if verify("") == nil || verify(clients) != nil {
		t.Fatal("wrong export exclusion")
	}
	if err := os.Chmod(settings, 0644); err != nil {
		t.Fatal(err)
	}
	if verify(clients) == nil {
		t.Fatal("ignored permission drift")
	}
}
