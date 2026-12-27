package main

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Linux AF_UNIX pathname sockets have a 108-byte sun_path, including the
// terminator. Installer GOTMPDIR is deliberately long; t.TempDir adds the
// full test name and cannot be used directly for pathname sockets.
func shortTestSocketPath(t *testing.T, name string) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "np-sock-")
	if err != nil { t.Fatal(err) }
	t.Cleanup(func(){ if err := os.RemoveAll(dir); err != nil { t.Error(err) } })
	return filepath.Join(dir, name)
}

func startManagerTestSocket(t *testing.T, handler func(managerRequest) managerResponse) string {
	t.Helper()
	path := shortTestSocketPath(t, "manager.sock")
	listener, err := net.Listen("unix", path)
	if err != nil { t.Fatal(err) }
	if err := os.Chmod(path, 0660); err != nil { t.Fatal(err) }
	t.Cleanup(func(){ _ = listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil { return }
			go func() {
				defer conn.Close()
				var request managerRequest
				if err := json.NewDecoder(conn).Decode(&request); err != nil {
					_ = json.NewEncoder(conn).Encode(managerResponse{OK:false, Error:"invalid request"})
					return
				}
				_ = json.NewEncoder(conn).Encode(handler(request))
			}()
		}
	}()
	return path
}

func TestManagerClientUsesAllowlistedOperationAndDecodesResponse(t *testing.T) {
	path := startManagerTestSocket(t, func(request managerRequest) managerResponse {
		if request.Operation != "users.list" { t.Errorf("unexpected operation %q", request.Operation) }
		return managerResponse{OK:true, Data:json.RawMessage(`{"users":["alice"]}`)}
	})
	client := newManagerClient(path)
	var result struct { Users []string `json:"users"` }
	if err := client.call(context.Background(), "users.list", nil, &result); err != nil { t.Fatal(err) }
	if len(result.Users) != 1 || result.Users[0] != "alice" { t.Fatalf("unexpected result: %#v", result) }
}

func TestManagerClientAllowsReadOnlyConnectionInventory(t *testing.T) {
	path := startManagerTestSocket(t, func(request managerRequest) managerResponse {
		if request.Operation != "connections.list" { t.Errorf("unexpected operation %q", request.Operation) }
		return managerResponse{OK:true, Data:json.RawMessage(`{"connections":[{"id":"primary","name":"Main","domain":"proxy.example.com","port":443,"protocols":["http2"]}]}`)}
	})
	client := newManagerClient(path)
	var result struct {
		Connections []struct {
			ID string `json:"id"`
			Domain string `json:"domain"`
			Port int `json:"port"`
		} `json:"connections"`
	}
	if err := client.call(context.Background(), "connections.list", nil, &result); err != nil { t.Fatal(err) }
	if len(result.Connections) != 1 || result.Connections[0].Domain != "proxy.example.com" || result.Connections[0].Port != 443 {
		t.Fatalf("unexpected connection inventory: %+v", result.Connections)
	}
}

func TestManagerClientRejectsUnknownOperationBeforeConnecting(t *testing.T) {
	client := newManagerClient(filepath.Join(t.TempDir(), "missing.sock"))
	if err := client.call(context.Background(), "shell.exec", nil, nil); err == nil {
		t.Fatal("unknown manager operation was accepted")
	}
}

func TestManagerClientReturnsBoundedFailureMessage(t *testing.T) {
	path := startManagerTestSocket(t, func(managerRequest) managerResponse {
		return managerResponse{OK:false, Error:strings.Repeat("x", 400)}
	})
	client := newManagerClient(path)
	err := client.call(context.Background(), "health", nil, nil)
	if err == nil || len(err.Error()) > 256 { t.Fatalf("failure message was not bounded: %v", err) }
}

func TestManagerClientRejectsOversizedRequest(t *testing.T) {
	client := newManagerClient(filepath.Join(t.TempDir(), "missing.sock"))
	client.timeout = time.Second
	payload := map[string]string{"value": strings.Repeat("x", managerMessageLimit)}
	if err := client.call(context.Background(), "users.create", payload, nil); err == nil {
		t.Fatal("oversized request was accepted")
	}
}

func TestManagerSocketPermissionsRejectWorldAccess(t *testing.T) {
	path := startManagerTestSocket(t, func(managerRequest) managerResponse { return managerResponse{OK:true} })
	if err := managerSocketPermissions(path); err != nil { t.Fatalf("secure socket rejected: %v", err) }
	if err := os.Chmod(path, 0666); err != nil { t.Fatal(err) }
	if err := managerSocketPermissions(path); err == nil { t.Fatal("world-accessible socket was accepted") }
}


