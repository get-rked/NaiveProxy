package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"os/user"
	"path/filepath"
	"regexp"
	"strings"
	"strconv"
	"syscall"
	"time"
)

const maxMessageSize = 64 * 1024

var usernamePattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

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
	default:
		return response{Error: "operation is not enabled"}
	}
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
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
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

	bridge := bridge{statusFile: *statusFile}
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
