package forwardproxy

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestUsageSnapshotPreservesUnchangedRows(t *testing.T) {
	path := filepath.Join(t.TempDir(), "usage.json")
	s, err := newAccountingStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	for i := 0; i < 500; i++ {
		if err := s.addBytes(fmt.Sprint(i), 100); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.flush(); err != nil {
		t.Fatal(err)
	}
	before := s.rows["42"].data
	if err := s.addBytes("27", 1); err != nil {
		t.Fatal(err)
	}
	if err := s.flush(); err != nil {
		t.Fatal(err)
	}
	if &before[0] != &s.rows["42"].data[0] {
		t.Fatal("unchanged account was encoded twice")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc accountUsageDocument
	if err = json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Users["42"].UsedBytes != 100 || doc.Users["27"].UsedBytes != 101 {
		t.Fatal("counter mismatch")
	}
	if err = s.session("42", 1, "192.0.2.1", "client"); err != nil {
		t.Fatal(err)
	}
	if err = s.flush(); err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(s.rows["42"].data, before) {
		t.Fatal("stale device history")
	}
	if err = s.updateCounters(liveChange{Operation: "users.delete", Username: "27"}); err != nil {
		t.Fatal(err)
	}
	if err = s.flush(); err != nil {
		t.Fatal(err)
	}
	if _, exists := s.rows["27"]; exists {
		t.Fatal("deleted account resurrected")
	}
}
