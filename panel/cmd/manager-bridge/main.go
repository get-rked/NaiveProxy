package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"naiveproxy-panel/internal/accounts"
	"naiveproxy-panel/internal/clientconfig"
	"naiveproxy-panel/internal/manager"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"os/user"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const maxMessageSize = 128 * 1024

// A request carries a single HTML document (up to sixfold JSON escaping).
const maxDecoyMessageSize = 6*decoyHTMLLimit + 64*1024
const maxConcurrentBridgeConnections = 32
const managerCommandTimeout = 300 * time.Second

var usernamePattern = accounts.Username
var passwordPattern = accounts.Password
var connectionIDPattern = regexp.MustCompile("^[a-z0-9][a-z0-9_-]{0,63}$")

type request struct {
	Operation string          `json:"operation"`
	Payload   json.RawMessage `json:"payload,omitempty"`
}

type response struct {
	OK    bool   `json:"ok"`
	Data  any    `json:"data,omitempty"`
	Error string `json:"error,omitempty"`
}

type connectionSnapshot struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Domain      string   `json:"domain"`
	ProbeDomain string   `json:"probe_domain"`
	Port        int      `json:"port"`
	Protocols   []string `json:"protocols"`
}

type statusSnapshot struct {
	Usernames   []string             `json:"usernames"`
	Connections []connectionSnapshot `json:"connections"`
	Server      struct {
		Domain     string                `json:"domain"`
		ListenPort int                   `json:"listen_port"`
		HTTP3      bool                  `json:"http3"`
		UOT        bool                  `json:"uot"`
		TFO        *bool                 `json:"tfo"`
		Client     *clientconfig.Options `json:"client,omitempty"`
	} `json:"server"`
}

type operationRecord struct {
	Operation string
	Phase     string
	Elapsed   time.Duration
	ID        string
	Status    string
	Username  string
	BackupID  string
	Error     string
	Created   time.Time
}

type operationRegistry struct {
	mu     sync.Mutex
	jobs   map[string]operationRecord
	active bool
}

type bridge struct {
	auditDir         string
	policyFile       string
	usageFile        string
	backupRoot       string
	installRoot      string
	lockFile         string
	operationFile    string
	statusFile       string
	clientsDir       string
	subscriptionFile string
	managerCommand   string
	operations       *operationRegistry
	startDelay       time.Duration
	commandTimeout   time.Duration
}

func newOperationRegistry() *operationRegistry {
	return &operationRegistry{jobs: make(map[string]operationRecord)}
}

func (b bridge) handle(req request) response {
	if stableUpdateMutation(req.Operation) && b.stableUpdateActive() {
		return response{Error: "stable update is running; retry after completion"}
	}
	switch req.Operation {
	case "panel-bans.status", "panel-bans.unban":
		return panelBanRequest(req)
	case "connection.confirm":
		var q struct{ ID, Port string }
		if json.Unmarshal(req.Payload,&q)!=nil || len(q.ID)!=64 { return response{Error:"invalid confirmation"} }
		if _,err:=hex.DecodeString(q.ID); err!=nil { return response{Error:"invalid confirmation"} }
		path:="/run/naiveproxy-manager/confirm-"+q.ID
		value,err:=os.ReadFile(path)
		if err!=nil || string(value)!=q.Port || os.Rename(path,"/run/naiveproxy-manager/accepted-"+q.ID)!=nil {
			return response{Error:"confirmation expired"}
		}
		return response{OK:true,Data:true}
	case "health":
		if len(req.Payload) != 0 && string(req.Payload) != "null" {
			return response{Error: "operation does not accept a payload"}
		}
		return response{OK: true, Data: map[string]string{"status": "available"}}
	case "users.devices", "users.targets":
		var q struct{ Username string }
		if decodeOutbound(req.Payload, &q) != nil || (q.Username != "" && !usernamePattern.MatchString(q.Username)) {
			return response{Error: "invalid account"}
		}
		if req.Operation == "users.targets" {
			d, _, err := readOutbound(filepath.Join(filepath.Dir(b.policyFile), "outbounds.json"))
			if err != nil {
				return response{Error: "routes unavailable"}
			}
			names := []string{"direct", "block"}
			for _, e := range d.Config.Exits {
				names = append(names, e.Name)
			}
			for _, g := range d.Config.Groups {
				names = append(names, g.Name)
			}
			return response{OK: true, Data: map[string]any{"names": names, "current": d.Config.Users[q.Username]}}
		}
		snap, err := b.readSnapshot()
		if err == nil {
			for _, name := range snap.Usernames {
				if name != q.Username {
					continue
				}
				rows, err := b.userDetails([]string{name})
				if err != nil {
					break
				}
				return response{OK: true, Data: map[string]any{"active_device_details": rows[name].ActiveDeviceDetails}}
			}
		}
		return response{Error: "device data unavailable"}
	case "users.list", "users.activity":
		if len(req.Payload) != 0 && string(req.Payload) != "null" {
			return response{Error: "operation does not accept a payload"}
		}
		snapshot, err := b.readSnapshot()
		if err != nil {
			return response{Error: "user metadata is unavailable"}
		}
		details, err := b.directory(snapshot.Usernames, req.Operation == "users.activity")
		if err != nil {
			return response{Error: "user metadata is unavailable"}
		}
		return response{OK: true, Data: map[string]any{"users": snapshot.Usernames, "details": details}}
	case "users.clients", "users.edit-link":
		return b.userClientBundle(req)
	case "users.subscription", "users.subscription.rotate":
		subscriptionMutex.Lock()
		defer subscriptionMutex.Unlock()
		return b.subscriptionForUser(req)
	case "audit.list", "audit.export":
		return b.auditList(req)
	case "audit.policy.get", "audit.policy.set", "audit.clear":
		return b.auditManage(req)
	case "maintenance.install", "maintenance.restart":
  return b.maintenance(req)
 case "updates.status":
		return b.updateStatus(req)
	case "subscription.get":
		subscriptionMutex.Lock()
		defer subscriptionMutex.Unlock()
		return b.subscriptionContent(req)
	case "wgcf.start", "wgcf.poll", "outbounds.wireguard":
		return b.wireguardRequest(req)
	case "outbounds.explain", "outbounds.password", "outbounds.get", "outbounds.update", "outbounds.status", "outbounds.check":
		return b.outbounds(req)
	case "routing.get":
		if len(req.Payload) != 0 && string(req.Payload) != "null" {
			return response{Error: "unexpected payload"}
		}
		p, err := b.readClientRouting()
		if err != nil {
			return response{Error: "routing settings unavailable"}
		}
		return response{OK: true, Data: p}
	case "routing.preview":
		return b.previewRouting(req)
	case "routing.update":
		return b.updateClientRouting(req)
	case "decoy.get":
		if len(req.Payload) != 0 && string(req.Payload) != "null" {
			return response{Error: "operation does not accept a payload"}
		}
		cfg, err := b.readDecoyConfig()
		if err != nil {
			return response{Error: "decoy configuration is unavailable"}
		}
		return response{OK: true, Data: cfg}
	case "decoy.update":
		return b.startDecoyChange(req)
	case "connections.list":
		if len(req.Payload) != 0 && string(req.Payload) != "null" {
			return response{Error: "operation does not accept a payload"}
		}
		snapshot, err := b.readSnapshot()
		if err != nil {
			return response{Error: "connection metadata is unavailable"}
		}
		return response{OK: true, Data: map[string][]connectionSnapshot{"connections": snapshot.Connections}}
	case "acl.get":
		if len(req.Payload) != 0 && string(req.Payload) != "null" {
			return response{Error: "operation does not accept a payload"}
		}
		preset, err := b.readACLPreset()
		if err != nil {
			return response{Error: "ACL preset configuration is unavailable"}
		}
		rules, err := b.readForwardProxyACL()
		if err != nil {
			return response{Error: "forwardproxy ACL configuration is unavailable"}
		}
		return response{OK: true, Data: map[string]any{"rules": rules, "preset": preset}}
	case "acl.update":
		return b.startConnectionChange(req)
	case "users.create", "users.edit", "users.delete", "users.rotate", "users.rename", "users.reset-traffic":
		return b.startUserChange(req)
	case "users.update":
		return b.updateUserPolicy(req)
	case "connection.update":
		return b.startConnectionChange(req)
	case "diagnostics.local":
		return b.localDiagnostic(req)
	case "diagnostics.caddy.validate":
		if len(req.Payload) != 0 && string(req.Payload) != "null" {
			return response{Error: "operation does not accept a payload"}
		}
		if err := validateCaddyConfig(b.installRoot); err != nil {
			return response{Error: "Caddy configuration validation failed"}
		}
		return response{OK: true, Data: map[string]string{"status": "valid"}}
	case "backups.list":
		if len(req.Payload) != 0 && string(req.Payload) != "null" {
			return response{Error: "operation does not accept a payload"}
		}
		return b.listBackups()
	case "backups.create":
		if len(req.Payload) != 0 && string(req.Payload) != "null" {
			return response{Error: "operation does not accept a payload"}
		}
		return b.startBackup(req, "backups.create", "")
	case "backups.delete":
		var payload struct {
			ID string `json:"id"`
		}
		d := json.NewDecoder(bytes.NewReader(req.Payload))
		d.DisallowUnknownFields()
		if d.Decode(&payload) != nil || d.Decode(new(any)) != io.EOF || !backupIDPattern.MatchString(payload.ID) {
			return response{Error: "invalid backup identifier"}
		}
		return b.startBackup(req, "backups.delete", payload.ID)
	case "backups.restore":
		var payload struct {
			ID string `json:"id"`
		}
		d := json.NewDecoder(bytes.NewReader(req.Payload))
		d.DisallowUnknownFields()
		if d.Decode(&payload) != nil || d.Decode(new(any)) != io.EOF || !backupIDPattern.MatchString(payload.ID) {
			return response{Error: "invalid backup identifier"}
		}
		return b.startBackup(req, "backups.restore", payload.ID)
	case "operation.status":
		return b.operationStatus(req)
	default:
		return response{Error: "operation is not enabled"}
	}
}

