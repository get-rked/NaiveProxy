package manager

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

func policyValue(kind, value string) (string, error) {
	switch kind {
	case "expiry":
		if value == "none" || value == "-" {
			return "", nil
		}
		if !regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(\.[0-9]{1,9})?(Z|[+-][0-9]{2}:[0-9]{2})$`).MatchString(value) {
			return "", invalid
		}
		if _, err := time.Parse(time.RFC3339, value); err != nil {
			return "", invalid
		}
		return value, nil
	case "limit":
		if !regexp.MustCompile(`^[0-9]{1,12}([.,][0-9]{1,40})?$`).MatchString(value) {
			return "", invalid
		}
		v, ok := new(big.Rat).SetString(strings.ReplaceAll(value, ",", "."))
		if !ok {
			return "", invalid
		}
		n := new(big.Int).Lsh(v.Num(), 30)
		n.Quo(n, v.Denom())
		if !n.IsInt64() {
			return "", invalid
		}
		return n.String(), nil
	case "gb":
		n, err := strconv.ParseInt(value, 10, 64)
		if err != nil || n < 0 {
			return "", invalid
		}
		return strings.TrimSuffix(strings.TrimRight(big.NewRat(n, 1<<30).FloatString(30), "0"), "."), nil
	}
	return "", invalid
}

type socket string
type fields = map[string]any

func (s socket) call(op string, p fields) (fields, error) {
	conn, err := net.DialTimeout("unix", string(s), 8*time.Second)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	if err = conn.SetDeadline(time.Now().Add(8 * time.Second)); err != nil {
		return nil, err
	}
	req := fields{"operation": op}
	if p != nil {
		req["payload"] = p
	}
	if err = json.NewEncoder(conn).Encode(req); err != nil {
		return nil, err
	}
	limit := int64(65536)
	if op == "users.list" {
		limit = 64 << 20
	}
	line, err := bufio.NewReader(io.LimitReader(conn, limit+1)).ReadBytes('\n')
	if err != nil || int64(len(line)) > limit {
		return nil, errors.New("invalid bridge response")
	}
	var resp struct {
		OK    bool
		Error string
		Data  fields
	}
	d := json.NewDecoder(bytes.NewReader(line))
	d.UseNumber()
	if d.Decode(&resp) != nil || d.Decode(new(any)) != io.EOF {
		return nil, invalid
	}
	if !resp.OK {
		return nil, fmt.Errorf("manager bridge: %s", resp.Error)
	}
	return resp.Data, nil
}
func (s socket) cli(op string, args []string) error {
	switch op {
	case "health":
		m, err := s.call(op, nil)
		if err != nil {
			return err
		}
		if m["status"] != "available" {
			return invalid
		}
		return nil
	case "users.list", "users.show", "users.policy":
		m, err := s.call("users.list", nil)
		if err != nil {
			return err
		}
		if op == "users.list" && len(args) > 0 && args[0] == "--json" {
			return json.NewEncoder(os.Stdout).Encode(m)
		}
		users, _ := m["users"].([]any)
		details, _ := m["details"].(fields)
		for _, u := range users {
			name, ok := u.(string)
			if !ok {
				return invalid
			}
			if op != "users.list" && (len(args) != 1 || args[0] != name) {
				continue
			}
			item, _ := details[name].(fields)
			if item == nil {
				item = fields{}
			}
			if op == "users.show" {
				item["username"] = name
				return json.NewEncoder(os.Stdout).Encode(item)
			}
			disabled, _ := item["disabled"].(bool)
			expiry, _ := item["expires_at"].(string)
			n, _ := item["traffic_limit_bytes"].(json.Number)
			limit, _ := n.Int64()
			if op == "users.policy" {
				if expiry == "" {
					expiry = "-"
				}
				fmt.Printf("%s\n%d\n%t\n", expiry, limit, disabled)
				return nil
			}
			n, _ = item["used_bytes"].(json.Number)
			used, _ := n.Int64()
			status := "включён"
			if disabled {
				status = "отключён"
			}
			if expiry == "" {
				expiry = "без срока"
			}
			cap := "∞"
			if limit > 0 {
				cap = fmt.Sprintf("%.2f", float64(limit)/(1<<30))
			}
			fmt.Printf("%s | %s | срок: %s | трафик: %.2f / %s ГБ\n", name, status, expiry, float64(used)/(1<<30), cap)
		}
		if op != "users.list" {
			return errors.New("user not found")
		}
		return nil
	}
	p, err := mutationPayload(op, args)
	if err != nil {
		return err
	}
	data, err := s.call(op, p)
	if err != nil {
		return err
	}
	if op == "users.update" {
		if data["status"] != "updated" {
			return errors.New("policy was not updated")
		}
	} else {
		id, ok := data["operation_id"].(string)
		if !ok || len(id) != 64 {
			return invalid
		}
		deadline := time.Now().Add(15 * time.Minute)
		delay := 200*time.Millisecond
		for {
			if time.Now().After(deadline) {
				return errors.New("operation timeout")
			}
			result, err := s.call("operation.status", fields{"id": id})
			if err != nil {
				return err
			}
			if result["status"] == "succeeded" {
				break
			}
			if result["status"] == "failed" {
				return fmt.Errorf("operation failed: %v", result["error"])
			}
			time.Sleep(delay)
			if delay<time.Second { delay=min(time.Second,delay*2) }
		}
	}
	fmt.Println("Операция выполнена.")
	return nil
}
func mutationPayload(op string, a []string) (fields, error) {
	size := map[string]int{"users.create": 5, "users.rename": 3, "users.rotate": 2, "users.delete": 1, "users.reset-traffic": 1, "users.update": 4}
	if len(a) == 0 || size[op] != len(a) || !login.MatchString(a[0]) {
		return nil, invalid
	}
	p := fields{"username": a[0]}
	switch op {
	case "users.rename":
		p["new_username"] = a[1]
		if a[2] != "" {
			p["password"] = a[2]
		}
	case "users.rotate":
		p["password"] = a[1]
	case "users.update", "users.create":
		if op == "users.create" {
			p["password"] = a[1]
			a = a[1:]
		}
		if a[1] != "__keep__" {
			p["expires_at"] = a[1]
		}
		if a[2] != "__keep__" {
			n, err := strconv.ParseInt(a[2], 10, 64)
			if err != nil || n < 0 {
				return nil, invalid
			}
			p["traffic_limit_bytes"] = n
		}
		if a[3] != "__keep__" {
			if a[3] != "true" && a[3] != "false" {
				return nil, invalid
			}
			p["disabled"] = a[3] == "true"
		}
	}
	return p, nil
}
func cliArgs() ([]string, error) {
	raw, err := io.ReadAll(io.LimitReader(os.Stdin, 4097))
	if err != nil || len(raw) > 4096 {
		return nil, invalid
	}
	return strings.Split(strings.TrimSuffix(string(raw), "\x00"), "\x00"), nil
}
