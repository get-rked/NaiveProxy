package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConsoleStagedRotation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "auth.json")
	original := authFile{Username: "admin", BasePath: strings.Repeat("x", 32), Hash: "unchanged"}
	raw, _ := json.Marshal(original)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	old, err := consoleBasePath(path, false)
	if err != nil || old != original.BasePath {
		t.Fatal(err)
	}
	next, err := consoleBasePath(path, true)
	if err != nil || old == next || !basePathPattern.MatchString(next) {
		t.Fatal(err)
	}
	var got authFile
	data, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(data, &got) != nil || got.BasePath != next || got.Hash != original.Hash || got.Username != original.Username {
		t.Fatal("auth record damaged")
	}
	if _, err := consoleCredentials(strings.NewReader(`{"username":"admin"}`), true); err == nil {
		t.Fatal("missing password accepted")
	}
	formatted, err := consoleCredentials(strings.NewReader(`{"username":"admin","password":"one\ntwo"}`), false)
	if err != nil || strings.Count(formatted, "\n") != 1 {
		t.Fatal("unsafe credentials display")
	}
}