type userChangePayload struct {
	Revision          string  `json:"policy_revision,omitempty"`
	Outbound          *string `json:"outbound,omitempty"`
	Username          string  `json:"username"`
	NewUsername       string  `json:"new_username,omitempty"`
	Password          *string `json:"password,omitempty"`
	ExpiresAt         string  `json:"expires_at,omitempty"`
	TrafficLimitBytes int64   `json:"traffic_limit_bytes,omitempty"`
	Disabled          bool    `json:"disabled,omitempty"`
}

type connectionChangePayload struct {
	Guard bool `json:"confirm_port,omitempty"`
	ListenPort    *int   `json:"listen_port,omitempty"`
	Domain        string `json:"domain"`
	HTTP3         *bool  `json:"http3"`
	UOT           *bool  `json:"uot"`
	TFO           *bool  `json:"tfo"`
	ClientOptions string `json:"client_options,omitempty"`
}

func (b bridge) startConnectionChange(req request) response {
	if b.managerCommand == "" || b.operations == nil {
		return response{Error: "connection management is unavailable"}
	}
	decoder := json.NewDecoder(bytes.NewReader(req.Payload))
	decoder.DisallowUnknownFields()
	switch req.Operation {
	case "acl.update":
		var payload struct {
			Preset string `json:"preset"`
		}
		if err := decoder.Decode(&payload); err != nil || decoder.Decode(new(any)) != io.EOF || !validACLPreset(payload.Preset) {
			return response{Error: "invalid ACL preset"}
		}
	case "connection.update":
		var payload connectionChangePayload
		if err := decoder.Decode(&payload); err != nil || decoder.Decode(new(any)) != io.EOF ||
			(payload.ListenPort != nil && !manager.ValidListenPort(*payload.ListenPort)) || payload.HTTP3 == nil || (payload.UOT == nil) != (payload.TFO == nil) || !validConnectionDomain(payload.Domain) {
			return response{Error: "invalid connection change request"}
		}
		if payload.ClientOptions != "" {
			if _, err := clientconfig.ParseOptions(payload.ClientOptions, *payload.HTTP3); err != nil || payload.UOT == nil {
				return response{Error: "invalid client options"}
			}
		}
	default:
		return response{Error: "invalid configuration change"}
	}
	if err := validateManagerCommand(b.managerCommand); err != nil {
		return response{Error: "connection management is unavailable"}
	}
	encoded, err := json.Marshal(req)
	if err != nil || len(encoded) > maxMessageSize {
		return response{Error: "invalid connection change request"}
	}
	var token [32]byte
	if _, err := rand.Read(token[:]); err != nil {
		return response{Error: "connection management is unavailable"}
	}
	id := hex.EncodeToString(token[:])
	now := time.Now()
	b.operations.mu.Lock()
	if b.operations.active {
		b.operations.mu.Unlock()
		return response{Error: "another manager change is already running"}
	}
	for key, job := range b.operations.jobs {
		if now.Sub(job.Created) > 10*time.Minute && job.Status != "accepted" && job.Status != "running" {
			delete(b.operations.jobs, key)
		}
	}
	b.operations.makeRoom()
	if len(b.operations.jobs) >= 128 {
		b.operations.mu.Unlock()
		return response{Error: "operation history is full; retry later"}
	}
	b.operations.active = true
	b.operations.jobs[id] = operationRecord{Operation: req.Operation, ID: id, Status: "accepted", Created: now}
	b.operations.mu.Unlock()
	go b.runConnectionChange(id, encoded)
	return response{OK: true, Data: map[string]string{
		"operation_id": id,
		"status":       "accepted",
	}}
}

