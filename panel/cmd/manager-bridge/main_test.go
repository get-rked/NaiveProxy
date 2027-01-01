package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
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
	var result struct { Users []string `json:"users"`; Details map[string]userDetails `json:"details"` }
	if err := json.Unmarshal(data, &result); err != nil { t.Fatal(err) }
	if len(result.Users) != 2 || result.Users[0] != "alice" || result.Users[1] != "bob" || len(result.Details) != 2 { t.Fatalf("unexpected user data: %s", data) }
}

func TestBridgeUpdatesUserPolicyAndReportsLiveUsage(t *testing.T) {
	statusPath := writeStatus(t, `{"usernames":["alice"]}`)
	tmp := t.TempDir()
	policyPath := filepath.Join(tmp, "users-policy.json")
	usagePath := filepath.Join(tmp, "usage.json")
	if err := os.WriteFile(policyPath, []byte(`{"users":{}}`), 0600); err != nil { t.Fatal(err) }
	if err := os.WriteFile(usagePath, []byte(`{"users":{"alice":{"used_bytes":4096,"uploaded_bytes":123,"downloaded_bytes":456,"active_sessions":2,"last_remote_ip":"203.0.113.8","last_user_agent":"NaiveProxy/1.0","last_seen":"`+time.Now().UTC().Format(time.RFC3339)+`"}}}`), 0600); err != nil { t.Fatal(err) }
	b := bridge{statusFile:statusPath, policyFile:policyPath, usageFile:usagePath, operations:newOperationRegistry()}
	updated := b.handle(request{Operation:"users.update", Payload:json.RawMessage(`{"username":"alice","expires_at":"2030-01-01T00:00:00Z","traffic_limit_bytes":8192,"disabled":false}`)})
	if !updated.OK { t.Fatalf("user policy update failed: %+v", updated) }
	listed := b.handle(request{Operation:"users.list"})
	if !listed.OK { t.Fatalf("user list failed: %+v", listed) }
	encoded, err := json.Marshal(listed.Data); if err != nil { t.Fatal(err) }
	var result struct { Details map[string]userDetails `json:"details"` }
	if err := json.Unmarshal(encoded, &result); err != nil { t.Fatal(err) }
	detail := result.Details["alice"]
	if detail.TrafficLimitBytes != 8192 || detail.UsedBytes != 4096 || detail.UploadedBytes != 123 || detail.DownloadedBytes != 456 || detail.LastRemoteIP != "203.0.113.8" || detail.LastUserAgent != "NaiveProxy/1.0" || detail.ActiveSessions != 2 || !detail.Online || detail.ExpiresAt != "2030-01-01T00:00:00Z" {
		t.Fatalf("unexpected persisted user details: %+v", detail)
	}
}

func TestBridgeListsValidatedConnectionsFromSanitizedSnapshot(t *testing.T) {
	statusPath := filepath.Join(t.TempDir(), "panel-status.json")
	status := `{"usernames":["alice"],"connections":[{"id":"primary","name":"Main","domain":"proxy.example.com","port":443,"protocols":["http2","http3"]}]}`
	if err := os.WriteFile(statusPath, []byte(status), 0600); err != nil { t.Fatal(err) }
	b := bridge{statusFile: statusPath}
	got := b.handle(request{Operation:"connections.list"})
	if !got.OK { t.Fatalf("connections.list failed: %+v", got) }
	encoded, err := json.Marshal(got.Data)
	if err != nil { t.Fatal(err) }
	var result struct { Connections []connectionSnapshot `json:"connections"` }
	if err := json.Unmarshal(encoded, &result); err != nil { t.Fatal(err) }
	if len(result.Connections) != 1 || result.Connections[0].ID != "primary" ||
		result.Connections[0].Domain != "proxy.example.com" || result.Connections[0].Port != 443 ||
		len(result.Connections[0].Protocols) != 2 {
		t.Fatalf("unexpected connection inventory: %+v", result.Connections)
	}
}

func TestBridgeMigratesLegacyServerMetadataToPrimaryConnection(t *testing.T) {
	statusPath := filepath.Join(t.TempDir(), "panel-status.json")
	status := `{"usernames":[],"server":{"domain":"proxy.example.com","listen_port":8443,"http3":true}}`
	if err := os.WriteFile(statusPath, []byte(status), 0600); err != nil { t.Fatal(err) }
	b := bridge{statusFile: statusPath}
	got := b.handle(request{Operation:"connections.list"})
	if !got.OK { t.Fatalf("legacy connections.list failed: %+v", got) }
	encoded, _ := json.Marshal(got.Data)
	var result struct { Connections []connectionSnapshot `json:"connections"` }
	if err := json.Unmarshal(encoded, &result); err != nil { t.Fatal(err) }
	if len(result.Connections) != 1 || result.Connections[0].ID != "primary" ||
		result.Connections[0].Port != 8443 || len(result.Connections[0].Protocols) != 2 {
		t.Fatalf("legacy server was not migrated to a primary connection: %+v", result.Connections)
	}
}

