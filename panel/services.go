package main

import (
	"context"
	"encoding/json"
	"errors"
	"naiveproxy-panel/internal/accounts"
	"naiveproxy-panel/internal/clientconfig"
	"time"
)

var errManagerUnavailable = errors.New("manager bridge unavailable")
var errClientExportIncomplete = errors.New("client export is incomplete")

type panelServices struct {
	manager *managerClient
}

type acceptedOperation struct {
	OperationID string `json:"operation_id"`
	Status      string `json:"status"`
	Username    string `json:"username,omitempty"`
	BackupID    string `json:"backup_id,omitempty"`
}

type operationSnapshot struct {
	Phase       string `json:"phase,omitempty"`
	Elapsed     string `json:"elapsed_ms,omitempty"`
	OperationID string `json:"operation_id"`
	Status      string `json:"status"`
	Username    string `json:"username,omitempty"`
	BackupID    string `json:"backup_id,omitempty"`
	Error       string `json:"error,omitempty"`
}

func (s panelServices) call(ctx context.Context, operation string, payload any, output any) error {
	if s.manager == nil {
		return errManagerUnavailable
	}
	return s.manager.call(ctx, operation, payload, output)
}

type panelActiveDeviceDetails struct {
	RemoteIP       string    `json:"remote_ip"`
	UserAgent      string    `json:"user_agent"`
	ClientApp      string    `json:"client_app,omitempty"`
	ClientVersion  string    `json:"client_version,omitempty"`
	OS             string    `json:"os,omitempty"`
	CountryCode    string    `json:"country_code,omitempty"`
	Country        string    `json:"country,omitempty"`
	Region         string    `json:"region,omitempty"`
	City           string    `json:"city,omitempty"`
	ASN            uint      `json:"asn,omitempty"`
	ASOrganization string    `json:"as_organization,omitempty"`
	FirstSeen      time.Time `json:"first_seen"`
	LastSeen       time.Time `json:"last_seen"`
}
type panelUser struct {
 Constraints accounts.Constraints `json:"constraints"`
 Activated int64 `json:"activated,omitempty"`
	Revision            string                     `json:"policy_revision,omitempty"`
	Username            string                     `json:"username"`
	ExpiresAt           string                     `json:"expires_at,omitempty"`
	TrafficLimitBytes   int64                      `json:"traffic_limit_bytes"`
	UsedBytes           int64                      `json:"used_bytes"`
	UploadedBytes       int64                      `json:"uploaded_bytes"`
	DownloadedBytes     int64                      `json:"downloaded_bytes"`
	LastRemoteIP        string                     `json:"last_remote_ip,omitempty"`
	LastUserAgent       string                     `json:"last_user_agent,omitempty"`
	LastCountryCode     string                     `json:"last_country_code,omitempty"`
	LastCountry         string                     `json:"last_country,omitempty"`
	LastRegion          string                     `json:"last_region,omitempty"`
	LastCity            string                     `json:"last_city,omitempty"`
	LastASN             uint                       `json:"last_asn,omitempty"`
	LastASOrganization  string                     `json:"last_as_organization,omitempty"`
	ActiveDevices       int64                      `json:"active_devices"`
	ActiveDeviceDetails []panelActiveDeviceDetails `json:"active_device_details,omitempty"`
	Disabled            bool                       `json:"disabled"`
	ActiveSessions      int64                      `json:"active_sessions"`
	LastSeen            time.Time                  `json:"last_seen,omitempty"`
	Online              bool                       `json:"online"`
}

func (s panelServices) ListUsers(ctx context.Context) ([]panelUser, error) {
	return s.directory(ctx, "users.list")
}