func (b bridge) runConnectionChange(id string, encoded []byte) {
	// Only settings that may interrupt this HTTP response need a short
	// acknowledgement window. User RPCs and client profiles start now.
	if b.startDelay > 0 && b.mayInterrupt(encoded) {
		time.Sleep(b.startDelay)
	}
	b.updateOperation(id, "running")
	timeout := b.commandTimeout
	if timeout <= 0 {
		timeout = managerCommandTimeout
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	var req request
	if err := json.Unmarshal(encoded, &req); err != nil {
		b.updateOperation(id, "failed")
		return
	}
	var arg string
	switch req.Operation {
	case "connection.update":
		arg = "--internal-panel-connection-change"
	case "acl.update":
		arg = "--internal-panel-acl-change"
	default:
		b.updateOperation(id, "failed")
		return
	}
	command := exec.CommandContext(ctx, b.managerCommand, arg)
	if req.Operation == "connection.update" {
		var fields map[string]json.RawMessage
		if json.Unmarshal(req.Payload,&fields)==nil && string(fields["confirm_port"])=="true" {
			delete(fields,"confirm_port")
			req.Payload,_=json.Marshal(fields)
			encoded,_=json.Marshal(req)
			command.Env=append(os.Environ(),"NP_GUARD_ID="+id)
			defer os.Remove("/run/naiveproxy-manager/confirm-"+id)
			defer os.Remove("/run/naiveproxy-manager/accepted-"+id)
		}
	}
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	command.Cancel = func() error {
		if command.Process == nil {
			return os.ErrProcessDone
		}
		err := syscall.Kill(-command.Process.Pid, syscall.SIGTERM)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
	command.WaitDelay = 90 * time.Second
	command.Stdin = bytes.NewReader(encoded)
	command.Stderr = b.progressWriter(id)
	output, err := command.Output()
	succeeded := err == nil && ctx.Err() == nil
	if succeeded {
		var result struct {
			OK bool `json:"ok"`
		}
		resultDecoder := json.NewDecoder(bytes.NewReader(output))
		resultDecoder.DisallowUnknownFields()
		succeeded = resultDecoder.Decode(&result) == nil &&
			resultDecoder.Decode(new(any)) == io.EOF && result.OK
	}
	if succeeded {
		b.updateOperation(id, "succeeded")
	} else {
		b.updateOperationFailure(id, connectionFailure(ctx, err))
	}
}

func (b bridge) startUserChange(req request) response {
	if b.managerCommand == "" || b.operations == nil {
		return response{Error: "user management is unavailable"}
	}
	var payload userChangePayload
	decoder := json.NewDecoder(bytes.NewReader(req.Payload))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&payload); err != nil {
		return response{Error: "invalid user change request"}
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return response{Error: "invalid user change request"}
	}
	if !usernamePattern.MatchString(payload.Username) {
		return response{Error: "invalid username"}
	}
	if payload.Outbound != nil && ((req.Operation != "users.create" && req.Operation != "users.edit") ||
		(*payload.Outbound != "" && !regexp.MustCompile("^[A-Za-z0-9_-]{1,48}$").MatchString(*payload.Outbound))) {
		return response{Error: "invalid outbound"}
	}
	switch req.Operation {
	case "users.edit":
		if payload.Password != nil && !passwordPattern.MatchString(*payload.Password) ||
			payload.NewUsername != "" && (!usernamePattern.MatchString(payload.NewUsername) || payload.NewUsername == payload.Username) ||
			payload.TrafficLimitBytes < 0 {
			return response{Error: "invalid user edit"}
		}
		if payload.ExpiresAt != "" {
			if _, err := time.Parse(time.RFC3339, payload.ExpiresAt); err != nil {
				return response{Error: "invalid expiry"}
			}
		}
	case "users.delete", "users.reset-traffic":
		if payload.Password != nil || payload.NewUsername != "" || payload.ExpiresAt != "" || payload.TrafficLimitBytes != 0 || payload.Disabled {
			return response{Error: "operation accepts only a username"}
		}
	case "users.create", "users.rotate":
		if payload.Password == nil || !passwordPattern.MatchString(*payload.Password) || payload.TrafficLimitBytes < 0 || payload.NewUsername != "" {
			return response{Error: "invalid password or traffic limit"}
		}
		if payload.ExpiresAt != "" {
			if _, err := time.Parse(time.RFC3339, payload.ExpiresAt); err != nil {
				return response{Error: "invalid user expiry"}
			}
		}
	case "users.rename":
		if !usernamePattern.MatchString(payload.NewUsername) || payload.NewUsername == payload.Username || payload.ExpiresAt != "" || payload.TrafficLimitBytes != 0 || payload.Disabled {
			return response{Error: "invalid username change"}
		}
		if payload.Password != nil && !passwordPattern.MatchString(*payload.Password) {
			return response{Error: "invalid password"}
		}
	default:
		return response{Error: "unsupported user operation"}
	}
	if err := validateManagerCommand(b.managerCommand); err != nil {
		return response{Error: "user management is unavailable"}
	}
	// Policy and route are written under the manager flock, after validation.
	managerRaw, err := json.Marshal(payload)
	if err != nil {
		return response{Error: "invalid user change request"}
	}
	managerRequest := request{Operation: req.Operation, Payload: managerRaw}
	encoded, err := json.Marshal(managerRequest)
	if err != nil || len(encoded) > maxMessageSize {
		return response{Error: "invalid user change request"}
	}
	var token [32]byte
	if _, err := rand.Read(token[:]); err != nil {
		return response{Error: "user management is unavailable"}
	}
	id := hex.EncodeToString(token[:])
	now := time.Now()

	b.operations.mu.Lock()
	if b.operations.active {
		b.operations.mu.Unlock()
		return response{Error: "another user change is already running"}
	}
	for key, job := range b.operations.jobs {
		if now.Sub(job.Created) > 10*time.Minute && job.Status != "accepted" && job.Status != "running" {
			delete(b.operations.jobs, key)
		}
	}
	b.operations.makeRoom()
	if len(b.operations.jobs) >= 128 {
		b.operations.mu.Unlock()
		return response{Error: "operation history is full; retry later"}
	}
	b.operations.active = true
	b.operations.jobs[id] = operationRecord{Operation: req.Operation, ID: id, Status: "accepted", Username: payload.Username, Created: now}
	b.operations.mu.Unlock()

	op := req.Operation
	if op == "users.edit" && payload.NewUsername != "" {
		op = "users.rename"
	}
	go b.runUserChange(id, payload.Username, op, encoded)
	return response{OK: true, Data: map[string]string{
		"operation_id": id,
		"status":       "accepted",
		"username":     payload.Username,
	}}
}

func (b bridge) runUserChange(id, username, operation string, encoded []byte) {
	b.updateOperation(id, "running")
	timeout := b.commandTimeout
	if timeout <= 0 {
		timeout = managerCommandTimeout
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	command := exec.CommandContext(ctx, b.managerCommand, "--internal-panel-user-change")
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	command.Cancel = func() error {
		if command.Process == nil {
			return os.ErrProcessDone
		}
		err := syscall.Kill(-command.Process.Pid, syscall.SIGTERM)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
	command.WaitDelay = 90 * time.Second
	command.Stdin = bytes.NewReader(encoded)
	command.Stderr = b.progressWriter(id)
	output, err := command.Output()
	succeeded := err == nil && ctx.Err() == nil
	if succeeded {
		var result struct {
			OK       bool
			Username string
		}
		resultDecoder := json.NewDecoder(bytes.NewReader(output))
		resultDecoder.DisallowUnknownFields()
		succeeded = resultDecoder.Decode(&result) == nil &&
			resultDecoder.Decode(new(any)) == io.EOF && result.OK && result.Username == username
	}
	if succeeded {
		if operation == "users.create" || operation == "users.delete" || operation == "users.rename" {
			subscriptionMutex.Lock()
			b.invalidateSubscription(username)
			subscriptionMutex.Unlock()
		}
		b.updateOperation(id, "succeeded")
	} else {
		failure := "manager command failed; inspect the manager bridge journal"
		if ctx.Err() != nil {
			failure = "manager command timed out"
		} else if err != nil {
			var exitErr *exec.ExitError
			if errors.As(err, &exitErr) {
				failure = fmt.Sprintf("manager command exited with code %d; inspect the manager bridge journal", exitErr.ExitCode())
			}
		}
		b.updateOperationFailure(id, failure)
	}
}

func (b bridge) updateOperation(id, status string) {
	b.setOperationResult(id, status, "")
}

func (b bridge) updateOperationFailure(id, message string) {
	b.setOperationResult(id, "failed", message)
}

func (b bridge) setOperationResult(id, status, message string) {
	b.operations.mu.Lock()
	defer b.operations.mu.Unlock()
	job, ok := b.operations.jobs[id]
	if !ok {
		return
	}
	job.Status = status
	if status == "succeeded" || status == "failed" {
		job.Elapsed = time.Since(job.Created)
		fmt.Fprintf(os.Stderr, "manager operation=%s id=%.12s status=%s elapsed_ms=%d\n", job.Operation, id, status, job.Elapsed.Milliseconds())
	}
	job.Error = message
	b.operations.jobs[id] = job
	if status == "succeeded" || status == "failed" {
		b.operations.active = false
		b.appendAudit("bridge", "operation.finish", job.ID, status)
	}
}

func (b bridge) operationStatus(req request) response {
	if b.operations == nil {
		return response{Error: "operation status is unavailable"}
	}
	var payload struct {
		ID string
	}
	decoder := json.NewDecoder(bytes.NewReader(req.Payload))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&payload); err != nil || decoder.Decode(new(any)) != io.EOF || !regexp.MustCompile("^[a-f0-9]{64}$").MatchString(payload.ID) {
		return response{Error: "invalid operation identifier"}
	}
	b.operations.mu.Lock()
	job, ok := b.operations.jobs[payload.ID]
	b.operations.mu.Unlock()
	if !ok {
		if job, found := readLastBackupOperation(b.operationFile); found && job.ID == payload.ID {
			return response{OK: true, Data: map[string]string{"operation_id": job.ID, "status": job.Status, "backup_id": job.BackupID, "error": job.Error}}
		}
		return response{Error: "operation was not found"}
	}
	return response{OK: true, Data: map[string]string{
		"operation_id": job.ID,
		"status":       job.Status,
		"phase":        job.Phase,
		"elapsed_ms":   strconv.FormatInt(job.Elapsed.Milliseconds(), 10),
		"username":     job.Username,
		"backup_id":    job.BackupID,
		"error":        job.Error,
	}}
}

func validConnectionDomain(domain string) bool {
	domain = strings.TrimSuffix(strings.ToLower(domain), ".")
	if len(domain) < 4 || len(domain) > 253 || !strings.Contains(domain, ".") || net.ParseIP(domain) != nil {
		return false
	}
	for _, label := range strings.Split(domain, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, character := range label {
			if !(character >= 'a' && character <= 'z' || character >= '0' && character <= '9' || character == '-') {
				return false
			}
		}
	}
	return true
}

func validateManagerCommand(path string) error {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return errors.New("manager command path is invalid")
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0022 != 0 || info.Mode()&0111 == 0 {
		return errors.New("manager command file is unsafe")
	}
	requireRootOwnership := os.Geteuid() == 0
	if stat, ok := info.Sys().(*syscall.Stat_t); !ok || (requireRootOwnership && stat.Uid != 0) {
		return errors.New("manager command must be root-owned")
	}

	// A safe file inside an attacker-writable or symlinked parent is not a
	// safe executable: validate every directory used to resolve the path.
	for parent := filepath.Dir(path); ; parent = filepath.Dir(parent) {
		parentInfo, err := os.Lstat(parent)
		if err != nil {
			return err
		}
		if !parentInfo.IsDir() || parentInfo.Mode()&os.ModeSymlink != 0 {
			return errors.New("manager command parent directory is unsafe")
		}
		if parentInfo.Mode().Perm()&0022 != 0 && parentInfo.Mode()&os.ModeSticky == 0 {
			return errors.New("manager command parent directory is writable by others")
		}
		if requireRootOwnership {
			parentStat, ok := parentInfo.Sys().(*syscall.Stat_t)
			if !ok || parentStat.Uid != 0 || (parentInfo.Mode().Perm()&0022 != 0 && parentInfo.Mode()&os.ModeSticky == 0) {
				return errors.New("manager command parent directory must be root-owned and not writable by others")
			}
		}
		if parent == string(filepath.Separator) {
			break
		}
	}
	return nil
}

type userClientBundle struct {
	NaiveLink        string `json:"naive_link"`
	ShadowrocketLink string `json:"shadowrocket_link"`
	NaiveQR          string `json:"naive_qr"`
	ShadowrocketQR   string `json:"shadowrocket_qr"`
}

func (b bridge) userClientBundle(req request) response {
	if b.clientsDir == "" {
		return response{Error: "client exports are unavailable"}
	}
	var payload struct {
		Username string `json:"username"`
	}
	decoder := json.NewDecoder(bytes.NewReader(req.Payload))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&payload); err != nil || decoder.Decode(new(any)) != io.EOF || !usernamePattern.MatchString(payload.Username) {
		return response{Error: "invalid user export request"}
	}
	dirFD, err := syscall.Open(b.clientsDir, syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW|syscall.O_DIRECTORY, 0)
	if err != nil {
		return response{Error: "client exports are unavailable"}
	}
	dir := os.NewFile(uintptr(dirFD), b.clientsDir)
	if dir == nil {
		_ = syscall.Close(dirFD)
		return response{Error: "client export directory is unavailable"}
	}
	defer dir.Close()
	var directoryStat syscall.Stat_t
	if err := syscall.Fstat(dirFD, &directoryStat); err != nil ||
		directoryStat.Mode&syscall.S_IFMT != syscall.S_IFDIR ||
		directoryStat.Uid != uint32(os.Geteuid()) ||
		directoryStat.Mode&0777 != 0700 {
		return response{Error: "client export directory is unsafe"}
	}
	entries, err := dir.ReadDir(-1)
	if err != nil {
		return response{Error: "client exports are unavailable"}
	}
	// One directory walk, with exact username matching and duplicate rejection.
	var index string
	files := map[string]string{}
	for _, entry := range entries {
		name := entry.Name()
		kind, tail, found := strings.Cut(name, "-")
		if !found || (kind != "naive" && kind != "shadowrocket") {
			continue
		}
		if len(tail) < 5 || tail[3] != '-' {
			continue
		}
		ext := filepath.Ext(tail)
		if (ext != ".uri" && ext != ".png") || strings.TrimSuffix(tail[4:], ext) != payload.Username {
			continue
		}
		if req.Operation == "users.edit-link" && kind+ext != "naive.uri" {
			continue
		}
		if strings.Trim(tail[:3], "0123456789") != "" {
			continue
		}
		if files[kind+ext] != "" || index != "" && index != tail[:3] {
			return response{Error: "ambiguous client export"}
		}
		index = tail[:3]
		files[kind+ext] = name
	}
	naiveURI, shadowURI := files["naive.uri"], files["shadowrocket.uri"]
	naivePNG, shadowPNG := files["naive.png"], files["shadowrocket.png"]
	if naiveURI == "" || req.Operation != "users.edit-link" && len(files) != 4 {
		return response{Error: "client exports were not found for this user"}
	}
	readArtifact := func(name string, maxSize int64) ([]byte, error) {
		fd, err := syscall.Openat(dirFD, name, syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
		if err != nil {
			return nil, err
		}
		file := os.NewFile(uintptr(fd), name)
		if file == nil {
			_ = syscall.Close(fd)
			return nil, errors.New("client artifact could not be opened")
		}
		defer file.Close()
		var stat syscall.Stat_t
		if err := syscall.Fstat(fd, &stat); err != nil ||
			stat.Mode&syscall.S_IFMT != syscall.S_IFREG ||
			stat.Uid != uint32(os.Geteuid()) ||
			stat.Mode&0777 != 0600 ||
			stat.Size < 1 || stat.Size > maxSize {
			return nil, errors.New("client artifact is unsafe")
		}
		return io.ReadAll(io.LimitReader(file, maxSize+1))
	}
	naiveLink, err1 := readArtifact(naiveURI, 4096)
	if req.Operation == "users.edit-link" {
		link := strings.TrimSpace(string(naiveLink))
		if err1 != nil || !strings.HasPrefix(link, "naive+https://") {
			return response{Error: "client export unavailable"}
		}
		return response{OK: true, Data: map[string]string{"naive_link": link}}
	}
	shadowLink, err2 := readArtifact(shadowURI, 4096)
	naiveImage, err3 := readArtifact(naivePNG, 8192)
	shadowImage, err4 := readArtifact(shadowPNG, 8192)
	if err1 != nil || err2 != nil || err3 != nil || err4 != nil {
		return response{Error: "client exports could not be read safely"}
	}
	naiveValue, shadowValue := strings.TrimSpace(string(naiveLink)), strings.TrimSpace(string(shadowLink))
	pngSignature := []byte{137, 80, 78, 71, 13, 10, 26, 10}
	if !strings.HasPrefix(naiveValue, "naive+https://") ||
		!strings.HasPrefix(shadowValue, "http2://") ||
		len(naiveValue) > 4096 || len(shadowValue) > 4096 ||
		!bytes.HasPrefix(naiveImage, pngSignature) || !bytes.HasPrefix(shadowImage, pngSignature) {
		return response{Error: "client exports have an invalid format"}
	}
	return response{OK: true, Data: userClientBundle{
		NaiveLink:        naiveValue,
		ShadowrocketLink: shadowValue,
		NaiveQR:          base64.StdEncoding.EncodeToString(naiveImage),
		ShadowrocketQR:   base64.StdEncoding.EncodeToString(shadowImage),
	}}
}

type forwardProxyACLRule struct {
	Action   string   `json:"action"`
	Subjects []string `json:"subjects"`
}

func validACLPreset(value string) bool {
	return value == "basic" || value == "balanced" || value == "maximum"
}

func (b bridge) readACLPreset() (string, error) {
	path := filepath.Join(b.installRoot, "config", "settings.json")
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return "", err
	}
	file := os.NewFile(uintptr(fd), path)
	if file == nil {
		_ = syscall.Close(fd)
		return "", errors.New("settings unavailable")
	}
	defer file.Close()
	st, err := file.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Mode().Perm() != 0600 || st.Size() > 1<<20 {
		return "", errors.New("unsafe settings file")
	}
	if os.Geteuid() == 0 {
		owner, ok := st.Sys().(*syscall.Stat_t)
		if !ok || owner.Uid != 0 {
			return "", errors.New("settings must be root-owned")
		}
	}
	var doc struct {
		Egress *struct {
			Preset *string `json:"acl_preset"`
		} `json:"egress"`
	}
	decoder := json.NewDecoder(io.LimitReader(file, 1<<20))
	if err := decoder.Decode(&doc); err != nil || decoder.Decode(new(any)) != io.EOF || doc.Egress == nil {
		return "", errors.New("invalid ACL settings")
	}
	if doc.Egress.Preset == nil {
		return "maximum", nil
	}
	if !validACLPreset(*doc.Egress.Preset) {
		return "", errors.New("invalid ACL preset")
	}
	return *doc.Egress.Preset, nil
}

func (b bridge) readForwardProxyACL() ([]forwardProxyACLRule, error) {
	path := filepath.Join(b.installRoot, "config", "Caddyfile")
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0022 != 0 || info.Size() > 256*1024 {
		return nil, errors.New("unsafe Caddyfile")
	}
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, err
	}
	file := os.NewFile(uintptr(fd), path)
	if file == nil {
		_ = syscall.Close(fd)
		return nil, errors.New("Caddyfile could not be opened")
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil {
		return nil, err
	}
	stat, ok := opened.Sys().(*syscall.Stat_t)
	if !ok || (os.Geteuid() == 0 && stat.Uid != 0) || !opened.Mode().IsRegular() || opened.Mode().Perm()&0022 != 0 || opened.Size() > 256*1024 {
		return nil, errors.New("Caddyfile ownership or permissions are unsafe")
	}
	scanner := bufio.NewScanner(io.LimitReader(file, 256*1024+1))
	scanner.Buffer(make([]byte, 4096), 64*1024)
	inACL := false
	foundForwardProxy := false
	var rules []forwardProxyACLRule
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "forward_proxy") && strings.Contains(line, "{") {
			foundForwardProxy = true
		}
		if foundForwardProxy && line == "acl {" {
			inACL = true
			continue
		}
		if inACL {
			if line == "}" {
				inACL = false
				break
			}
			fields := strings.Fields(line)
			if len(fields) < 2 || (fields[0] != "allow" && fields[0] != "deny") {
				continue
			}
			rules = append(rules, forwardProxyACLRule{Action: fields[0], Subjects: append([]string(nil), fields[1:]...)})
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if !foundForwardProxy {
		// With no configured users the generated Caddyfile has no proxy handler.
		if snapshot, err := b.readSnapshot(); err == nil && len(snapshot.Usernames) == 0 {
			return []forwardProxyACLRule{}, nil
		}
	}
	if !foundForwardProxy || len(rules) == 0 {
		return nil, errors.New("forwardproxy ACL rules were not found")
	}
	return rules, nil
}

func (b bridge) readSnapshot() (statusSnapshot, error) {
	var snapshot statusSnapshot
	info, err := os.Lstat(b.statusFile)
	if err != nil {
		return snapshot, err
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0022 != 0 {
		return snapshot, errors.New("unsafe status file")
	}
	fd, err := syscall.Open(b.statusFile, syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return snapshot, err
	}
	file := os.NewFile(uintptr(fd), b.statusFile)
	if file == nil {
		_ = syscall.Close(fd)
		return snapshot, errors.New("status file could not be opened safely")
	}
	defer file.Close()
	openedInfo, err := file.Stat()
	if err != nil {
		return snapshot, err
	}
	openedStat, ok := openedInfo.Sys().(*syscall.Stat_t)
	if !ok || (os.Geteuid() == 0 && openedStat.Uid != 0) || !openedInfo.Mode().IsRegular() || openedInfo.Mode().Perm()&0022 != 0 {
		return snapshot, errors.New("status file ownership or permissions are unsafe")
	}
	decoder := json.NewDecoder(io.LimitReader(file, maxMessageSize))
	if err := decoder.Decode(&snapshot); err != nil {
		return snapshot, err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return snapshot, errors.New("status snapshot contains trailing data")
	}
	for _, username := range snapshot.Usernames {
		if !usernamePattern.MatchString(username) {
			return statusSnapshot{}, errors.New("invalid username in status metadata")
		}
	}
	if len(snapshot.Usernames) > 500 {
		return statusSnapshot{}, errors.New("too many users in status metadata")
	}
	if snapshot.Connections == nil && snapshot.Server.Domain != "" && snapshot.Server.ListenPort > 0 {
		protocols := []string{"http2"}
		if snapshot.Server.HTTP3 {
			protocols = append(protocols, "http3")
		}
		snapshot.Connections = []connectionSnapshot{{
			ID: "primary", Name: "Основное подключение", Domain: snapshot.Server.Domain,
			Port: snapshot.Server.ListenPort, Protocols: protocols,
		}}
	}
	if len(snapshot.Connections) > 1 {
		return statusSnapshot{}, errors.New("only one primary connection is supported")
	}
	seenIDs := make(map[string]bool, len(snapshot.Connections))
	seenEndpoints := make(map[string]bool, len(snapshot.Connections))
	for _, connection := range snapshot.Connections {
		if connection.ID != "primary" || !connectionIDPattern.MatchString(connection.ID) ||
			len(connection.Name) == 0 || len(connection.Name) > 80 || strings.ContainsAny(connection.Name, "\r\n\t") ||
			!validConnectionDomain(connection.Domain) || (connection.ProbeDomain != "" && (!validConnectionDomain(connection.ProbeDomain) || strings.EqualFold(connection.Domain, connection.ProbeDomain))) || connection.Port < 1 || connection.Port > 65535 ||
			seenIDs[connection.ID] {
			return statusSnapshot{}, errors.New("invalid connection in status metadata")
		}
		seenIDs[connection.ID] = true
		endpoint := strings.ToLower(connection.Domain) + ":" + strconv.Itoa(connection.Port)
		if seenEndpoints[endpoint] {
			return statusSnapshot{}, errors.New("duplicate connection endpoint in status metadata")
		}
		seenEndpoints[endpoint] = true
		if len(connection.Protocols) == 0 || len(connection.Protocols) > 2 {
			return statusSnapshot{}, errors.New("invalid connection protocols in status metadata")
		}
		protocols := make(map[string]bool)
		for _, protocol := range connection.Protocols {
			if protocol != "http2" && protocol != "http3" || protocols[protocol] {
				return statusSnapshot{}, errors.New("invalid connection protocol in status metadata")
			}
			protocols[protocol] = true
		}
		if !protocols["http2"] {
			return statusSnapshot{}, errors.New("HTTP/2 must be enabled for a connection")
		}
	}
	return snapshot, nil
}

func serveConnection(conn net.Conn, b bridge) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	reader := bufio.NewReader(io.LimitReader(conn, maxDecoyMessageSize+1))
	line, err := reader.ReadBytes('\n')
	if err != nil || len(line) > maxDecoyMessageSize {
		_ = json.NewEncoder(conn).Encode(response{Error: "invalid request"})
		return
	}
	var req request
	decoder := json.NewDecoder(strings.NewReader(string(line)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil {
		_ = json.NewEncoder(conn).Encode(response{Error: "invalid request"})
		return
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		_ = json.NewEncoder(conn).Encode(response{Error: "invalid request"})
		return
	}
	if len(line) > maxMessageSize && req.Operation != "decoy.update" {
		_ = json.NewEncoder(conn).Encode(response{Error: "invalid request"})
		return
	}
	started := time.Now()
	result := b.handle(req)
	logChangeDuration(os.Stderr, req.Operation, result.OK, time.Since(started))
	b.auditRequest(conn, req, result)
	_ = json.NewEncoder(conn).Encode(result)
}

func prepareSocket(path, group string) (net.Listener, error) {
	if os.Geteuid() != 0 {
		return nil, errors.New("manager bridge must run as root")
	}
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return nil, errors.New("socket path must be a clean absolute path")
	}
	parent := filepath.Dir(path)
	parentInfo, err := os.Lstat(parent)
	if err != nil || !parentInfo.IsDir() || parentInfo.Mode()&os.ModeSymlink != 0 || parentInfo.Mode().Perm()&0022 != 0 {
		return nil, errors.New("socket parent directory is unsafe")
	}
	parentStat, ok := parentInfo.Sys().(*syscall.Stat_t)
	if !ok || parentStat.Uid != 0 {
		return nil, errors.New("socket parent directory must be root-owned")
	}
	g, err := user.LookupGroup(group)
	if err != nil {
		return nil, fmt.Errorf("panel group not found: %w", err)
	}
	gid, err := strconv.Atoi(g.Gid)
	if err != nil {
		return nil, errors.New("invalid panel group id")
	}
	if existing, err := os.Lstat(path); err == nil {
		existingStat, ok := existing.Sys().(*syscall.Stat_t)
		if !ok || existingStat.Uid != 0 || existing.Mode()&os.ModeSocket == 0 {
			return nil, errors.New("refusing to replace untrusted socket path")
		}
		if err := os.Remove(path); err != nil {
			return nil, err
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	listener, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	if err := os.Chown(path, 0, gid); err != nil {
		listener.Close()
		os.Remove(path)
		return nil, err
	}
	if err := os.Chmod(path, 0660); err != nil {
		listener.Close()
		os.Remove(path)
		return nil, err
	}
	return listener, nil
}

func main() {
 if len(os.Args)>1 && os.Args[1]=="--snapshot" {
  if err:=snapshotConsole(os.Args[2:]);err!=nil{fmt.Fprintln(os.Stderr,err);os.Exit(1)}
  return
 }
	if len(os.Args) > 1 && os.Args[1] == "--local" {
		manager.Main(os.Args[2:])
		return
	}
	// Older installers may still use the original entry point during an upgrade.
	if len(os.Args) == 5 && os.Args[1] == "--render-clients" {
		manager.Main(append([]string{"legacy-clients"}, os.Args[2:]...))
		return
	}
	socket := flag.String("socket", "/run/naiveproxy-manager-panel/panel.sock", "Unix socket path")
	statusFile := flag.String("status-file", "/opt/NaiveProxy/panel-data/panel-status.json", "sanitized panel status snapshot")
	clientsDir := flag.String("clients-dir", "/opt/NaiveProxy/clients", "private client export directory")
	subscriptionFile := flag.String("subscription-file", "/opt/NaiveProxy/panel-data/subscriptions.json", "root-only subscription token storage")
	group := flag.String("group", "naiveproxy-panel", "panel access group")
	panelUser := flag.String("panel-user", "naiveproxy-panel", "only non-root account allowed to use manager RPC")
	managerCommand := flag.String("manager-command", "/opt/NaiveProxy/bin/naiveproxy-manager", "fixed root manager command for user changes")
	policyFile := flag.String("policy-file", "/opt/NaiveProxy/config/users-policy.json", "root-owned user policy file")
	usageFile := flag.String("usage-file", "/opt/NaiveProxy/data/caddy/user-usage.json", "proxy user traffic usage file")
	backupRoot := flag.String("backup-root", "/opt/NaiveProxy/backups", "root-only backup storage directory")
	installRoot := flag.String("install-root", "/opt/NaiveProxy", "NaiveProxy installation root")
	operationFile := flag.String("operation-file", "/run/lock/naiveproxy-manager-bridge-operations.json", "persistent backup operation status")
	lockFile := flag.String("lock-file", "/run/lock/naiveproxy-manager.lock", "manager transaction lock file")
	auditDir := flag.String("audit-dir", "", "root audit directory (defaults to install-root/audit)")
	auditLegacyDir := flag.String("audit-legacy-dir", "", "legacy config directory (defaults to install-root/config)")
	auditCLIAction := flag.String("audit-cli-action", "", "append fixed CLI event and exit")
	auditCLIStatus := flag.String("audit-cli-status", "", "CLI event result")
	flag.Parse()
	if *auditLegacyDir == "" {
		*auditLegacyDir = filepath.Join(*installRoot, "config")
	}
	auditBridge := bridge{installRoot: *installRoot, auditDir: *auditDir}
	if err := auditBridge.initializeAudit(*auditLegacyDir); err != nil {
		fmt.Fprintln(os.Stderr, "audit initialization:", err)
		os.Exit(1)
	}
	if *auditCLIAction != "" {
		if os.Geteuid() != 0 || len(*auditCLIAction) > 100 || len(*auditCLIStatus) > 32 || strings.Trim(*auditCLIAction, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789._-") != "" || *auditCLIStatus == "" || strings.Trim(*auditCLIStatus, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789._-") != "" {
			os.Exit(2)
		}
		b := bridge{installRoot: *installRoot, auditDir: *auditDir}
		if err := b.maintainAudit(); err != nil {
			fmt.Fprintln(os.Stderr, "audit maintenance:", err)
		}
		if err := b.writeAudit("cli", *auditCLIAction, "", *auditCLIStatus); err != nil {
			fmt.Fprintln(os.Stderr, "audit append:", err)
			os.Exit(1)
		}
		return
	}
	panelUID, err := resolvePanelUID(*panelUser)
	if err != nil {
		fmt.Fprintln(os.Stderr, "invalid panel service identity:", err)
		os.Exit(1)
	}

	listener, err := prepareSocket(*socket, *group)
	if err != nil {
		fmt.Fprintln(os.Stderr, "manager bridge could not start:", err)
		os.Exit(1)
	}
	defer func() {
		listener.Close()
		os.Remove(*socket)
	}()

	if err := validateManagerCommand(*managerCommand); err != nil {
		fmt.Fprintln(os.Stderr, "manager command is unavailable or unsafe")
		os.Exit(1)
	}
	bridge := bridge{auditDir: *auditDir, statusFile: *statusFile, clientsDir: *clientsDir, subscriptionFile: *subscriptionFile, managerCommand: *managerCommand, operations: newOperationRegistry(), startDelay: 200 * time.Millisecond, backupRoot: *backupRoot, installRoot: *installRoot, lockFile: *lockFile, operationFile: *operationFile, policyFile: *policyFile, usageFile: *usageFile}
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			if err := bridge.maintainAudit(); err != nil {
				fmt.Fprintln(os.Stderr, "audit maintenance:", err)
			}
			<-ticker.C
		}
	}()
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-signals
		listener.Close()
	}()

	connectionSlots := make(chan struct{}, maxConcurrentBridgeConnections)
	for {
		conn, err := listener.Accept()
		if err != nil {
			if strings.Contains(err.Error(), "closed network connection") {
				return
			}
			fmt.Fprintln(os.Stderr, "manager bridge accept failed")
			continue
		}
		if !allowedPeer(conn, panelUID) {
			_ = conn.Close()
			continue
		}
		select {
		case connectionSlots <- struct{}{}:
			go func() {
				defer func() { <-connectionSlots }()
				serveConnection(conn, bridge)
			}()
		default:
			_ = conn.SetWriteDeadline(time.Now().Add(100 * time.Millisecond))
			_ = json.NewEncoder(conn).Encode(response{Error: "manager bridge is busy"})
			_ = conn.Close()
		}
	}
}

type accountPolicy struct {
 Constraints accounts.Constraints `json:"constraints"`
	ExpiresAt         string `json:"expires_at,omitempty"`
	TrafficLimitBytes int64  `json:"traffic_limit_bytes,omitempty"`
	Disabled          bool   `json:"disabled,omitempty"`
}
type accountPolicyDocument struct {
	Users map[string]accountPolicy `json:"users"`
}
type activeDeviceDetails struct {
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
	Active         bool      `json:"active"`
	FirstSeen      time.Time `json:"first_seen"`
	LastSeen       time.Time `json:"last_seen"`
}

func (d *activeDeviceDetails) UnmarshalJSON(data []byte) error {
	var v struct {
		Active            bool       `json:"active"`
		RemoteIP          *string    `json:"remote_ip"`
		OldRemoteIP       *string    `json:"RemoteIP"`
		UserAgent         *string    `json:"user_agent"`
		OldUserAgent      *string    `json:"UserAgent"`
		ClientApp         *string    `json:"client_app"`
		OldClientApp      *string    `json:"ClientApp"`
		ClientVersion     *string    `json:"client_version"`
		OldClientVersion  *string    `json:"ClientVersion"`
		OS                *string    `json:"os"`
		OldOS             *string    `json:"OS"`
		CountryCode       *string    `json:"country_code"`
		OldCountryCode    *string    `json:"CountryCode"`
		Country           *string    `json:"country"`
		OldCountry        *string    `json:"Country"`
		Region            *string    `json:"region"`
		OldRegion         *string    `json:"Region"`
		City              *string    `json:"city"`
		OldCity           *string    `json:"City"`
		ASN               *uint      `json:"asn"`
		OldASN            *uint      `json:"ASN"`
		ASOrganization    *string    `json:"as_organization"`
		OldASOrganization *string    `json:"ASOrganization"`
		FirstSeen         *time.Time `json:"first_seen"`
		OldFirstSeen      *time.Time `json:"FirstSeen"`
		LastSeen          *time.Time `json:"last_seen"`
		OldLastSeen       *time.Time `json:"LastSeen"`
	}
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	choose := func(a, b *string) string {
		if a != nil {
			return *a
		}
		if b != nil {
			return *b
		}
		return ""
	}
	chooseTime := func(a, b *time.Time) time.Time {
		if a != nil {
			return *a
		}
		if b != nil {
			return *b
		}
		return time.Time{}
	}
	chooseUint := func(a, b *uint) uint {
		if a != nil {
			return *a
		}
		if b != nil {
			return *b
		}
		return 0
	}
	d.Active = v.Active
	d.RemoteIP = choose(v.RemoteIP, v.OldRemoteIP)
	d.UserAgent = choose(v.UserAgent, v.OldUserAgent)
	d.ClientApp = choose(v.ClientApp, v.OldClientApp)
	d.ClientVersion = choose(v.ClientVersion, v.OldClientVersion)
	d.OS = choose(v.OS, v.OldOS)
	d.CountryCode = choose(v.CountryCode, v.OldCountryCode)
	d.Country = choose(v.Country, v.OldCountry)
	d.Region = choose(v.Region, v.OldRegion)
	d.City = choose(v.City, v.OldCity)
	d.ASN = chooseUint(v.ASN, v.OldASN)
	d.ASOrganization = choose(v.ASOrganization, v.OldASOrganization)
	d.FirstSeen = chooseTime(v.FirstSeen, v.OldFirstSeen)
	d.LastSeen = chooseTime(v.LastSeen, v.OldLastSeen)
	return nil
}

type accountUsage struct {
 Activated int64 `json:"activated,omitempty"`
	LastActivity        time.Time             `json:"last_activity"`
	UsedBytes           int64                 `json:"used_bytes"`
	UploadedBytes       int64                 `json:"uploaded_bytes"`
	DownloadedBytes     int64                 `json:"downloaded_bytes"`
	ActiveSessions      int64                 `json:"active_sessions"`
	ActiveDevices       int64                 `json:"active_devices"`
	ActiveDeviceDetails []activeDeviceDetails `json:"active_device_details,omitempty"`
	LastSeen            time.Time             `json:"last_seen,omitempty"`
	LastRemoteIP        string                `json:"last_remote_ip,omitempty"`
	LastUserAgent       string                `json:"last_user_agent,omitempty"`
	LastCountryCode     string                `json:"last_country_code,omitempty"`
	LastCountry         string                `json:"last_country,omitempty"`
	LastRegion          string                `json:"last_region,omitempty"`
	LastCity            string                `json:"last_city,omitempty"`
	LastASN             uint                  `json:"last_asn,omitempty"`
	LastASOrganization  string                `json:"last_as_organization,omitempty"`
}
type accountUsageDocument struct {
	Users map[string]accountUsage `json:"users"`
}

// Keep legacy and current field precedence identical for both API views.
// The compact decoder validates the surrounding JSON without copying device arrays.
type omittedDevices struct{}

func (*omittedDevices) UnmarshalJSON([]byte) error { return nil }

type usageRecord[D any] struct {
 Activated int64 `json:"activated,omitempty"`
	Used              *int64     `json:"used_bytes"`
	OldUsed           *int64     `json:"UsedBytes"`
	Uploaded          *int64     `json:"uploaded_bytes"`
	OldUploaded       *int64     `json:"UploadedBytes"`
	Downloaded        *int64     `json:"downloaded_bytes"`
	OldDownloaded     *int64     `json:"DownloadedBytes"`
	Sessions          *int64     `json:"active_sessions"`
	OldSessions       *int64     `json:"ActiveSessions"`
	Devices           *int64     `json:"active_devices"`
	OldDevices        *int64     `json:"ActiveDevices"`
	DeviceDetails     D          `json:"active_device_details"`
	OldDeviceDetails  D          `json:"ActiveDeviceDetails"`
	Activity          time.Time  `json:"last_activity"`
	Seen              *time.Time `json:"last_seen"`
	OldSeen           *time.Time `json:"LastSeen"`
	RemoteIP          *string    `json:"last_remote_ip"`
	OldRemoteIP       *string    `json:"LastRemoteIP"`
	UserAgent         *string    `json:"last_user_agent"`
	OldUserAgent      *string    `json:"LastUserAgent"`
	CountryCode       *string    `json:"last_country_code"`
	OldCountryCode    *string    `json:"LastCountryCode"`
	Country           *string    `json:"last_country"`
	OldCountry        *string    `json:"LastCountry"`
	Region            *string    `json:"last_region"`
	OldRegion         *string    `json:"LastRegion"`
	City              *string    `json:"last_city"`
	OldCity           *string    `json:"LastCity"`
	ASN               *uint      `json:"last_asn"`
	OldASN            *uint      `json:"LastASN"`
	ASOrganization    *string    `json:"last_as_organization"`
	OldASOrganization *string    `json:"LastASOrganization"`
}

func (u *accountUsage) UnmarshalJSON(data []byte) error {
	var v usageRecord[[]activeDeviceDetails]
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	*u = v.summary()
	u.ActiveDeviceDetails = v.DeviceDetails
	if u.ActiveDeviceDetails == nil {
		u.ActiveDeviceDetails = v.OldDeviceDetails
	}
	return nil
}

func (v *usageRecord[D]) summary() accountUsage {
	var u accountUsage
 u.Activated=v.Activated
	chooseInt := func(a, b *int64) int64 {
		if a != nil {
			return *a
		}
		if b != nil {
			return *b
		}
		return 0
	}
	chooseString := func(a, b *string) string {
		if a != nil {
			return *a
		}
		if b != nil {
			return *b
		}
		return ""
	}
	chooseTime := func(a, b *time.Time) time.Time {
		if a != nil {
			return *a
		}
		if b != nil {
			return *b
		}
		return time.Time{}
	}
	u.UsedBytes = chooseInt(v.Used, v.OldUsed)
	u.UploadedBytes = chooseInt(v.Uploaded, v.OldUploaded)
	u.DownloadedBytes = chooseInt(v.Downloaded, v.OldDownloaded)
	u.ActiveSessions = chooseInt(v.Sessions, v.OldSessions)
	u.ActiveDevices = chooseInt(v.Devices, v.OldDevices)
	u.LastSeen = chooseTime(v.Seen, v.OldSeen)
	u.LastActivity = v.Activity
	u.LastRemoteIP = chooseString(v.RemoteIP, v.OldRemoteIP)
	u.LastUserAgent = chooseString(v.UserAgent, v.OldUserAgent)
	u.LastCountryCode = chooseString(v.CountryCode, v.OldCountryCode)
	u.LastCountry = chooseString(v.Country, v.OldCountry)
	u.LastRegion = chooseString(v.Region, v.OldRegion)
	u.LastCity = chooseString(v.City, v.OldCity)
	if v.ASN != nil {
		u.LastASN = *v.ASN
	} else if v.OldASN != nil {
		u.LastASN = *v.OldASN
	}
	u.LastASOrganization = chooseString(v.ASOrganization, v.OldASOrganization)
	return u
}

type userDetails struct {
 Activated int64 `json:"activated,omitempty"`
 Constraints accounts.Constraints `json:"constraints"`
	ExpiresAt           string                `json:"expires_at,omitempty"`
	TrafficLimitBytes   int64                 `json:"traffic_limit_bytes"`
	UsedBytes           int64                 `json:"used_bytes"`
	UploadedBytes       int64                 `json:"uploaded_bytes"`
	DownloadedBytes     int64                 `json:"downloaded_bytes"`
	Disabled            bool                  `json:"disabled"`
	ActiveSessions      int64                 `json:"active_sessions"`
	ActiveDevices       int64                 `json:"active_devices"`
	ActiveDeviceDetails []activeDeviceDetails `json:"active_device_details,omitempty"`
	LastSeen            time.Time             `json:"last_seen,omitempty"`
	Online              bool                  `json:"online"`
	LastRemoteIP        string                `json:"last_remote_ip,omitempty"`
	LastUserAgent       string                `json:"last_user_agent,omitempty"`
	LastCountryCode     string                `json:"last_country_code,omitempty"`
	LastCountry         string                `json:"last_country,omitempty"`
	LastRegion          string                `json:"last_region,omitempty"`
	LastCity            string                `json:"last_city,omitempty"`
	LastASN             uint                  `json:"last_asn,omitempty"`
	LastASOrganization  string                `json:"last_as_organization,omitempty"`
}

func readJSONFile(path string, limit int64, output any) error {
	if path == "" {
		return nil
	}
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	file := os.NewFile(uintptr(fd), path)
	if file == nil {
		_ = syscall.Close(fd)
		return errors.New("metadata file could not be opened safely")
	}
	defer file.Close()
	var stat syscall.Stat_t
	if err := syscall.Fstat(fd, &stat); err != nil || stat.Mode&syscall.S_IFMT != syscall.S_IFREG || stat.Mode&0022 != 0 {
		return errors.New("unsafe metadata file")
	}
	var source io.Reader = file
	if limit > 0 {
		source = io.LimitReader(file, limit)
	}
	decoder := json.NewDecoder(source)
	if err := decoder.Decode(output); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return errors.New("metadata has trailing data")
	}
	return nil
}

