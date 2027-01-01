package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"time"
)

const (
	managerSocketDefault = "/run/naiveproxy-manager-panel/panel.sock"
	managerMessageLimit  = 64 * 1024
	// Two maximum-size HTML documents can each expand sixfold in JSON.
	managerDecoyMessageLimit = 12*decoyHTMLLimit + 64*1024
	managerCallTimeout       = 5 * time.Second
)

var allowedManagerOperations = map[string]bool{
	"health":             true,
	"panel-bans.status":  true,
	"panel-bans.unban":   true,
	"outbounds.password": true,
	"outbounds.explain": true,
	"connection.confirm": true,
	"users.list":         true,
	"users.activity":     true,
	"users.devices":      true,
	"users.targets":      true,
	"users.edit-link":    true,
	"users.clients":      true,
	"users.subscription": true,
	"subscription.get":   true,
	"routing.get":        true,
	"outbounds.get":      true, "outbounds.update": true, "outbounds.status": true, "outbounds.check": true,
	"wgcf.start": true, "wgcf.poll": true, "outbounds.wireguard": true,
	"routing.update":             true,
	"routing.preview":            true,
	"connections.list":           true,
	"acl.get":                    true,
	"acl.update":                 true,
	"decoy.get":                  true,
	"decoy.update":               true,
	"connection.update":          true,
	"users.create":               true,
	"users.edit":                 true,
	"users.delete":               true,
	"users.rotate":               true,
	"users.rename":               true,
	"users.reset-traffic":        true,
	"users.subscription.rotate":  true,
	"audit.list":                 true,
	"audit.export":               true,
	"audit.policy.get":           true,
	"audit.policy.set":           true,
	"audit.clear":                true,
	"maintenance.install":         true,
 "maintenance.restart":         true,
 "updates.status":             true,
	"users.update":               true,
	"operation.status":           true,
	"diagnostics.caddy.validate": true,
	"diagnostics.local":          true,
	"backups.list":               true,
	"backups.create":             true,
	"backups.delete":             true,
	"backups.restore":            true,
}

type managerRequest struct {
	Operation string          `json:"operation"`
	Payload   json.RawMessage `json:"payload,omitempty"`
}

type managerResponse struct {
	OK    bool            `json:"ok"`
	Data  json.RawMessage `json:"data,omitempty"`
	Error string          `json:"error,omitempty"`
}

type managerClient struct {
	socketPath string
	timeout    time.Duration
}

func newManagerClient(socketPath string) *managerClient {
	if strings.TrimSpace(socketPath) == "" {
		socketPath = managerSocketDefault
	}
	return &managerClient{socketPath: socketPath, timeout: managerCallTimeout}
}

func (c *managerClient) call(ctx context.Context, operation string, payload any, output any) error {
	if c == nil || c.socketPath == "" {
		return errors.New("manager bridge is not configured")
	}
	if !allowedManagerOperations[operation] {
		return errors.New("manager operation is not permitted")
	}
	limit := managerMessageLimit
	payloadLimit := managerMessageLimit / 2
	if operation == "decoy.get" || operation == "decoy.update" {
		limit = managerDecoyMessageLimit
		payloadLimit = decoyRequestLimit - 1024
	}
	if operation == "outbounds.update" || operation == "outbounds.get" || operation == "routing.preview" || operation == "routing.update" || operation == "routing.get" {
		limit = 512 << 10
		payloadLimit = 96 << 10
	}
	if operation == "users.list" || operation == "users.activity" || operation == "users.devices" {
		limit = 64 * 1024 * 1024
	}
	if operation == "audit.list" {
		limit = 4 * 1024 * 1024
	}
	if operation == "audit.export" {
		limit = 40 * 1024 * 1024
	}
	var raw json.RawMessage
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return errors.New("invalid manager request")
		}
		if len(encoded) > payloadLimit {
			return errors.New("manager request is too large")
		}
		raw = encoded
	}
	request, err := json.Marshal(managerRequest{Operation: operation, Payload: raw})
	if err != nil {
		return errors.New("invalid manager request")
	}
	if len(request)+1 > limit {
		return errors.New("manager request is too large")
	}

	timeout := c.timeout
	if timeout <= 0 {
		timeout = managerCallTimeout
	}
	callCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if err := managerSocketPermissions(c.socketPath); err != nil {
		return errors.New("manager bridge socket is missing or has unsafe permissions")
	}
	dialer := net.Dialer{}
	conn, err := dialer.DialContext(callCtx, "unix", c.socketPath)
	if err != nil {
		return fmt.Errorf("manager bridge unavailable: %w", err)
	}
	defer conn.Close()
	if deadline, ok := callCtx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	if _, err := conn.Write(append(request, '\n')); err != nil {
		return errors.New("manager request could not be sent")
	}
	reader := bufio.NewReader(io.LimitReader(conn, int64(limit)+1))
	line, err := reader.ReadBytes('\n')
	if err != nil {
		if errors.Is(err, io.EOF) {
			return errors.New("manager bridge closed without a response")
		}
		return errors.New("manager response could not be read")
	}
	if len(line) > limit {
		return errors.New("manager response is too large")
	}
	var response managerResponse
	decoder := json.NewDecoder(bytes.NewReader(line))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&response); err != nil {
		return errors.New("manager returned an invalid response")
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return errors.New("manager returned trailing response data")
	}
	if !response.OK {
		message := strings.TrimSpace(response.Error)
		if message == "" {
			message = "manager operation failed"
		}
		if len(message) > 256 {
			message = message[:256]
		}
		return errors.New(message)
	}
	if output != nil && len(response.Data) > 0 {
		if err := json.Unmarshal(response.Data, output); err != nil {
			return errors.New("manager returned invalid operation data")
		}
	}
	return nil
}

func managerSocketPermissions(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSocket == 0 {
		return errors.New("manager bridge path is not a socket")
	}
	if info.Mode().Perm()&0007 != 0 {
		return errors.New("manager bridge socket is accessible by other users")
	}
	return nil
}
