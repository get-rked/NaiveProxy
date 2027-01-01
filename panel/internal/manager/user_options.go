package manager

import (
	"encoding/json"
	"errors"
	"fmt"
	"naiveproxy-panel/internal/accounts"
	"os"
	"path/filepath"
	"regexp"
	"syscall"
	"time"
)

type userPolicy struct {
 Constraints json.RawMessage `json:"constraints,omitempty"`
	ExpiresAt string `json:"expires_at,omitempty"`
	Traffic   int64  `json:"traffic_limit_bytes,omitempty"`
	Disabled  bool   `json:"disabled,omitempty"`
}

var targetName = regexp.MustCompile("^[A-Za-z0-9_-]{1,48}$")

func (c *change) parseOptions(p map[string]any) error {
	var policy userPolicy
	if value, ok := p["expires_at"]; ok {
		v, ok := value.(string)
		if !ok {
			return invalid
		}
		if v != "" {
			if _, err := time.Parse(time.RFC3339, v); err != nil {
				return invalid
			}
		}
		policy.ExpiresAt = v
		delete(p, "expires_at")
	}
	if value, ok := p["traffic_limit_bytes"]; ok {
		n, ok := value.(json.Number)
		if !ok {
			return invalid
		}
		v, err := n.Int64()
		if err != nil || v < 0 {
			return invalid
		}
		policy.Traffic = v
		delete(p, "traffic_limit_bytes")
	}
	if value, ok := p["disabled"]; ok {
		v, ok := value.(bool)
		if !ok {
			return invalid
		}
		policy.Disabled = v
		delete(p, "disabled")
	}
	if value, ok := p["outbound"]; ok {
		v, ok := value.(string)
		if !ok || (v != "" && !targetName.MatchString(v)) {
			return invalid
		}
		c.Outbound = &v
		delete(p, "outbound")
	}
	c.Policy = &policy
	return nil
}

// Called only after stage has rejected duplicates and account-limit errors.
// Do not persist the submitted password in sidecar metadata.
func (c change) saveOptions(path string) error {
	c.Users = nil
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0600)
}

func putOptions(path string, value any, owner os.FileInfo) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".user-options-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if os.Geteuid() == 0 {
		stat := owner.Sys().(*syscall.Stat_t)
		if err = f.Chown(int(stat.Uid), int(stat.Gid)); err != nil {
			return err
		}
	}
	if err = f.Chmod(owner.Mode().Perm()); err != nil {
		return err
	}
	if _, err = f.Write(append(data, '\n')); err != nil {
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

func checkedDocument(path string) (os.FileInfo, map[string]json.RawMessage, error) {
	st, err := os.Lstat(path)
	if err != nil {
		return nil, nil, err
	}
	if !st.Mode().IsRegular() || st.Mode().Perm()&0022 != 0 || st.Size() > 1<<20 {
		return nil, nil, invalid
	}
	b, err := os.ReadFile(path)
	var doc map[string]json.RawMessage
	if err != nil || json.Unmarshal(b, &doc) != nil || doc == nil {
		return nil, nil, invalid
	}
	return st, doc, nil
}

// The shell holds the manager flock and has already snapshotted both
// documents. The live handler validates the new route before publishing
// credentials. A failure restores both documents and re-syncs the handler.
func applyUserOptions(sidecar, policyPath, routePath string) error {
	b, err := os.ReadFile(sidecar)
	var c change
	if err != nil || json.Unmarshal(b, &c) != nil || !login.MatchString(c.Username) {
		return invalid
	}
	st, doc, err := checkedDocument(policyPath)
	if err != nil {
		return err
	}
	var policies map[string]json.RawMessage
	if json.Unmarshal(doc["users"], &policies) != nil || policies == nil {
		return invalid
	}
	if c.Revision != "" {
		var current userPolicy
		if raw, exists := policies[c.Username]; exists && json.Unmarshal(raw, &current) != nil {
			return invalid
		}
		if c.Revision != accounts.PolicyRevision(current.ExpiresAt, current.Traffic, current.Disabled) {
			return errors.New("user policy changed while editing")
		}
	}
	old, next := c.Username, c.Username
	moving := c.Operation == "users.rename" || c.Operation == "users.delete"
	if moving {
		next = c.NewUsername
		if next != "" {
			if !login.MatchString(next) || next == old {
				return invalid
			}
			if _, exists := policies[next]; exists {
				return errors.New("target policy exists")
			}
			if v, ok := policies[old]; ok {
				policies[next] = v
			}
		}
		// Prevent an old session acquiring an unrestricted policy while it drains.
		policies[old] = json.RawMessage(`{"disabled":true}`)
	}
	if c.Policy != nil && next != "" {
		if raw,ok:=policies[next];ok&&c.Operation!="users.create"{
   var previous userPolicy
   if json.Unmarshal(raw,&previous)!=nil{return invalid}
   c.Policy.Constraints=previous.Constraints
  }
  policies[next], err = json.Marshal(c.Policy)
		if err != nil {
			return err
		}
	}
	if c.Outbound != nil || moving || c.Operation == "users.create" {
		changed, err := c.setRoute(routePath, next, st)
		if err != nil {
			return err
		}
		if changed {
			fmt.Println("routes")
		}
	}
	if moving || c.Policy != nil {
		doc["users"], err = json.Marshal(policies)
		if err != nil {
			return err
		}
		if err = putOptions(policyPath, doc, st); err != nil {
			return err
		}
	}
	if moving {
		delete(policies, old)
		doc["users"], err = json.Marshal(policies)
		if err != nil {
			return err
		}
		return putOptions(sidecar+".retired", doc, st)
	}
	return nil
}

func (c change) setRoute(path, next string, owner os.FileInfo) (bool, error) {
	st, doc, err := checkedDocument(path)
	if os.IsNotExist(err) {
		if c.Outbound == nil || *c.Outbound == "" {
			return false, nil
		}
		st = owner
		if json.Unmarshal([]byte(`{"Default":"direct","Exits":[],"Rules":[],"Groups":[],"Users":{}}`), &doc) != nil {
			return false, invalid
		}
	} else if err != nil {
		return false, err
	}
	users := map[string]string{}
	if raw := doc["Users"]; raw != nil && json.Unmarshal(raw, &users) != nil {
		return false, invalid
	}
	if users == nil {
		users = map[string]string{}
	}
	prev, exists := users[c.Username]
	if next != "" && next != c.Username {
		if _, ok := users[next]; ok {
			return false, errors.New("target route exists")
		}
	}
	target := prev
	if c.Operation == "users.create" {
		target = ""
	}
	if c.Outbound != nil {
		target = *c.Outbound
	}
	if next == "" {
		target = ""
	}
	if (!exists && target == "") || (next == c.Username && target == prev) {
		return false, nil
	}
	if target != "" && target != "direct" && target != "block" {
		found := false
		for _, key := range []string{"Exits", "Groups"} {
			var choices []struct {
				Name     string
				Disabled bool
			}
			if doc[key] != nil && json.Unmarshal(doc[key], &choices) != nil {
				return false, invalid
			}
			for _, v := range choices {
				if v.Name == target && !v.Disabled {
					found = true
				}
			}
		}
		if !found {
			return false, errors.New("route unavailable")
		}
	}
	delete(users, c.Username)
	if target != "" {
		users[next] = target
	}
	doc["Users"], err = json.Marshal(users)
	if err != nil {
		return false, err
	}
	return true, putOptions(path, doc, st)
}