func TestBridgePreservesExplicitlyEmptyConnectionInventory(t *testing.T) {
	statusPath := filepath.Join(t.TempDir(), "panel-status.json")
	status := `{"connections":[],"server":{"domain":"proxy.example.com","listen_port":443,"http3":false}}`
	if err := os.WriteFile(statusPath, []byte(status), 0600); err != nil { t.Fatal(err) }
	b := bridge{statusFile: statusPath}
	got := b.handle(request{Operation:"connections.list"})
	if !got.OK { t.Fatalf("connections.list failed: %+v", got) }
	encoded, _ := json.Marshal(got.Data)
	var result struct { Connections []connectionSnapshot `json:"connections"` }
	if err := json.Unmarshal(encoded, &result); err != nil { t.Fatal(err) }
	if len(result.Connections) != 0 { t.Fatalf("explicitly empty inventory was repopulated: %+v", result.Connections) }
}

func TestBridgeRejectsInvalidConnectionMetadata(t *testing.T) {
	statusPath := filepath.Join(t.TempDir(), "panel-status.json")
	status := `{"connections":[{"id":"primary","name":"Main","domain":"proxy.example.com","port":0,"protocols":["http2"]}]}`
	if err := os.WriteFile(statusPath, []byte(status), 0600); err != nil { t.Fatal(err) }
	b := bridge{statusFile: statusPath}
	got := b.handle(request{Operation:"connections.list"})
	if got.OK { t.Fatalf("invalid connection metadata was accepted: %+v", got) }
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

func TestBridgeRunsOnlyValidatedUserMutationThroughFixedCommand(t *testing.T) {
	if runtime.GOOS == "windows" { t.Skip("Unix process permissions required") }
	command := filepath.Join(t.TempDir(), "manager-command")
	script := `#!/bin/sh
cat >"$0.input"
echo '{"ok":true,"username":"alice"}'
`
	if err := os.WriteFile(command, []byte(script), 0700); err != nil { t.Fatal(err) }
	policyFile := filepath.Join(t.TempDir(), "users-policy.json")
	if err := os.WriteFile(policyFile, []byte(`{"users":{}}`), 0600); err != nil { t.Fatal(err) }
	b := bridge{managerCommand: command, operations: newOperationRegistry(), policyFile:policyFile}
	got := b.handle(request{Operation:"users.create", Payload:json.RawMessage(`{"username":"alice","password":"Abcdefghijk1_234","expires_at":"2030-01-01T00:00:00Z","traffic_limit_bytes":1024}`)})
	if !got.OK { t.Fatalf("valid user create failed to start: %+v", got) }
	data, err := json.Marshal(got.Data)
	if err != nil { t.Fatal(err) }
	var accepted map[string]string
	if err := json.Unmarshal(data, &accepted); err != nil { t.Fatal(err) }
	if accepted["status"] != "accepted" || accepted["username"] != "alice" || len(accepted["operation_id"]) != 64 {
		t.Fatalf("unexpected accepted operation: %+v", accepted)
	}
	var final response
	for attempt := 0; attempt < 100; attempt++ {
		final = b.handle(request{Operation:"operation.status", Payload:json.RawMessage(`{"id":"`+accepted["operation_id"]+`"}`)})
		if final.OK {
			statusData, _ := json.Marshal(final.Data)
			var status map[string]string
			_ = json.Unmarshal(statusData, &status)
			if status["status"] == "succeeded" { break }
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !final.OK { t.Fatalf("operation status unavailable: %+v", final) }
	statusData, _ := json.Marshal(final.Data)
	var status map[string]string
	if err := json.Unmarshal(statusData, &status); err != nil { t.Fatal(err) }
	if status["status"] != "succeeded" { t.Fatalf("user operation did not succeed: %+v", status) }
	raw,err:=os.ReadFile(command+".input")
	var forwarded request
	var payload userChangePayload
	if err!=nil || json.Unmarshal(raw,&forwarded)!=nil || json.Unmarshal(forwarded.Payload,&payload)!=nil ||
		payload.TrafficLimitBytes!=1024 || payload.ExpiresAt!="2030-01-01T00:00:00Z" {
		t.Fatal("policy missing from transaction")
	}
	if _,exists,err:=b.readUserPolicy("alice");err!=nil || exists { t.Fatal("bridge mutated policy outside transaction") }
	if err := validateManagerCommand(command); err != nil { t.Fatalf("safe manager command rejected: %v", err) }
}

func TestBridgeSerializesUserChangesAndReportsFailedCommand(t *testing.T) {
	if runtime.GOOS == "windows" { t.Skip("Unix process permissions required") }
	command := filepath.Join(t.TempDir(), "manager-command")
	if err := os.WriteFile(command, []byte("#!/bin/sh\nsleep 0.2\nexit 7\n"), 0700); err != nil { t.Fatal(err) }
	policyFile := filepath.Join(t.TempDir(), "users-policy.json")
	if err := os.WriteFile(policyFile, []byte(`{"users":{}}`), 0600); err != nil { t.Fatal(err) }
	b := bridge{managerCommand: command, operations: newOperationRegistry(), policyFile:policyFile}
	first := b.handle(request{Operation:"users.create", Payload:json.RawMessage(`{"username":"alice","password":"Abcdefghijk1_234"}`)})
	if !first.OK { t.Fatalf("first operation was not accepted: %+v", first) }
	encoded, err := json.Marshal(first.Data)
	if err != nil { t.Fatal(err) }
	var accepted struct { ID string `json:"operation_id"` }
	if err := json.Unmarshal(encoded, &accepted); err != nil { t.Fatal(err) }
	second := b.handle(request{Operation:"users.rotate", Payload:json.RawMessage(`{"username":"alice","password":"Abcdefghijk1_234"}`)})
	if second.OK { t.Fatal("concurrent user mutation was accepted") }

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		status := b.handle(request{Operation:"operation.status", Payload:json.RawMessage(`{"id":"`+accepted.ID+`"}`)})
		if !status.OK { t.Fatalf("operation status failed: %+v", status) }
		statusJSON, _ := json.Marshal(status.Data)
		var value map[string]string
		if err := json.Unmarshal(statusJSON, &value); err != nil { t.Fatal(err) }
		if value["status"] == "failed" {
			b.operations.mu.Lock()
			active := b.operations.active
			job := b.operations.jobs[accepted.ID]
			b.operations.mu.Unlock()
			if active { t.Fatal("failed operation left mutation lock active") }
			if job.Error == "" { t.Fatal("failed operation did not retain a safe failure reason") }
			if value["error"] != job.Error { t.Fatalf("operation status omitted failure reason: %+v", value) }
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("failed manager command did not reach a terminal state")
}

func TestBridgeRejectsUnsafeUserMutationPayloads(t *testing.T) {
	command := filepath.Join(t.TempDir(), "should-not-run")
	if err := os.WriteFile(command, []byte("#!/bin/sh\nexit 99\n"), 0700); err != nil { t.Fatal(err) }
	b := bridge{managerCommand: command, operations: newOperationRegistry()}
	cases := []request{
		{Operation:"users.create", Payload:json.RawMessage(`{"username":"alice","password":"short"}`)},
		{Operation:"users.create", Payload:json.RawMessage(`{"username":"alice","password":"Abcdefghijk1_234","extra":true}`)},
		{Operation:"users.delete", Payload:json.RawMessage(`{"username":"alice","password":"Abcdefghijk1_234"}`)},
		{Operation:"users.rotate", Payload:json.RawMessage(`{"username":"bad user","password":"Abcdefghijk1_234"}`)},
	}
	for _, req := range cases {
		if got := b.handle(req); got.OK {
			t.Errorf("unsafe request unexpectedly succeeded: %s", fmt.Sprint(req.Operation))
		}
	}
}

func TestBridgeRejectsManagerCommandThroughSymlinkedParent(t *testing.T) {
	root := t.TempDir()
	realDir := filepath.Join(root, "real")
	if err := os.Mkdir(realDir, 0700); err != nil { t.Fatal(err) }
	command := filepath.Join(realDir, "manager-command")
	if err := os.WriteFile(command, []byte("#!/bin/sh\\nexit 0\\n"), 0700); err != nil { t.Fatal(err) }
	linkDir := filepath.Join(root, "linked")
	if err := os.Symlink(realDir, linkDir); err != nil { t.Fatal(err) }
	if err := validateManagerCommand(filepath.Join(linkDir, "manager-command")); err == nil {
		t.Fatal("manager command through a symlinked parent was accepted")
	}
}

func TestBridgeRejectsManagerCommandInWritableParent(t *testing.T) {
	root := t.TempDir()
	parent := filepath.Join(root, "writable")
	if err := os.Mkdir(parent, 0700); err != nil { t.Fatal(err) }
	command := filepath.Join(parent, "manager-command")
	if err := os.WriteFile(command, []byte("#!/bin/sh\\nexit 0\\n"), 0700); err != nil { t.Fatal(err) }
	if err := os.Chmod(parent, 0777); err != nil { t.Fatal(err) }
	if err := validateManagerCommand(command); err == nil {
		t.Fatal("manager command in a writable parent directory was accepted")
	}
}

func TestBridgeTimeoutSendsTerminationForManagerRollback(t *testing.T) {
	command := filepath.Join(t.TempDir(), "manager-command")
	rollbackMarker := filepath.Join(t.TempDir(), "rollback-ran")
	script := fmt.Sprintf("#!/bin/sh\ntrap 'echo rollback > %s; exit 0' TERM\nwhile :; do sleep 1; done\n", rollbackMarker)
	if err := os.WriteFile(command, []byte(script), 0700); err != nil { t.Fatal(err) }
	policyFile := filepath.Join(t.TempDir(), "users-policy.json")
	if err := os.WriteFile(policyFile, []byte(`{"users":{}}`), 0600); err != nil { t.Fatal(err) }
	b := bridge{managerCommand: command, operations: newOperationRegistry(), commandTimeout: 100 * time.Millisecond, policyFile:policyFile}
	started := b.handle(request{Operation:"users.create", Payload:json.RawMessage(`{"username":"alice","password":"Abcdefghijk1_234"}`)})
	if !started.OK { t.Fatalf("operation was not accepted: %+v", started) }
	encoded, err := json.Marshal(started.Data)
	if err != nil { t.Fatal(err) }
	var accepted map[string]string
	if err := json.Unmarshal(encoded, &accepted); err != nil { t.Fatal(err) }
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		status := b.handle(request{Operation:"operation.status", Payload:json.RawMessage(`{"id":"`+accepted["operation_id"]+`"}`)})
		if !status.OK { t.Fatalf("operation status failed: %+v", status) }
		statusJSON, _ := json.Marshal(status.Data)
		var value map[string]string
		if err := json.Unmarshal(statusJSON, &value); err != nil { t.Fatal(err) }
		if value["status"] == "failed" {
			if _, err := os.Stat(rollbackMarker); err != nil { t.Fatalf("manager command did not receive termination signal: %v", err) }
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timed-out operation did not reach a terminal state")
}


func TestBridgeAcceptsRootOwnedCommandUnderStickyTempDirectory(t *testing.T) {
	if runtime.GOOS == "windows" { t.Skip("Unix process permissions required") }
	command := filepath.Join(t.TempDir(), "manager-command")
	if err := os.WriteFile(command, []byte("#!/bin/sh\\nexit 0\\n"), 0700); err != nil { t.Fatal(err) }
	if err := validateManagerCommand(command); err != nil {
		t.Fatalf("safe command under sticky temporary directory was rejected: %v", err)
	}
}

func TestBridgeRejectsWritableManagerCommand(t *testing.T) {
	command := filepath.Join(t.TempDir(), "manager-command")
	if err := os.WriteFile(command, []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil { t.Fatal(err) }
	if err := os.Chmod(command, 0777); err != nil { t.Fatal(err) }
	if err := validateManagerCommand(command); err == nil {
		t.Fatal("group/world-writable manager command was accepted")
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


func TestBridgeRejectsMultipleConnections(t *testing.T) {
	statusPath := filepath.Join(t.TempDir(), "panel-status.json")
	status := `{"connections":[
		{"id":"primary","name":"Main","domain":"proxy.example.com","port":443,"protocols":["http2"]},
		{"id":"secondary","name":"Second","domain":"other.example.com","port":443,"protocols":["http2"]}
	]}`
	if err := os.WriteFile(statusPath, []byte(status), 0600); err != nil { t.Fatal(err) }
	got := (bridge{statusFile: statusPath}).handle(request{Operation:"connections.list"})
	if got.OK { t.Fatalf("multiple connections were accepted: %+v", got) }
	if got.Error != "connection metadata is unavailable" { t.Fatalf("unexpected error: %s", got.Error) }
}

func TestBridgeRejectsNonPrimaryConnection(t *testing.T) {
	statusPath := filepath.Join(t.TempDir(), "panel-status.json")
	status := `{"connections":[{"id":"secondary","name":"Second","domain":"proxy.example.com","port":443,"protocols":["http2"]}]}`
	if err := os.WriteFile(statusPath, []byte(status), 0600); err != nil { t.Fatal(err) }
	got := (bridge{statusFile: statusPath}).handle(request{Operation:"connections.list"})
	if got.OK { t.Fatalf("non-primary connection was accepted: %+v", got) }
	if got.Error != "connection metadata is unavailable" { t.Fatalf("unexpected error: %s", got.Error) }
}


func TestBridgeRejectsInvalidConnectionUpdateRequests(t *testing.T) {
	b := bridge{managerCommand: "/missing/manager", operations: newOperationRegistry()}
	for _, payload := range []string{
		`{"domain":"bad domain","http3":false}`,
		`{"domain":"proxy.example.com","http3":"true"}`,
		`{"domain":"proxy.example.com","http3":false,"extra":true}`,
		`{"domain":"127.0.0.1","http3":false}`,
		`{"domain":"proxy.example.com"}`,
	} {
		got := b.handle(request{Operation:"connection.update", Payload:json.RawMessage(payload)})
		if got.OK { t.Errorf("unsafe connection update was accepted: %s", payload) }
	}
}

func TestBridgeReturnsOnlyPrivateClientArtifactsForRequestedUser(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil { t.Fatal(err) }
	files := map[string][]byte{
		"naive-001-alice.uri": []byte("naive+https://alice:secret@proxy.example.com:443#alice\\n"),
		"shadowrocket-001-alice.uri": []byte("http2://c2VjcmV0#alice\\n"),
		"naive-001-alice.png": append([]byte{137,80,78,71,13,10,26,10}, []byte("naive")...),
		"shadowrocket-001-alice.png": append([]byte{137,80,78,71,13,10,26,10}, []byte("shadow")...),
		"naive-002-bob.uri": []byte("naive+https://bob:secret@proxy.example.com:443#bob\\n"),
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil { t.Fatal(err) }
	}
	got := (bridge{clientsDir: dir}).handle(request{Operation:"users.clients", Payload:json.RawMessage(`{"username":"alice"}`)})
	if !got.OK { t.Fatalf("valid user client bundle rejected: %+v", got) }
	encoded, err := json.Marshal(got.Data)
	if err != nil { t.Fatal(err) }
	var result userClientBundle
	if err := json.Unmarshal(encoded, &result); err != nil { t.Fatal(err) }
	if !strings.HasPrefix(result.NaiveLink, "naive+https://alice:") || !strings.HasPrefix(result.ShadowrocketLink, "http2://") {
		t.Fatalf("unexpected client links: %+v", result)
	}
	naiveQR, err := base64.StdEncoding.DecodeString(result.NaiveQR)
	if err != nil || !bytes.HasPrefix(naiveQR, []byte{137,80,78,71,13,10,26,10}) { t.Fatal("naive QR payload is invalid") }
	if got := (bridge{clientsDir: dir}).handle(request{Operation:"users.clients", Payload:json.RawMessage(`{"username":"../alice"}`)}); got.OK {
		t.Fatal("path traversal username was accepted")
	}
}

func TestBridgeRejectsUnsafeClientArtifactPermissions(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil { t.Fatal(err) }
	for name, data := range map[string][]byte{
		"naive-001-alice.uri": []byte("naive+https://alice:secret@proxy.example.com:443#alice\\n"),
		"shadowrocket-001-alice.uri": []byte("http2://c2VjcmV0#alice\\n"),
		"naive-001-alice.png": append([]byte{137,80,78,71,13,10,26,10}, []byte("naive")...),
		"shadowrocket-001-alice.png": append([]byte{137,80,78,71,13,10,26,10}, []byte("shadow")...),
	} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil { t.Fatal(err) }
	}
	if err := os.Chmod(filepath.Join(dir, "naive-001-alice.uri"), 0644); err != nil { t.Fatal(err) }
	if got := (bridge{clientsDir: dir}).handle(request{Operation:"users.clients", Payload:json.RawMessage(`{"username":"alice"}`)}); got.OK {
		t.Fatal("world-readable client artifact was accepted")
	}
}


func TestBridgeIssuesStableSubscriptionAndServesCurrentClientLinks(t *testing.T) {
	root := t.TempDir()
	clients := filepath.Join(root, "clients")
	if err := os.Mkdir(clients, 0700); err != nil { t.Fatal(err) }
	status := filepath.Join(root, "status.json")
	if err := os.WriteFile(status, []byte(`{"usernames":["alice"],"connections":[],"server":{"domain":"proxy.example.com","listen_port":443,"http3":false}}`), 0600); err != nil { t.Fatal(err) }
	policy := filepath.Join(root, "policy.json")
	if err := os.WriteFile(policy, []byte(`{"users":{}}`), 0600); err != nil { t.Fatal(err) }
	for name, data := range map[string][]byte{
		"naive-001-alice.uri": []byte("naive+https://alice:secret@proxy.example.com:443#alice\n"),
		"shadowrocket-001-alice.uri": []byte("http2://c2VjcmV0#alice\n"),
		"naive-001-alice.png": append([]byte{137,80,78,71,13,10,26,10}, []byte("naive")...),
		"shadowrocket-001-alice.png": append([]byte{137,80,78,71,13,10,26,10}, []byte("shadow")...),
	} {
		if err := os.WriteFile(filepath.Join(clients, name), data, 0600); err != nil { t.Fatal(err) }
	}
	b := bridge{statusFile: status, policyFile: policy, clientsDir: clients, subscriptionFile: filepath.Join(root, "subscriptions.json")}
	issued := b.handle(request{Operation:"users.subscription", Payload:json.RawMessage(`{"username":"alice"}`)})
	if !issued.OK { t.Fatalf("subscription token was not issued: %+v", issued) }
	raw, _ := json.Marshal(issued.Data)
	var tokenResult struct { Token string `json:"token"` }
	if err := json.Unmarshal(raw, &tokenResult); err != nil || len(tokenResult.Token) != 43 { t.Fatalf("invalid token response: %s (%v)", raw, err) }
	again := b.handle(request{Operation:"users.subscription", Payload:json.RawMessage(`{"username":"alice"}`)})
	againRaw, _ := json.Marshal(again.Data)
	var againResult struct { Token string `json:"token"` }
	if err := json.Unmarshal(againRaw, &againResult); err != nil || againResult.Token != tokenResult.Token { t.Fatal("subscription URL token was not stable") }
	got := b.handle(request{Operation:"subscription.get", Payload:json.RawMessage(`{"token":"` + tokenResult.Token + `"}`)})
	if !got.OK { t.Fatalf("subscription content was not served: %+v", got) }
	contentRaw, _ := json.Marshal(got.Data)
	var content struct { Content string `json:"content"` }
	if err := json.Unmarshal(contentRaw, &content); err != nil { t.Fatal(err) }
	if !strings.Contains(content.Content, "naive+https://alice:secret@proxy.example.com:443") || !strings.Contains(content.Content, "http2://c2VjcmV0") {
		t.Fatalf("subscription does not contain both client URIs: %q", content.Content)
	}
	jsonResponse := b.handle(request{Operation:"subscription.get", Payload:json.RawMessage(`{"token":"` + tokenResult.Token + `","format":"sing-box"}`)})
	if !jsonResponse.OK { t.Fatalf("sing-box subscription was not served: %+v", jsonResponse) }
	jsonRaw, _ := json.Marshal(jsonResponse.Data)
	var jsonContent struct { Content string `json:"content"` }
	if err := json.Unmarshal(jsonRaw, &jsonContent); err != nil { t.Fatal(err) }
	if strings.Contains(jsonContent.Content, `"inet4_address"`) || strings.Contains(jsonContent.Content, `"inet6_address"`) {
		t.Fatal("legacy TUN address fields must not be emitted")
	}
	var singBox struct {
		Inbounds []struct {
			Type string `json:"type"`
			Tag string `json:"tag"`
			Address []string `json:"address"`
			Stack string `json:"stack"`
			AutoRoute bool `json:"auto_route"`
		} `json:"inbounds"`
		Outbounds []struct {
			Type string `json:"type"`
			Tag string `json:"tag"`
			Server string `json:"server"`
			ServerPort int `json:"server_port"`
			Username string `json:"username"`
			Password string `json:"password"`
			InsecureConcurrency int `json:"insecure_concurrency"`
			ExtraHeaders map[string]string `json:"extra_headers"`
			QUIC bool `json:"quic"`
			DomainResolver string `json:"domain_resolver"`
			TLS struct { Enabled bool `json:"enabled"`; ServerName string `json:"server_name"` } `json:"tls"`
		} `json:"outbounds"`
		Route struct {
			Final string `json:"final"`
			DefaultDomainResolver string `json:"default_domain_resolver"`
			Rules []struct { Port int `json:"port"`; Action string `json:"action"`; Network string `json:"network"` } `json:"rules"`
		} `json:"route"`
		DNS struct {
			Final string `json:"final"`
			Servers []struct { Type string `json:"type"`; Tag string `json:"tag"`; Server string `json:"server"`; ServerPort int `json:"server_port"`; Detour string `json:"detour"`; Path string `json:"path"`; TLS struct { Enabled bool `json:"enabled"`; ServerName string `json:"server_name"` } `json:"tls"` } `json:"servers"`
		} `json:"dns"`
	}
	if err := json.Unmarshal([]byte(jsonContent.Content), &singBox); err != nil { t.Fatalf("invalid sing-box JSON: %v", err) }
	if len(singBox.Outbounds) != 3 { t.Fatalf("expected Naive, direct and subscription-direct outbounds, got %d", len(singBox.Outbounds)) }
	if control := singBox.Outbounds[2]; control.Type != "direct" || control.Tag != "subscription-direct" || control.DomainResolver != "bootstrap-dns" { t.Fatal("subscription direct outbound missing") }
	node := singBox.Outbounds[0]
	if node.ExtraHeaders["User-Agent"] != "sing-box" || len(node.ExtraHeaders) != 1 { t.Fatal("missing sing-box CONNECT User-Agent") }
	if node.Type != "naive" || node.Tag != "naive-out" || node.Server != "proxy.example.com" || node.ServerPort != 443 || node.Username != "alice" || node.Password != "secret" || node.InsecureConcurrency != 0 || node.QUIC || node.DomainResolver != "bootstrap-dns" || !node.TLS.Enabled || node.TLS.ServerName != "proxy.example.com" {
		t.Fatalf("sing-box outbound does not match NaiveProxy HTTP/2 transport: %+v", node)
	}
	if len(singBox.Inbounds) != 1 || singBox.Inbounds[0].Type != "tun" || singBox.Inbounds[0].Tag != "tun-in" ||
		!singBox.Inbounds[0].AutoRoute || singBox.Inbounds[0].Stack != "system" ||
		len(singBox.Inbounds[0].Address) != 2 || singBox.Inbounds[0].Address[0] != "172.19.0.1/30" ||
		singBox.Inbounds[0].Address[1] != "fdfe:dcba:9876::1/126" {
		t.Fatalf("sing-box iOS TUN inbound is missing Apple-supported addressing or routing options: %+v", singBox.Inbounds)
	}
	if singBox.Route.DefaultDomainResolver != "remote-dns" || singBox.Route.Final != "naive-out" || len(singBox.Route.Rules) < 3 || singBox.Route.Rules[0].Action != "sniff" || singBox.Route.Rules[1].Port != 53 || singBox.Route.Rules[1].Action != "hijack-dns" || singBox.Route.Rules[len(singBox.Route.Rules)-1].Network != "udp" || singBox.Route.Rules[len(singBox.Route.Rules)-1].Action != "reject" {
		t.Fatalf("sing-box route does not direct traffic through NaiveProxy: %+v", singBox.Route)
	}
	if !strings.Contains(jsonContent.Content, `"http_clients"`) || !strings.Contains(jsonContent.Content, `"geo-ru"`) || !strings.Contains(jsonContent.Content, `"geo-by"`) || strings.Contains(jsonContent.Content, `"download_detour"`) { t.Fatal("default subscription must use 1.14 routing") }
	if singBox.DNS.Final != "remote-dns" || len(singBox.DNS.Servers) != 3 || singBox.DNS.Servers[0].Type != "local" || singBox.DNS.Servers[0].Tag != "bootstrap-dns" || singBox.DNS.Servers[0].Detour != "" || singBox.DNS.Servers[1].Type != "udp" || singBox.DNS.Servers[1].Tag != "direct-dns" || singBox.DNS.Servers[1].Server != "77.88.8.8" || singBox.DNS.Servers[1].ServerPort != 53 || singBox.DNS.Servers[1].Detour != "" || singBox.DNS.Servers[2].Type != "https" || singBox.DNS.Servers[2].Tag != "remote-dns" || singBox.DNS.Servers[2].Server != "1.1.1.1" || singBox.DNS.Servers[2].ServerPort != 443 || singBox.DNS.Servers[2].Detour != "naive-out" || singBox.DNS.Servers[2].Path != "/dns-query" || !singBox.DNS.Servers[2].TLS.Enabled || singBox.DNS.Servers[2].TLS.ServerName != "cloudflare-dns.com" {
		t.Fatalf("sing-box DNS is not routed through NaiveProxy: %+v", singBox.DNS)
	}
	b.invalidateSubscription("alice")
	if got := b.handle(request{Operation:"subscription.get", Payload:json.RawMessage(`{"token":"` + tokenResult.Token + `"}`)}); got.OK {
		t.Fatal("invalidated subscription token was still accepted")
	}
 rotated:=b.handle(request{Operation:"users.subscription.rotate",Payload:json.RawMessage(`{"username":"alice"}`)})
 if !rotated.OK{t.Fatal("subscription rotation failed")}
 rotatedRaw,_:=json.Marshal(rotated.Data);var rotatedToken struct{Token string `json:"token"`}
 if json.Unmarshal(rotatedRaw,&rotatedToken)!=nil||len(rotatedToken.Token)!=43||rotatedToken.Token==tokenResult.Token{t.Fatal("subscription token did not change")}
 if b.handle(request{Operation:"subscription.get",Payload:json.RawMessage(`{"token":"`+tokenResult.Token+`"}`)}).OK{t.Fatal("old subscription still valid")}
 if !b.handle(request{Operation:"subscription.get",Payload:json.RawMessage(`{"token":"`+rotatedToken.Token+`"}`)}).OK{t.Fatal("new subscription unavailable")}

}

func TestBridgeRejectsSubscriptionForDisabledOrMissingUser(t *testing.T) {
	root := t.TempDir()
	status := filepath.Join(root, "status.json")
	if err := os.WriteFile(status, []byte(`{"usernames":["alice"],"connections":[],"server":{"domain":"proxy.example.com","listen_port":443}}`), 0600); err != nil { t.Fatal(err) }
	policy := filepath.Join(root, "policy.json")
	if err := os.WriteFile(policy, []byte(`{"users":{"alice":{"disabled":true}}}`), 0600); err != nil { t.Fatal(err) }
	b := bridge{statusFile:status, policyFile:policy, subscriptionFile:filepath.Join(root,"subscriptions.json")}
	if got:=b.handle(request{Operation:"users.subscription",Payload:json.RawMessage(`{"username":"alice"}`)});got.OK { t.Fatal("disabled user received a subscription") }
}

func TestBridgeReadsInstalledForwardProxyACL(t *testing.T) {
 root:=t.TempDir()
 dir:=filepath.Join(root,"config")
 if err:=os.Mkdir(dir,0700);err!=nil{t.Fatal(err)}
 path:=filepath.Join(dir,"Caddyfile")
 body:=`:443 {
    route {
        forward_proxy {
            basic_auth alice secret-password
            acl {
                deny 127.0.0.0/8 169.254.0.0/16 ::1/128
                allow all
            }
        }
    }
}
`
 if err:=os.WriteFile(path,[]byte(body),0640);err!=nil{t.Fatal(err)}
 settingsPath:=filepath.Join(dir,"settings.json")
 if err:=os.WriteFile(settingsPath,[]byte(`{"egress":{"acl_preset":"balanced"}}`),0600);err!=nil{t.Fatal(err)}
 b:=bridge{installRoot:root}
 result:=b.handle(request{Operation:"acl.get"})
 if !result.OK{t.Fatalf("ACL read failed: %+v",result)}
 raw,err:=json.Marshal(result.Data);if err!=nil{t.Fatal(err)}
 var got struct{Rules []forwardProxyACLRule `json:"rules"`;Preset string `json:"preset"`}
 if err=json.Unmarshal(raw,&got);err!=nil{t.Fatal(err)}
 if got.Preset!="balanced"{t.Fatal("incorrect ACL preset")}
 if len(got.Rules)!=2||got.Rules[0].Action!="deny"||strings.Join(got.Rules[0].Subjects," ")!="127.0.0.0/8 169.254.0.0/16 ::1/128"||got.Rules[1].Action!="allow"||strings.Join(got.Rules[1].Subjects," ")!="all"{t.Fatalf("wrong ACL rules or order: %s",raw)}
 if strings.Contains(string(raw),"secret-password"){t.Fatal("Caddyfile credentials leaked")}
 if b.handle(request{Operation:"acl.get",Payload:json.RawMessage(`{"path":"/etc/shadow"}`)}).OK{t.Fatal("ACL accepted a payload")}
 if err=os.Chmod(path,0666);err!=nil{t.Fatal(err)}
 if b.handle(request{Operation:"acl.get"}).OK{t.Fatal("unsafe ACL file accepted")}
}

func TestBridgePartialPolicyUpdatePreservesUnspecifiedFields(t *testing.T) {
 statusPath := writeStatus(t, `{"usernames":["alice"]}`)
 policyPath:=filepath.Join(t.TempDir(),"users-policy.json")
 if err:=os.WriteFile(policyPath,[]byte(`{"users":{"alice":{"expires_at":"2030-01-01T00:00:00Z","traffic_limit_bytes":8192,"disabled":false}}}`),0600);err!=nil{t.Fatal(err)}
 b:=bridge{statusFile:statusPath,policyFile:policyPath,operations:newOperationRegistry()}
 for _,raw:=range []string{`{"username":"alice","disabled":true}`,`{"username":"alice","traffic_limit_bytes":0}`} {
  if r:=b.handle(request{Operation:"users.update",Payload:json.RawMessage(raw)});!r.OK{t.Fatalf("patch failed: %+v",r)}
 }
 p,_,err:=b.readUserPolicy("alice")
 if err!=nil||p.ExpiresAt!="2030-01-01T00:00:00Z"||p.TrafficLimitBytes!=0||!p.Disabled{t.Fatalf("wrong policy: %+v %v",p,err)}
 if r:=b.handle(request{Operation:"users.update",Payload:json.RawMessage(`{"username":"alice"}`)});r.OK{t.Fatal("empty patch accepted")}
 if r:=b.handle(request{Operation:"users.update",Payload:json.RawMessage(`{"username":"alice","expires_at":"","disabled":false}`)});!r.OK{t.Fatal("explicit reset failed")}
 p,_,err=b.readUserPolicy("alice");if err!=nil||p.ExpiresAt!=""||p.Disabled{t.Fatalf("reset failed: %+v %v",p,err)}
}

func TestBridgeRejectsUpdateInstallationRPC(t *testing.T){
 b:=bridge{operations:newOperationRegistry()}
 got:=b.handle(request{Operation:"updates.apply",Payload:json.RawMessage(`{"commit":"0123456789abcdef0123456789abcdef01234567"}`)})
 if got.OK||got.Error!="operation is not enabled"{t.Fatalf("update installation RPC still exposed: %+v",got)}
}

func TestBridgeRejectsInvalidACLPreset(t *testing.T) {
 b:=bridge{managerCommand:"/bin/true",operations:&operationRegistry{}}
 for _,payload:=range []string{`{}`,`{"preset":"off"}`,`{"preset":"basic","rules":[]}`,`{"preset":null}`,`{"preset":"maximum"} {}`} {
  if b.handle(request{Operation:"acl.update",Payload:json.RawMessage(payload)}).OK{t.Fatalf("invalid ACL mutation accepted: %s",payload)}
 }
}

func TestBridgeReadsUsageBeyondFourMiB(t *testing.T) {
    path:=filepath.Join(t.TempDir(),"usage.json")
    data:=`{"users":{"alice":{"used_bytes":123,"active_device_details":[`+
        strings.Repeat(`{"remote_ip":"192.0.2.1","user_agent":"`+strings.Repeat("x",1024)+`"},`,4096)+
        `{"remote_ip":"192.0.2.2"}]}}}`
    if err:=os.WriteFile(path,[]byte(data),0600);err!=nil { t.Fatal(err) }
    details,err:=(bridge{usageFile:path}).userDetails([]string{"alice"})
    if err!=nil || details["alice"].UsedBytes!=123 || len(details["alice"].ActiveDeviceDetails)!=4097 {
        t.Fatalf("incomplete large snapshot: %v",err)
    }
}

func TestUserPresenceFromTrafficSnapshot(t *testing.T) {
	dir := t.TempDir()
	b := bridge{policyFile: filepath.Join(dir, "policy"), usageFile: filepath.Join(dir, "usage")}
	if err := os.WriteFile(b.policyFile, []byte(`{"users":{"disabled":{"disabled":true}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	old := now.Add(-time.Hour)
	users := map[string]accountUsage{}
	for _, name := range []string{"idle", "active", "disabled", "closed", "legacy"} {
		u := accountUsage{UsedBytes: 123, LastSeen: old, LastActivity: now, ActiveSessions: 1, ActiveDevices: 1, ActiveDeviceDetails: []activeDeviceDetails{{Active: true}}}
		switch name {
		case "idle":
			u.LastActivity = old
		case "closed":
			u.ActiveSessions = 0
		case "legacy":
			u.LastActivity = time.Time{}
		}
		users[name] = u
	}
	data, err := json.Marshal(accountUsageDocument{Users: users})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(b.usageFile, data, 0600); err != nil {
		t.Fatal(err)
	}
	got, err := b.userDetails([]string{"idle", "active", "disabled", "closed", "legacy"})
	if err != nil {
		t.Fatal(err)
	}
	for name := range users {
		d := got[name]
		want := name == "active"
		if d.Online != want || (d.ActiveSessions > 0) != want || (d.ActiveDevices > 0) != want ||
			len(d.ActiveDeviceDetails) != 1 || d.ActiveDeviceDetails[0].Active != want ||
			!d.LastSeen.Equal(old) || d.UsedBytes != 123 {
			t.Errorf("%s: unexpected presence or history: %+v", name, d)
		}
	}
}

func TestOperationProgressAndTiming(t *testing.T) {
	r := newOperationRegistry()
	r.jobs["a"] = operationRecord{Status:"running"}
	sink:=progressSink{reg:r,id:"a"}
	_,_ = sink.Write([]byte("NP_PHA"))
	_,_ = sink.Write([]byte("SE=export\nNP_PHASE=secret-value\nother output\n"))
	if r.jobs["a"].Phase!="export" { t.Fatal("unexpected progress token") }
	var out bytes.Buffer
	logChangeDuration(&out,"users.list",true,time.Second)
	logChangeDuration(&out,"users.edit",true,time.Second)
	logChangeDuration(&out,"unexpected\\nsecret",false,time.Second)
	logChangeDuration(&out,"users.update",true,38*time.Millisecond)
	if out.String()!="manager operation=users.update status=succeeded elapsed_ms=38\n" {
		t.Fatal("duplicate, invalid or missing command durations")
	}
	for i:=1;i<128;i++ {
		r.jobs[fmt.Sprint(i)] = operationRecord{Status:"succeeded",Created:time.Unix(int64(i),0)}
	}
	r.makeRoom()
	if _,old:=r.jobs["1"];old || len(r.jobs)!=127 || r.jobs["a"].Status!="running" {
		t.Fatal("history did not retire only the oldest completed job")
	}
}