func (s panelServices) directory(ctx context.Context, operation string) ([]panelUser, error) {
	var result struct {
		Users   []string `json:"users"`
		Details map[string]struct {
 Constraints accounts.Constraints `json:"constraints"`
 Activated int64 `json:"activated,omitempty"`
			ExpiresAt           string                     `json:"expires_at"`
			TrafficLimitBytes   int64                      `json:"traffic_limit_bytes"`
			UsedBytes           int64                      `json:"used_bytes"`
			UploadedBytes       int64                      `json:"uploaded_bytes"`
			DownloadedBytes     int64                      `json:"downloaded_bytes"`
			LastRemoteIP        string                     `json:"last_remote_ip"`
			LastUserAgent       string                     `json:"last_user_agent"`
			LastCountryCode     string                     `json:"last_country_code"`
			LastCountry         string                     `json:"last_country"`
			LastRegion          string                     `json:"last_region"`
			LastCity            string                     `json:"last_city"`
			LastASN             uint                       `json:"last_asn"`
			LastASOrganization  string                     `json:"last_as_organization"`
			ActiveDevices       int64                      `json:"active_devices"`
			ActiveDeviceDetails []panelActiveDeviceDetails `json:"active_device_details"`
			Disabled            bool                       `json:"disabled"`
			ActiveSessions      int64                      `json:"active_sessions"`
			LastSeen            time.Time                  `json:"last_seen"`
			Online              bool                       `json:"online"`
		} `json:"details"`
	}
	if err := s.call(ctx, operation, nil, &result); err != nil {
		return nil, err
	}
	users := make([]panelUser, 0, len(result.Users))
	for _, username := range result.Users {
		d := result.Details[username]
		users = append(users, panelUser{Constraints:d.Constraints,Activated:d.Activated,Revision: accounts.PolicyRevision(d.ExpiresAt, d.TrafficLimitBytes, d.Disabled), Username: username, ExpiresAt: d.ExpiresAt, TrafficLimitBytes: d.TrafficLimitBytes, UsedBytes: d.UsedBytes, UploadedBytes: d.UploadedBytes, DownloadedBytes: d.DownloadedBytes, LastRemoteIP: d.LastRemoteIP, LastUserAgent: d.LastUserAgent, LastCountryCode: d.LastCountryCode, LastCountry: d.LastCountry, LastRegion: d.LastRegion, LastCity: d.LastCity, LastASN: d.LastASN, LastASOrganization: d.LastASOrganization, ActiveDevices: d.ActiveDevices, ActiveDeviceDetails: d.ActiveDeviceDetails, Disabled: d.Disabled, ActiveSessions: d.ActiveSessions, LastSeen: d.LastSeen, Online: d.Online})
	}
	return users, nil
}

type userSubscriptionResponse struct {
	Token string `json:"token"`
}

func (s panelServices) UserSubscription(ctx context.Context, username string) (string, error) {
	var result userSubscriptionResponse
	if err := s.call(ctx, "users.subscription", map[string]string{"username": username}, &result); err != nil {
		return "", err
	}
	if len(result.Token) != 43 {
		return "", errors.New("manager returned an invalid subscription token")
	}
	return result.Token, nil
}

func (s panelServices) SubscriptionContent(ctx context.Context, token, format string) (string, error) {
	var result struct {
		Content string `json:"content"`
	}
	if format == "" {
		format = "uri"
	}
	if err := s.call(ctx, "subscription.get", map[string]string{"token": token, "format": format}, &result); err != nil {
		return "", err
	}
	if result.Content == "" || len(result.Content) > 16*1024 {
		return "", errors.New("manager returned invalid subscription content")
	}
	return result.Content, nil
}

func (s panelServices) UserClients(ctx context.Context, username string) (userClientBundleResponse, error) {
	var result userClientBundleResponse
	if err := s.call(ctx, "users.clients", map[string]string{"username": username}, &result); err != nil {
		return userClientBundleResponse{}, err
	}
	if result.NaiveLink == "" || result.ShadowrocketLink == "" || result.NaiveQR == "" || result.ShadowrocketQR == "" {
		return userClientBundleResponse{}, errClientExportIncomplete
	}
	return result, nil
}

type userEditFields struct {
	Revision    string
	NewUsername string
	Outbound    *string
}

