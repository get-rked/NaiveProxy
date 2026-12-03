package application

import (
	"context"
	"errors"

	"naiveproxy-panel/internal/domain"
)

var (
	ErrManagerUnavailable = errors.New("manager bridge unavailable")
	ErrClientExportIncomplete = errors.New("client export is incomplete")
	ErrUnsupportedOperation = errors.New("unsupported manager operation")
)

// ManagerPort is the only persistence/runtime port used by the panel
// application. Production binds it to the restricted Unix-socket bridge.
type ManagerPort interface {
	Call(context.Context, string, any, any) error
}

type Service struct { manager ManagerPort }

func New(manager ManagerPort) *Service { return &Service{manager: manager} }

func (s *Service) call(ctx context.Context, operation string, payload, output any) error {
	if s == nil || s.manager == nil { return ErrManagerUnavailable }
	return s.manager.Call(ctx, operation, payload, output)
}

func (s *Service) ListUsers(ctx context.Context) ([]string, error) {
	var result struct { Users []string `json:"users"` }
	if err := s.call(ctx, "users.list", nil, &result); err != nil { return nil, err }
	if result.Users == nil { result.Users = []string{} }
	return result.Users, nil
}

func (s *Service) UserClients(ctx context.Context, username string) (domain.UserClientBundle, error) {
	var result domain.UserClientBundle
	if err := s.call(ctx, "users.clients", map[string]string{"username": username}, &result); err != nil { return domain.UserClientBundle{}, err }
	if result.NaiveLink == "" || result.ShadowrocketLink == "" || result.NaiveQR == "" || result.ShadowrocketQR == "" {
		return domain.UserClientBundle{}, ErrClientExportIncomplete
	}
	return result, nil
}

func (s *Service) MutateUser(ctx context.Context, operation, username string, password *string) (domain.AcceptedOperation, error) {
	switch operation {
	case "users.create", "users.rotate":
		if password == nil { return domain.AcceptedOperation{}, errors.New("password is required") }
	case "users.delete":
		if password != nil { return domain.AcceptedOperation{}, errors.New("password is not accepted") }
	default:
		return domain.AcceptedOperation{}, ErrUnsupportedOperation
	}
	payload := map[string]string{"username": username}
	if password != nil { payload["password"] = *password }
	var result domain.AcceptedOperation
	if err := s.call(ctx, operation, payload, &result); err != nil { return domain.AcceptedOperation{}, err }
	if !operationIDPattern(result.OperationID) || result.Status != "accepted" || result.Username != username {
		return domain.AcceptedOperation{}, errors.New("manager returned an invalid user operation")
	}
	return result, nil
}

func (s *Service) OperationStatus(ctx context.Context, id string) (domain.OperationSnapshot, error) {
	var result domain.OperationSnapshot
	if err := s.call(ctx, "operation.status", map[string]string{"id": id}, &result); err != nil { return domain.OperationSnapshot{}, err }
	if result.OperationID != id { return domain.OperationSnapshot{}, errors.New("manager returned a mismatched operation") }
	return result, nil
}

func (s *Service) ListConnections(ctx context.Context) ([]domain.Connection, error) {
	var result struct { Connections []domain.Connection `json:"connections"` }
	if err := s.call(ctx, "connections.list", nil, &result); err != nil { return nil, err }
	if result.Connections == nil { result.Connections = []domain.Connection{} }
	return result.Connections, nil
}

func (s *Service) UpdateConnection(ctx context.Context, domainName string, http3 bool) (domain.AcceptedOperation, error) {
	var result domain.AcceptedOperation
	if err := s.call(ctx, "connection.update", map[string]any{"domain": domainName, "http3": http3}, &result); err != nil { return domain.AcceptedOperation{}, err }
	if !operationIDPattern(result.OperationID) || result.Status != "accepted" {
		return domain.AcceptedOperation{}, errors.New("manager returned an invalid connection operation")
	}
	return result, nil
}

func (s *Service) Health(ctx context.Context) error {
	var result map[string]string
	return s.call(ctx, "health", nil, &result)
}

func operationIDPattern(value string) bool {
	if len(value) != 64 { return false }
	for _, ch := range value { if !(ch >= '0' && ch <= '9') && !(ch >= 'a' && ch <= 'f') { return false } }
	return true
}
