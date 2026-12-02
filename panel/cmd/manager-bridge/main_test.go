package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func writeStatus(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "status.json")
	if err := os.WriteFile(path, []byte(body), 0600); err != nil { t.Fatal(err) }
	return path
}

func TestBridgeHealthIsReadOnlyAndPayloadFree(t *testing.T) {
	b := bridge{}
	got := b.handle(request{Operation:"health"})
	if !got.OK { t.Fatalf("health failed: %+v", got) }
	if got.Error != "" { t.Fatalf("unexpected error: %s", got.Error) }
	raw, err := json.Marshal(got.Data)
	if err != nil { t.Fatal(err) }
	if string(raw) != `{"status":"available"}` { t.Fatalf("unexpected health response: %s", raw) }
	if got := b.handle(request{Operation:"health", Payload:json.RawMessage(`{"anything":true}`)}); got.OK {
		t.Fatal("health accepted an unexpected payload")
	}
}

func TestBridgeListsOnlyValidatedUsernamesFromSanitizedSnapshot(t *testing.T) {
	path := writeStatus(t, `{"domain":"proxy.example","users_configured":true,"user_count":2,"usernames":["alice","bob"]}`)
	got := (bridge{statusFile:path}).handle(request{Operation:"users.list"})
	if !got.OK { t.Fatalf("users.list failed: %+v", got) }
	data, err := json.Marshal(got.Data)
	if err != nil { t.Fatal(err) }
	if string(data) != `{"users":["alice","bob"]}` { t.Fatalf("unexpected user data: %s", data) }
}

func TestBridgeRejectsInvalidUsernamesAndOversizedDirectory(t *testing.T) {
	for _, body := range []string{
		`{"usernames":["alice\nadmin"]}`,
		func() string {
			users := make([]string, 501)
			for i := range users { users[i] = "user" }
			data, _ := json.Marshal(map[string]any{"usernames":users})
			return string(data)
		}(),
	} {
		path := writeStatus(t, body)
		if got := (bridge{statusFile:path}).handle(request{Operation:"users.list"}); got.OK {
			t.Fatalf("unsafe status accepted: %s", body[:min(len(body), 80)])
		}
	}
}

func TestBridgeRejectsMutationsAndUnknownOperations(t *testing.T) {
	b := bridge{}
	for _, op := range []string{"users.create", "users.delete", "users.rotate", "connections.create", "shell.exec"} {
		if got := b.handle(request{Operation:op}); got.OK {
			t.Errorf("operation %q unexpectedly enabled", op)
		}
	}
}

func TestBridgeRejectsSymlinkStatusFile(t *testing.T) {
	target := writeStatus(t, `{"usernames":["alice"]}`)
	link := filepath.Join(t.TempDir(), "status-link.json")
	if err := os.Symlink(target, link); err != nil { t.Fatal(err) }
	if got := (bridge{statusFile:link}).handle(request{Operation:"users.list"}); got.OK {
		t.Fatal("symlink status file was accepted")
	}
}