func (s panelServices) MutateUser(ctx context.Context, operation, username string, password *string, expiresAt string, trafficLimit int64, disabled bool, extra ...userEditFields) (acceptedOperation, error) {
	payload := map[string]any{"username": username}
	if len(extra) > 0 && (operation == "users.create" || operation == "users.edit") {
		if extra[0].Revision != "" {
			payload["policy_revision"] = extra[0].Revision
		}
		if extra[0].Outbound != nil {
			payload["outbound"] = *extra[0].Outbound
		}
		if extra[0].NewUsername != "" {
			payload["new_username"] = extra[0].NewUsername
		}
	}
	switch operation {
	case "users.edit":
		if password != nil {
			payload["password"] = *password
		}
		payload["expires_at"] = expiresAt
		payload["traffic_limit_bytes"] = trafficLimit
		payload["disabled"] = disabled
	case "users.create", "users.rotate":
		if password == nil {
			return acceptedOperation{}, errors.New("password is required")
		}
		payload["password"] = *password
		if operation == "users.create" {
			payload["expires_at"] = expiresAt
			payload["traffic_limit_bytes"] = trafficLimit
			payload["disabled"] = disabled
		}
	case "users.delete":
		if password != nil {
			return acceptedOperation{}, errors.New("password is not accepted")
		}
	case "users.update":
		if password != nil {
			return acceptedOperation{}, errors.New("password is not accepted")
		}
		payload["expires_at"] = expiresAt
		payload["traffic_limit_bytes"] = trafficLimit
		payload["disabled"] = disabled
	default:
		return acceptedOperation{}, errors.New("unsupported user operation")
	}
	var result acceptedOperation
	if err := s.call(ctx, operation, payload, &result); err != nil {
		return acceptedOperation{}, err
	}
	if operation == "users.update" {
		return acceptedOperation{Status: "succeeded", Username: username}, nil
	}
	if !panelOperationIDPattern.MatchString(result.OperationID) || result.Status != "accepted" || result.Username != username {
		return acceptedOperation{}, errors.New("manager returned an invalid user operation")
	}
	return result, nil
}

func (s panelServices) RenameUser(ctx context.Context, username, newUsername string, password *string) (acceptedOperation, error) {
	payload := map[string]any{"username": username, "new_username": newUsername}
	if password != nil {
		payload["password"] = *password
	}
	var result acceptedOperation
	if err := s.call(ctx, "users.rename", payload, &result); err != nil {
		return acceptedOperation{}, err
	}
	if !panelOperationIDPattern.MatchString(result.OperationID) || result.Status != "accepted" || result.Username != username {
		return acceptedOperation{}, errors.New("manager returned invalid rename operation")
	}
	return result, nil
}
func (s panelServices) ResetUserTraffic(ctx context.Context, username string) (acceptedOperation, error) {
	var result acceptedOperation
	if err := s.call(ctx, "users.reset-traffic", map[string]string{"username": username}, &result); err != nil {
		return acceptedOperation{}, err
	}
	if !panelOperationIDPattern.MatchString(result.OperationID) || result.Status != "accepted" || result.Username != username {
		return acceptedOperation{}, errors.New("manager returned invalid traffic reset operation")
	}
	return result, nil
}

func (s panelServices) OperationStatus(ctx context.Context, id string) (operationSnapshot, error) {
	var result operationSnapshot
	if err := s.call(ctx, "operation.status", map[string]string{"id": id}, &result); err != nil {
		return operationSnapshot{}, err
	}
	if result.OperationID != id {
		return operationSnapshot{}, errors.New("manager returned a mismatched operation")
	}
	return result, nil
}

func (s panelServices) ListConnections(ctx context.Context) ([]panelConnection, error) {
	var result struct {
		Connections []panelConnection `json:"connections"`
	}
	if err := s.call(ctx, "connections.list", nil, &result); err != nil {
		return nil, err
	}
	if result.Connections == nil {
		result.Connections = []panelConnection{}
	}
	return result.Connections, nil
}

func (s panelServices) UpdateConnection(ctx context.Context, domain string, http3 bool, uot, tfo *bool, client *clientconfig.Options, port *int, guard ...bool) (acceptedOperation, error) {
	var result acceptedOperation
	payload := map[string]any{"domain": domain, "http3": http3}
	if port != nil {
		payload["listen_port"] = *port
		if len(guard)>0 && guard[0] { payload["confirm_port"]=true }
	}
	if uot != nil && tfo != nil {
		payload["uot"], payload["tfo"] = *uot, *tfo
	}
	if client != nil {
		raw, err := json.Marshal(client)
		if err != nil {
			return result, err
		}
		payload["client_options"] = string(raw)
	}
	if err := s.call(ctx, "connection.update", payload, &result); err != nil {
		return acceptedOperation{}, err
	}
	if !panelOperationIDPattern.MatchString(result.OperationID) || result.Status != "accepted" {
		return acceptedOperation{}, errors.New("manager returned an invalid connection operation")
	}
	return result, nil
}