func (b bridge) userDetails(usernames []string) (map[string]userDetails, error) {
	return b.directory(usernames, false)
}

func (b bridge) directory(usernames []string, compact bool) (map[string]userDetails, error) {
	policies := accountPolicyDocument{Users: map[string]accountPolicy{}}
	usage := accountUsageDocument{Users: map[string]accountUsage{}}
	if b.policyFile != "" {
		if _, err := os.Lstat(b.policyFile); err != nil {
			return nil, err
		}
	}
	if err := readJSONFile(b.policyFile, 1<<20, &policies); err != nil {
		return nil, err
	}
	if compact {
		// Skip device array decoding in the frequently refreshed directory.
		var data struct {
			Users map[string]usageRecord[omittedDevices] `json:"users"`
		}
		if err := readJSONFile(b.usageFile, 0, &data); err != nil {
			return nil, err
		}
		for name, row := range data.Users {
			usage.Users[name] = row.summary()
		}
	} else if err := readJSONFile(b.usageFile, 0, &usage); err != nil {
		return nil, err
	}
	now := time.Now()
	result := make(map[string]userDetails, len(usernames))
	for _, username := range usernames {
		p, u := policies.Users[username], usage.Users[username]
		// Legacy snapshots only recorded the start of the most recent session.
		activity := u.LastActivity
		if activity.IsZero() {
			activity = u.LastSeen
		}
		age := now.Sub(activity)
		if p.Disabled || u.ActiveSessions <= 0 || age < 0 || age >= 2*time.Minute {
			u.ActiveSessions, u.ActiveDevices = 0, 0
			for i := range u.ActiveDeviceDetails {
				u.ActiveDeviceDetails[i].Active = false
			}
		}
		d := userDetails{Constraints:p.Constraints,Activated:u.Activated,ExpiresAt: p.ExpiresAt, TrafficLimitBytes: p.TrafficLimitBytes, UsedBytes: u.UsedBytes, UploadedBytes: u.UploadedBytes, DownloadedBytes: u.DownloadedBytes, Disabled: p.Disabled, ActiveSessions: u.ActiveSessions, ActiveDevices: u.ActiveDevices, ActiveDeviceDetails: u.ActiveDeviceDetails, LastSeen: u.LastSeen, Online: u.ActiveSessions > 0, LastRemoteIP: u.LastRemoteIP, LastUserAgent: u.LastUserAgent, LastCountryCode: u.LastCountryCode, LastCountry: u.LastCountry, LastRegion: u.LastRegion, LastCity: u.LastCity, LastASN: u.LastASN, LastASOrganization: u.LastASOrganization}
		result[username] = d
	}
	return result, nil
}

