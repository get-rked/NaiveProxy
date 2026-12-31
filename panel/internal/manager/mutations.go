package manager

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"naiveproxy-panel/internal/accounts"
	"naiveproxy-panel/internal/clientconfig"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

var invalid = errors.New("invalid management request")
var login = accounts.Username
var password = accounts.Password

// Accept exactly two nested objects with scalar payload fields. Never include
// JSON decoder errors in logs: invalid input may contain a password.
func object(d *json.Decoder, nested bool) (map[string]any, error) {
	t, err := d.Token()
	if err != nil || t != json.Delim('{') {
		return nil, invalid
	}
	m := map[string]any{}
	for d.More() {
		key, err := d.Token()
		k, ok := key.(string)
		if err != nil || !ok {
			return nil, invalid
		}
		if _, ok = m[k]; ok {
			return nil, invalid
		}
		var value any
		if nested && k == "payload" {
			value, err = object(d, false)
		} else {
			value, err = d.Token()
		}
		if err != nil {
			return nil, invalid
		}
		switch value.(type) {
		case json.Number:
			if (k != "listen_port" && k != "traffic_limit_bytes") || nested {
				return nil, invalid
			}
		case string, bool, map[string]any:
		default:
			return nil, invalid
		}
		m[k] = value
	}
	if t, err = d.Token(); err != nil || t != json.Delim('}') {
		return nil, invalid
	}
	return m, nil
}
func parse(r io.Reader, limit int64) (string, map[string]any, error) {
	raw, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil || int64(len(raw)) > limit {
		return "", nil, invalid
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	m, err := object(d, true)
	if err != nil || len(m) != 2 {
		return "", nil, invalid
	}
	if _, err = d.Token(); err != io.EOF {
		return "", nil, invalid
	}
	op, _ := m["operation"].(string)
	p, _ := m["payload"].(map[string]any)
	if op == "" || p == nil {
		return "", nil, invalid
	}
	return op, p, nil
}

func settings(op string, a []string) error {
	limit := int64(4096)
	if op == "decoy.update" {
		limit = 6*(2<<20) + 65536
	}
	got, p, err := parse(os.Stdin, limit)
	if err != nil || got != op {
		return invalid
	}
	name, _ := p["domain"].(string)
	name = strings.TrimSuffix(strings.ToLower(name), ".")
	switch op {
	case "connection.update":
		var port int
		if raw, exists := p["listen_port"]; exists {
			n, ok := raw.(json.Number)
			if !ok {
				return invalid
			}
			port, err = strconv.Atoi(string(n))
			if err != nil || !ValidListenPort(port) {
				return invalid
			}
			delete(p, "listen_port")
		}
		h3, ok := p["http3"].(bool)
		uot, u := p["uot"].(bool)
		tfo, t := p["tfo"].(bool)
		var options []byte
		if raw, exists := p["client_options"]; exists {
			text, _ := raw.(string)
			client, err := clientconfig.ParseOptions(text, h3)
			if err != nil || !u || !t {
				return invalid
			}
			options, _ = json.Marshal(client)
			delete(p, "client_options")
		}
		if !domain(name) || (len(p) != 2 && !(len(p) == 4 && u && t)) || !ok {
			return invalid
		}
		fmt.Printf("%s\n%t\n", name, h3)
		if u && t {
			fmt.Printf("%t\n%t\n", uot, tfo)
		}
		if port != 0 {
			if !u {
				fmt.Print("\n\n")
			}
			fmt.Printf("%s\n%d\n", options, port)
		} else if options != nil {
			fmt.Println(string(options))
		}
	case "decoy.update":
		html, _ := p["html"].(string)
		if !domain(name) || len(p) != 2 || html == "" || len(html) > 2<<20 || strings.ContainsRune(html, 0) {
			return invalid
		}
		fmt.Println(name)
		fmt.Println(base64.StdEncoding.EncodeToString([]byte(html)))
	case "acl.update":
		preset, _ := p["preset"].(string)
		if _, err = ranges(preset); err != nil || len(p) != 1 || len(a) != 2 {
			return invalid
		}
		raw, err := os.ReadFile(a[0])
		if err != nil {
			return err
		}
		var doc map[string]json.RawMessage
		var egress map[string]json.RawMessage
		if json.Unmarshal(raw, &doc) != nil || json.Unmarshal(doc["egress"], &egress) != nil || egress == nil {
			return invalid
		}
		egress["acl_preset"], _ = json.Marshal(preset)
		doc["egress"], err = json.Marshal(egress)
		if err != nil {
			return err
		}
		data, err := json.MarshalIndent(doc, "", "  ")
		if err != nil {
			return err
		}
		if err = os.WriteFile(a[1], append(data, '\n'), 0600); err != nil {
			return err
		}
		fmt.Println(preset)
	default:
		return invalid
	}
	return nil
}

type change struct {
	Revision                         string
	Operation, Username, NewUsername string
	Users                            [][]string
	Policy                           *userPolicy
	Outbound                         *string
}

func userRequest(r io.Reader) (change, string, error) {
	op, p, err := parse(r, 4096)
	if err != nil {
		return change{}, "", err
	}
	name, _ := p["username"].(string)
	newName, _ := p["new_username"].(string)
	pw, _ := p["password"].(string)
	if !login.MatchString(name) {
		return change{}, "", invalid
	}
	c := change{Operation: op, Username: name, NewUsername: newName}
	if op == "users.create" || op == "users.edit" {
		if err := c.parseOptions(p); err != nil {
			return change{}, "", err
		}
	}
	switch op {
	case "users.edit":
		if raw, present := p["policy_revision"]; present {
			revision, ok := raw.(string)
			if !ok || len(revision) > 128 || revision == "" {
				return change{}, "", invalid
			}
			c.Revision = revision
			delete(p, "policy_revision")
		}
		if newName != "" {
			if !login.MatchString(newName) || newName == name {
				return change{}, "", invalid
			}
			c.Operation = "users.rename"
			delete(p, "new_username")
		}
		if _, ok := p["password"]; ok {
			if !password.MatchString(pw) {
				return change{}, "", invalid
			}
			if c.Operation == "users.edit" {
				c.Operation = "users.rotate"
			}
			delete(p, "password")
		}
		if len(p) != 1 || c.Policy == nil {
			return change{}, "", invalid
		}
	case "users.create", "users.rotate":
		if len(p) != 2 || !password.MatchString(pw) {
			return change{}, "", invalid
		}
	case "users.reset-traffic", "users.delete":
		if len(p) != 1 {
			return change{}, "", invalid
		}
	case "users.rename":
		if !login.MatchString(newName) || name == newName || !(len(p) == 2 || len(p) == 3 && password.MatchString(pw)) {
			return change{}, "", invalid
		}
	default:
		return change{}, "", invalid
	}
	return c, pw, nil
}
func (c *change) stage(src, dst, pw string) error {
	users, err := accounts.Read(src)
	if err != nil {
		return err
	}
	idx := -1
	for i, u := range users {
		if u[0] == c.Username {
			idx = i
		}
		if u[0] == c.NewUsername {
			return errors.New("username already exists")
		}
	}
	if c.Operation == "users.create" {
		if idx >= 0 || len(users) >= accounts.MaxUsers {
			return errors.New("duplicate user or account limit reached")
		}
		users = append(users, []string{c.Username, pw})
	} else {
		if idx < 0 {
			return errors.New("unknown user")
		}
		switch c.Operation {
		case "users.delete":
			users = append(users[:idx], users[idx+1:]...)
		case "users.rotate":
			users[idx][1] = pw
		case "users.rename":
			users[idx][0] = c.NewUsername
			if pw != "" {
				users[idx][1] = pw
			}
		case "users.edit":
			// Only routing or policy changed. The credentials remain identical.
		case "users.reset-traffic":
			return nil
		default:
			return invalid
		}
	}
	var b strings.Builder
	for _, u := range users {
		fmt.Fprintf(&b, "%s\t%s\n", u[0], u[1])
	}
	return os.WriteFile(dst, []byte(b.String()), 0600)
}
func renamePolicy(path, old, next string) error {
	if !login.MatchString(old) || !login.MatchString(next) || old == next {
		return invalid
	}
	return moveUserKey(path, "users", old, next)
}
func moveUserKey(path, field, old, next string) error {
	if !login.MatchString(old) || (next != "" && (!login.MatchString(next) || next == old)) {
		return invalid
	}
	st, err := os.Lstat(path)
	if field == "Users" && os.IsNotExist(err) {
		return nil
	}
	if err != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0022 != 0 {
		return invalid
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var doc, users map[string]json.RawMessage
	if json.Unmarshal(raw, &doc) != nil || json.Unmarshal(doc[field], &users) != nil {
		return invalid
	}
	if _, ok := users[next]; ok {
		return errors.New("target policy already exists")
	}
	if _, ok := users[old]; !ok {
		return nil
	}
	if next != "" {
		users[next] = users[old]
	}
	delete(users, old)
	doc[field], err = json.Marshal(users)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".policy-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	stat := st.Sys().(*syscall.Stat_t)
	if os.Geteuid() == 0 {
		if err = f.Chown(int(stat.Uid), int(stat.Gid)); err != nil {
			return err
		}
	}
	if err = f.Chmod(st.Mode().Perm()); err != nil {
		return err
	}
	if err = json.NewEncoder(f).Encode(doc); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
func live(a []string) error {
	if len(a) != 5 && len(a) != 6 {
		return invalid
	}
	pid, err := strconv.Atoi(a[1])
	if err != nil || pid <= 0 {
		return invalid
	}
	users, err := accounts.Read(a[0])
	if err != nil {
		return err
	}
	conn, err := net.DialTimeout("unix", "/run/naiveproxy-live/users.sock", 3*time.Second)
	if err != nil {
		return err
	}
	defer conn.Close()
	raw, err := conn.(*net.UnixConn).SyscallConn()
	if err != nil {
		return err
	}
	var peer *syscall.Ucred
	if err = raw.Control(func(fd uintptr) { peer, _ = syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED) }); err != nil || peer == nil || int(peer.Pid) != pid {
		return errors.New("unexpected Caddy peer")
	}
	if err = conn.SetDeadline(time.Now().Add(16 * time.Second)); err != nil {
		return err
	}
	op := a[2]
	if op == "users.edit" {
		op = "sync"
	}
	wire := struct {
		Operation, Username, NewUsername string
		Users                            [][]string
		ReloadRoutes                     bool
	}{op, a[3], a[4], users, len(a) == 6 && a[5] == "routes"}
	if err = json.NewEncoder(conn).Encode(wire); err != nil {
		return err
	}
	var ok bool
	if json.NewDecoder(io.LimitReader(conn, 128)).Decode(&ok) != nil || !ok {
		return errors.New("Caddy rejected live user change")
	}
	return nil
}