func (s panelServices) Health(ctx context.Context) error {
	var result map[string]string
	return s.call(ctx, "health", nil, &result)
}

type forwardProxyACLRule struct {
	Action   string   `json:"action"`
	Subjects []string `json:"subjects"`
}

func (s panelServices) ForwardProxyACL(ctx context.Context) (forwardProxyACLResponse, error) {
	var result forwardProxyACLResponse
	if err := s.call(ctx, "acl.get", nil, &result); err != nil {
		return result, err
	}
	if !validACLPreset(result.Preset) {
		return forwardProxyACLResponse{}, errors.New("manager returned invalid ACL preset")
	}
	if result.Rules == nil {
		result.Rules = []forwardProxyACLRule{}
	}
	return result, nil
}
func (s panelServices) UpdateForwardProxyACL(ctx context.Context, preset string) (acceptedOperation, error) {
	var result acceptedOperation
	if !validACLPreset(preset) {
		return result, errors.New("invalid ACL preset")
	}
	if err := s.call(ctx, "acl.update", map[string]string{"preset": preset}, &result); err != nil {
		return result, err
	}
	if !panelOperationIDPattern.MatchString(result.OperationID) || result.Status != "accepted" {
		return acceptedOperation{}, errors.New("manager returned invalid ACL operation")
	}
	return result, nil
}

type backupSummary struct {
	ID        string `json:"id"`
	CreatedAt string `json:"created_at"`
	Size      int64  `json:"size"`
}

func (s panelServices) ListBackups(ctx context.Context) ([]backupSummary, error) {
	var result struct {
		Backups []backupSummary `json:"backups"`
	}
	if err := s.call(ctx, "backups.list", nil, &result); err != nil {
		return nil, err
	}
	if result.Backups == nil {
		result.Backups = []backupSummary{}
	}
	return result.Backups, nil
}
func (s panelServices) StartBackup(ctx context.Context, operation, id string) (acceptedOperation, error) {
	var result acceptedOperation
	var payload any
	if operation == "backups.restore" || operation == "backups.delete" {
		payload = map[string]string{"id": id}
	}
	if err := s.call(ctx, operation, payload, &result); err != nil {
		return acceptedOperation{}, err
	}
	if !panelOperationIDPattern.MatchString(result.OperationID) || result.Status != "accepted" {
		return acceptedOperation{}, errors.New("manager returned invalid backup operation")
	}
	if (operation == "backups.restore" || operation == "backups.delete") && result.BackupID != id {
		return acceptedOperation{}, errors.New("manager returned mismatched backup identifier")
	}
	return result, nil
}

func (s panelServices) ValidateCaddyConfig(ctx context.Context) error {
	var result map[string]string
	if err := s.call(ctx, "diagnostics.caddy.validate", nil, &result); err != nil {
		return err
	}
	if result["status"] != "valid" {
		return errors.New("Caddy configuration is invalid")
	}
	return nil
}

type panelDecoyConfig struct {
	Domains []string          `json:"domains"`
	Sites   map[string]string `json:"sites"`
}
type panelDecoyUpdate struct {
	Domain string `json:"domain"`
	HTML   string `json:"html"`
}

func (s panelServices) DecoyConfig(ctx context.Context) (panelDecoyConfig, error) {
	var result panelDecoyConfig
	if err := s.call(ctx, "decoy.get", nil, &result); err != nil {
		return result, err
	}
	if result.Domains == nil {
		result.Domains = []string{}
	}
	if result.Sites == nil {
		result.Sites = map[string]string{}
	}
	return result, nil
}
func (s panelServices) UpdateDecoy(ctx context.Context, value panelDecoyUpdate) (acceptedOperation, error) {
	var result acceptedOperation
	if err := s.call(ctx, "decoy.update", value, &result); err != nil {
		return acceptedOperation{}, err
	}
	if !panelOperationIDPattern.MatchString(result.OperationID) || result.Status != "accepted" {
		return acceptedOperation{}, errors.New("manager returned invalid decoy operation")
	}
	return result, nil
}