func TestManagerClientHonorsDeadline(t *testing.T) {
	path := shortTestSocketPath(t, "slow.sock")
	listener, err := net.Listen("unix", path)
	if err != nil { t.Fatal(err) }
	defer listener.Close()
	go func() {
		conn, err := listener.Accept()
		if err != nil { return }
		defer conn.Close()
		time.Sleep(150 * time.Millisecond)
	}()
	client := newManagerClient(path)
	client.timeout = 25 * time.Millisecond
	started := time.Now()
	err = client.call(context.Background(), "health", nil, nil)
	if err == nil { t.Fatal("manager call unexpectedly succeeded without a response") }
	if time.Since(started) > 120*time.Millisecond { t.Fatal("manager call did not honor its deadline") }
}


func TestManagerClientDoesNotEnableMutationOperationsPrematurely(t *testing.T) {
	client := newManagerClient(filepath.Join(t.TempDir(), "missing.sock"))
	for _, operation := range []string{"users.create", "users.delete", "users.rotate", "connections.create", "connections.update", "connections.delete"} {
		if err := client.call(context.Background(), operation, map[string]string{"username":"alice"}, nil); err == nil {
			t.Errorf("mutation operation %q was accepted before root-side transaction handler exists", operation)
		}
	}
}

func TestManagerClientAllowsBackupDeletion(t *testing.T) {
	const backupID = "0123456789abcdef0123456789abcdef"
	path := startManagerTestSocket(t, func(request managerRequest) managerResponse {
		if request.Operation != "backups.delete" {
			t.Errorf("unexpected operation %q", request.Operation)
		}
		var payload struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(request.Payload, &payload); err != nil {
			t.Errorf("invalid backup deletion payload: %v", err)
		}
		if payload.ID != backupID {
			t.Errorf("unexpected backup identifier %q", payload.ID)
		}
		return managerResponse{OK: true, Data: json.RawMessage(`{"operation_id":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","status":"accepted","backup_id":"0123456789abcdef0123456789abcdef"}`)}
	})
	client := newManagerClient(path)
	var result struct {
		OperationID string `json:"operation_id"`
		Status string `json:"status"`
		BackupID string `json:"backup_id"`
	}
	if err := client.call(context.Background(), "backups.delete", map[string]string{"id": backupID}, &result); err != nil {
		t.Fatalf("backup deletion was not forwarded to the manager bridge: %v", err)
	}
	if result.Status != "accepted" || result.BackupID != backupID {
		t.Fatalf("unexpected backup deletion response: %+v", result)
	}
}

func TestManagerClientRejectsUnknownResponseFields(t *testing.T) {
	path := shortTestSocketPath(t, "strict.sock")
	listener, err := net.Listen("unix", path)
	if err != nil { t.Fatal(err) }
	defer listener.Close()
	if err := os.Chmod(path, 0660); err != nil { t.Fatal(err) }
	go func() {
		conn, err := listener.Accept()
		if err != nil { return }
		defer conn.Close()
		_, _ = bufio.NewReader(conn).ReadString('\n')
		_, _ = conn.Write([]byte("{\"ok\":true,\"unexpected\":\"must-not-be-ignored\"}\n"))
	}()
	client := newManagerClient(path)
	if err := client.call(context.Background(), "health", nil, nil); err == nil {
		t.Fatal("response with an unknown field was accepted")
	}
}

func TestPanelJailAndOutboundSecretRPC(t *testing.T) {
	path := startManagerTestSocket(t, func(req managerRequest) managerResponse {
		switch req.Operation {
		case "panel-bans.status", "panel-bans.unban":
			return managerResponse{OK: true, Data: json.RawMessage(`{"IPs":[]}`)}
		case "outbounds.password":
			return managerResponse{OK: true, Data: json.RawMessage(`{"Secret":"sample"}`)}
		default:
			t.Errorf("unexpected operation %q", req.Operation)
			return managerResponse{}
		}
	})
	c := newManagerClient(path)
	for _, op := range []string{"panel-bans.status", "panel-bans.unban"} {
		var result struct{ IPs []string }
		if err := c.call(context.Background(), op, map[string]string{"IP": "192.0.2.1"}, &result); err != nil || result.IPs == nil {
			t.Fatalf("%s: %v", op, err)
		}
	}
	var result struct{ Secret string }
	if err := c.call(context.Background(), "outbounds.password", map[string]string{"Name": "test"}, &result); err != nil || result.Secret != "sample" {
		t.Fatal("password RPC failed", err)
	}
	if allowedManagerOperations["panel-bans.exec"] {
		t.Fatal("unexpected privileged operation")
	}
}
