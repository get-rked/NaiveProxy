package application

import (
	"context"
	"encoding/json"
	"testing"

	"naiveproxy-panel/internal/domain"
)

type fakeManager func(context.Context, string, any, any) error
func (f fakeManager) Call(ctx context.Context, op string, payload, output any) error { return f(ctx, op, payload, output) }

func TestListUsersUsesManagerPort(t *testing.T) {
	s := New(fakeManager(func(_ context.Context, op string, _ any, out any) error {
		if op != "users.list" { t.Fatalf("operation = %q", op) }
		return json.Unmarshal([]byte(`{"users":["alice"]}`), out)
	}))
	got, err := s.ListUsers(context.Background())
	if err != nil || len(got) != 1 || got[0] != "alice" { t.Fatalf("got %#v, %v", got, err) }
}

func TestUserMutationRequiresExactContract(t *testing.T) {
	s := New(fakeManager(func(_ context.Context, op string, payload any, out any) error {
		if op != "users.create" { t.Fatalf("operation = %q", op) }
		data, _ := json.Marshal(payload)
		if string(data) != `{"password":"strong-password","username":"alice"}` { t.Fatalf("payload = %s", data) }
		return json.Unmarshal([]byte(`{"operation_id":"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef","status":"accepted","username":"alice"}`), out)
	}))
	password := "strong-password"
	got, err := s.MutateUser(context.Background(), "users.create", "alice", &password)
	if err != nil || got.Status != "accepted" { t.Fatalf("got %#v, %v", got, err) }
	if _, err := s.MutateUser(context.Background(), "users.delete", "alice", &password); err == nil { t.Fatal("delete accepted a password") }
	if _, err := s.MutateUser(context.Background(), "users.promote", "alice", nil); err == nil { t.Fatal("unsupported operation accepted") }
}

func TestConnectionUpdateAndOperationStatus(t *testing.T) {
	const id = "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789"
	s := New(fakeManager(func(_ context.Context, op string, _ any, out any) error {
		switch op {
		case "connection.update": return json.Unmarshal([]byte(`{"operation_id":"`+id+`","status":"accepted"}`), out)
		case "operation.status": return json.Unmarshal([]byte(`{"operation_id":"`+id+`","status":"succeeded"}`), out)
		default: t.Fatalf("unexpected operation %q", op); return nil
		}
	}))
	accepted, err := s.UpdateConnection(context.Background(), "proxy.example.com", false)
	if err != nil || accepted.OperationID != id { t.Fatalf("got %#v, %v", accepted, err) }
	status, err := s.OperationStatus(context.Background(), id)
	if err != nil || status.Status != "succeeded" { t.Fatalf("got %#v, %v", status, err) }
}

func TestMissingManagerIsUnavailable(t *testing.T) {
	if _, err := New(nil).ListUsers(context.Background()); err == nil { t.Fatal("nil manager was accepted") }
	_ = domain.Connection{}
}
