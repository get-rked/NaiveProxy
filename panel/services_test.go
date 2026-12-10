package main

import (
	"context"
	"encoding/json"
	"testing"
)

func TestPanelServicesRejectUnsupportedUserMutation(t *testing.T) {
	service := panelServices{}
	if _, err := service.MutateUser(context.Background(), "users.promote", "alice", nil, "", 0, false); err == nil {
		t.Fatal("unsupported user operation was accepted")
	}
}

func TestPanelServicesRequireManagerBridge(t *testing.T) {
	service := panelServices{}
	if _, err := service.ListUsers(context.Background()); err == nil {
		t.Fatal("user listing succeeded without a manager bridge")
	}
	if _, err := service.ListConnections(context.Background()); err == nil {
		t.Fatal("connection listing succeeded without a manager bridge")
	}
	if err := service.Health(context.Background()); err == nil {
		t.Fatal("health check succeeded without a manager bridge")
	}
}

func TestPanelServicesValidateMutationContract(t *testing.T) {
	service := panelServices{}
	password := "Abcdefghijk1_234"
	if _, err := service.MutateUser(context.Background(), "users.create", "alice", nil, "", 0, false); err == nil {
		t.Fatal("user creation without a password was accepted")
	}
	if _, err := service.MutateUser(context.Background(), "users.delete", "alice", &password, "", 0, false); err == nil {
		t.Fatal("user deletion with a password was accepted")
	}
	if _, err := service.MutateUser(context.Background(), "users.rotate", "alice", nil, "", 0, false); err == nil {
		t.Fatal("password rotation without a password was accepted")
	}
}

func TestPanelServicesListUsersAndValidateClientBundle(t *testing.T) {
	path := startManagerTestSocket(t, func(request managerRequest) managerResponse {
		switch request.Operation {
		case "users.list":
			return managerResponse{OK: true, Data: json.RawMessage(`{"users":["alice"],"details":{"alice":{"active_sessions":3,"active_devices":1,"active_device_details":[{"remote_ip":"203.0.113.8","user_agent":"ExampleClient/1.0","client_app":"ExampleClient","client_version":"1.0","os":"Linux","first_seen":"2026-12-10T08:00:00Z","last_seen":"2026-12-10T08:01:00Z"}],"last_remote_ip":"203.0.113.8","last_user_agent":"ExampleClient/1.0","online":true}}}`)}
		case "users.clients":
			return managerResponse{OK: true, Data: json.RawMessage(`{"naive_link":"naive://client","shadowrocket_link":"shadowrocket://client","naive_qr":"data:image/png;base64,AA==","shadowrocket_qr":"data:image/png;base64,AA=="}`)}
		default:
			t.Errorf("unexpected manager operation %q", request.Operation)
			return managerResponse{}
		}
	})
	service := panelServices{manager: newManagerClient(path)}
	users, err := service.ListUsers(context.Background())
	if err != nil || len(users) != 1 || users[0].Username != "alice" {
		t.Fatalf("unexpected users result: %#v, %v", users, err)
	}
 if users[0].ActiveSessions != 3 || users[0].ActiveDevices != 1 || len(users[0].ActiveDeviceDetails) != 1 || users[0].ActiveDeviceDetails[0].ClientApp != "ExampleClient" {
  t.Fatalf("active session/device metadata was dropped: %#v", users[0])
 }
	bundle, err := service.UserClients(context.Background(), "alice")
	if err != nil || bundle.NaiveLink == "" || bundle.ShadowrocketQR == "" {
		t.Fatalf("unexpected client bundle: %#v, %v", bundle, err)
	}
}

func TestPanelServicesRejectIncompleteClientBundle(t *testing.T) {
	path := startManagerTestSocket(t, func(managerRequest) managerResponse {
		return managerResponse{OK: true, Data: json.RawMessage(`{"naive_link":"naive://client"}`)}
	})
	service := panelServices{manager: newManagerClient(path)}
	if _, err := service.UserClients(context.Background(), "alice"); err != errClientExportIncomplete {
		t.Fatalf("incomplete bundle error = %v, want %v", err, errClientExportIncomplete)
	}
}
