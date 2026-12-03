package main

import (
	"context"
	"errors"

	"naiveproxy-panel/internal/application"
	"naiveproxy-panel/internal/domain"
)

var errManagerUnavailable = application.ErrManagerUnavailable
var errClientExportIncomplete = application.ErrClientExportIncomplete

type panelServices struct { manager *managerClient }
type acceptedOperation = domain.AcceptedOperation
type operationSnapshot = domain.OperationSnapshot
type userClientBundleResponse = domain.UserClientBundle

func (s panelServices) service() *application.Service { return application.New(s.manager) }
func (s panelServices) ListUsers(ctx context.Context) ([]string, error) { return s.service().ListUsers(ctx) }
func (s panelServices) UserClients(ctx context.Context, username string) (userClientBundleResponse, error) { return s.service().UserClients(ctx, username) }
func (s panelServices) MutateUser(ctx context.Context, operation, username string, password *string) (acceptedOperation, error) {
	result, err := s.service().MutateUser(ctx, operation, username, password)
	if errors.Is(err, application.ErrUnsupportedOperation) { return acceptedOperation{}, errors.New("unsupported user operation") }
	return result, err
}
func (s panelServices) OperationStatus(ctx context.Context, id string) (operationSnapshot, error) { return s.service().OperationStatus(ctx, id) }
func (s panelServices) ListConnections(ctx context.Context) ([]panelConnection, error) {
	result, err := s.service().ListConnections(ctx)
	if err != nil { return nil, err }
	return result, nil
}
func (s panelServices) UpdateConnection(ctx context.Context, domainName string, http3 bool) (acceptedOperation, error) { return s.service().UpdateConnection(ctx, domainName, http3) }
func (s panelServices) Health(ctx context.Context) error { return s.service().Health(ctx) }