func (b bridge) readUserPolicy(username string) (accountPolicy, bool, error) {
	if b.policyFile == "" {
		return accountPolicy{}, false, errors.New("user policy storage is not configured")
	}
	doc := accountPolicyDocument{Users: map[string]accountPolicy{}}
	if err := readJSONFile(b.policyFile, 1<<20, &doc); err != nil {
		return accountPolicy{}, false, err
	}
	policy, ok := doc.Users[username]
	return policy, ok, nil
}

func (b bridge) writePolicies(doc accountPolicyDocument) error {
	info, err := os.Stat(b.policyFile)
	if err != nil {
		return err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return errors.New("cannot inspect user policy ownership")
	}
	tmp, err := os.CreateTemp(filepath.Dir(b.policyFile), ".users-policy-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if err := tmp.Chmod(0640); err != nil {
		tmp.Close()
		return err
	}
	if os.Geteuid() == 0 {
		if err := tmp.Chown(0, int(stat.Gid)); err != nil {
			tmp.Close()
			return err
		}
	}
	if err := json.NewEncoder(tmp).Encode(doc); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, b.policyFile)
}

func (b bridge) updateUserPolicy(req request) response {
	if b.operations == nil {
		return response{Error: "user policy management is unavailable"}
	}
	b.operations.mu.Lock()
	if b.operations.active {
		b.operations.mu.Unlock()
		return response{Error: "another manager change is already running"}
	}
	b.operations.active = true
	b.operations.mu.Unlock()
	defer func() { b.operations.mu.Lock(); b.operations.active = false; b.operations.mu.Unlock() }()
	var payload struct {
  Constraints *accounts.Constraints `json:"constraints,omitempty"`
		Revision          string  `json:"policy_revision,omitempty"`
		Username          string  `json:"username"`
		ExpiresAt         *string `json:"expires_at"`
		TrafficLimitBytes *int64  `json:"traffic_limit_bytes"`
		Disabled          *bool   `json:"disabled"`
	}
	decoder := json.NewDecoder(bytes.NewReader(req.Payload))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&payload); err != nil || decoder.Decode(new(any)) != io.EOF || !usernamePattern.MatchString(payload.Username) || (payload.TrafficLimitBytes != nil && *payload.TrafficLimitBytes < 0) || (payload.Constraints!=nil&&!payload.Constraints.Valid()) || (payload.Constraints==nil && payload.ExpiresAt == nil && payload.TrafficLimitBytes == nil && payload.Disabled == nil) {
		return response{Error: "invalid user policy"}
	}
	if payload.ExpiresAt != nil && *payload.ExpiresAt != "" {
		if _, err := time.Parse(time.RFC3339, *payload.ExpiresAt); err != nil {
			return response{Error: "invalid user expiry"}
		}
	}
	if b.lockFile != "" {
		unlock, err := acquireManagerLock(b.lockFile)
		if err != nil {
			return response{Error: "manager is busy"}
		}
		defer unlock()
	}
	snapshot, err := b.readSnapshot()
	if err != nil {
		return response{Error: "user list is unavailable"}
	}
	found := false
	for _, username := range snapshot.Usernames {
		if username == payload.Username {
			found = true
			break
		}
	}
	if !found {
		return response{Error: "user was not found"}
	}
	// Merge omitted fields under the existing operation lock. Both CLI and
	// web requests use the same policy store.
	var doc accountPolicyDocument
	if b.policyFile == "" || readJSONFile(b.policyFile, 1<<20, &doc) != nil || doc.Users == nil {
		return response{Error: "user policy could not be read"}
	}
	policy := doc.Users[payload.Username]
	if payload.Revision != "" && payload.Revision != accounts.PolicyRevision(policy.ExpiresAt, policy.TrafficLimitBytes, policy.Disabled) {
		return response{Error: "users.stale"}
	}
	if payload.ExpiresAt != nil {
		policy.ExpiresAt = *payload.ExpiresAt
	}
	if payload.TrafficLimitBytes != nil {
		policy.TrafficLimitBytes = *payload.TrafficLimitBytes
	}
	if payload.Disabled != nil {
		policy.Disabled = *payload.Disabled
	}
	if p:=payload.Constraints;p!=nil{
  if p.Revision!=policy.Constraints.Revision{return response{Error:"users.stale"}}
  var token [16]byte
  if _,err:=rand.Read(token[:]);err!=nil{return response{Error:"cannot issue revision"}}
  p.Revision=hex.EncodeToString(token[:])
  policy.Constraints=*p
 }
 doc.Users[payload.Username] = policy
	if err := b.writePolicies(doc); err != nil {
		return response{Error: "user policy could not be saved"}
	}
	return response{OK: true, Data: map[string]string{"status": "updated", "username": payload.Username}}
}
