package main

import (
	"context"
	"testing"
)

func TestPanelServicesRejectUnsupportedUserMutation(t *testing.T) {
	service := panelServices{}
	if _, err := service.MutateUser(context.Background(), "users.promote", "alice", nil); err == nil {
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
	if _, err := service.MutateUser(context.Background(), "users.create", "alice", nil); err == nil {
		t.Fatal("user creation without a password was accepted")
	}
	if _, err := service.MutateUser(context.Background(), "users.delete", "alice", &password); err == nil {
		t.Fatal("user deletion with a password was accepted")
	}
	if _, err := service.MutateUser(context.Background(), "users.rotate", "alice", nil); err == nil {
		t.Fatal("password rotation without a password was accepted")
	}
}
