package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"os/user"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const maxMessageSize = 64 * 1024
const managerCommandTimeout = 150 * time.Second

var usernamePattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"os/user"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const maxMessageSize = 64 * 1024
const managerCommandTimeout = 150 * time.Second

)
var passwordPattern = regexp.MustCompile(`^[A-Za-z0-9._~!$()*+,=@%/-]{12,128}package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"os/user"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const maxMessageSize = 64 * 1024
const managerCommandTimeout = 150 * time.Second

)

type request struct {
	Operation string          `json:"operation"`
	Payload   json.RawMessage `json:"payload,omitempty"`
}

type response struct {
	OK    bool   `json:"ok"`
	Data  any    `json:"data,omitempty"`
	Error string `json:"error,omitempty"`
}

type statusSnapshot struct {
	Usernames []string `json:"usernames"`
}

type bridge struct {
	statusFile string
	managerCommand string
}

func (b bridge) handle(req request) response {
	switch req.Operation {
	case "health":
		if len(req.Payload) != 0 && string(req.Payload) != "null" {
			return response{Error: "operation does not accept a payload"}
		}
		return response{OK: true, Data: map[string]string{"status": "available"}}
	case "users.list":
		if len(req.Payload) != 0 && string(req.Payload) != "null" {
			return response{Error: "operation does not accept a payload"}
		}
		snapshot, err := b.readSnapshot()
		if err != nil {
			return response{Error: "user metadata is unavailable"}
		}
		return response{OK: true, Data: map[string][]string{"users": snapshot.Usernames}}
	case "users.create", "users.delete", "users.rotate":
		return b.changeUser(req)
	default:
		return response{Error: "operation is not enabled"}
	}
}

type userChangePayload struct {
	Username string
	Password string
}

func (b bridge) changeUser(req request) response {
	if b.managerCommand == "" {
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
	if req.Operation == "users.delete" {
		if payload.Password != "" {
			return response{Error: "delete operation does not accept a password"}
		}
	} else if !passwordPattern.MatchString(payload.Password) {
		return response{Error: "invalid password"}
	}
	if err := validateManagerCommand(b.managerCommand); err != nil {
		return response{Error: "user management is unavailable"}
	}
	encoded, err := json.Marshal(req)
	if err != nil || len(encoded) > maxMessageSize {
		return response{Error: "invalid user change request"}
	}
	ctx, cancel := context.WithTimeout(context.Background(), managerCommandTimeout)
	defer cancel()
	command := exec.CommandContext(ctx, b.managerCommand, "--internal-panel-user-change")
	command.Stdin = bytes.NewReader(encoded)
	output, err := command.Output()
	if err != nil || ctx.Err() != nil {
		return response{Error: "user change could not be applied"}
	}
	var result struct {
		OK bool
		Username string
	}
	resultDecoder := json.NewDecoder(bytes.NewReader(output))
	resultDecoder.DisallowUnknownFields()
	if err := resultDecoder.Decode(&result); err != nil || resultDecoder.Decode(new(any)) != io.EOF || !result.OK || result.Username != payload.Username {
		return response{Error: "user change could not be verified"}
	}
	return response{OK: true, Data: map[string]string{"username": result.Username}}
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
	if stat, ok := info.Sys().(*syscall.Stat_t); !ok || (os.Geteuid() == 0 && stat.Uid != 0) {
		return errors.New("manager command must be root-owned")
	}
	return nil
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
	return snapshot, nil
}

func serveConnection(conn net.Conn, b bridge) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(180 * time.Second))
	reader := bufio.NewReader(io.LimitReader(conn, maxMessageSize+1))
	line, err := reader.ReadBytes('\n')
	if err != nil || len(line) > maxMessageSize {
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
	_ = json.NewEncoder(conn).Encode(b.handle(req))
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
	socket := flag.String("socket", "/run/naiveproxy-manager-panel/panel.sock", "Unix socket path")
	statusFile := flag.String("status-file", "/opt/NaiveProxy/panel-data/panel-status.json", "sanitized panel status snapshot")
	group := flag.String("group", "naiveproxy-panel", "panel access group")
	managerCommand := flag.String("manager-command", "/opt/NaiveProxy/bin/naiveproxy-manager", "fixed root manager command for user changes")
	flag.Parse()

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
	bridge := bridge{statusFile: *statusFile, managerCommand: *managerCommand}
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-signals
		listener.Close()
	}()

	for {
		conn, err := listener.Accept()
		if err != nil {
			if strings.Contains(err.Error(), "closed network connection") {
				return
			}
			fmt.Fprintln(os.Stderr, "manager bridge accept failed")
			continue
		}
		go serveConnection(conn, bridge)
	}
}
