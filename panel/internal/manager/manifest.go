package manager

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func liveAuditPath(config, path string) bool {
	if filepath.Dir(path) != config {
		return false
	}
	name := filepath.Base(path)
	return name == "audit.lock" || name == "audit-policy.json" ||
		name == "audit.jsonl" || strings.HasPrefix(name, "audit.jsonl.")
}

// Config and panel state are recorded as directories, not recursively.
// Only explicitly managed trees are part of drift detection.
func writeManagedManifest(args []string) error {
	if len(args) < 5 {
		return invalid
	}
	out, version, config, panel := args[0], args[1], args[2], args[len(args)-1]
	resources := make(map[string]resource)
	record := func(path string) error {
		if liveAuditPath(config, path) {
			return nil
		}
		info, err := os.Lstat(path)
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return nil
		}
		item, err := inspect(path)
		if err != nil {
			return err
		}
		resources[path] = item
		return nil
	}
	for _, name := range []string{config, panel} {
		if err := record(name); err != nil {
			return err
		}
	}
	for _, root := range args[3 : len(args)-1] {
		if !filepath.IsAbs(root) || filepath.Clean(root) != root || root == "/" {
			return invalid
		}
		if _, err := os.Lstat(root); os.IsNotExist(err) {
			continue
		}
		if err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			return record(path)
		}); err != nil {
			return err
		}
	}
	data, err := json.MarshalIndent(map[string]any{
		"schema_version": 1, "manager_version": version, "owner": "naiveproxy-manager",
		"created_at": time.Now().UTC().Format(time.RFC3339Nano), "resources": resources,
	}, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(out, append(data, '\n'), 0600)
}

func verifyManagedManifest(args []string) error {
	if len(args) != 3 {
		return invalid
	}
	raw, err := os.ReadFile(args[0])
	if err != nil {
		return err
	}
	var doc struct{ Resources map[string]json.RawMessage }
	if json.Unmarshal(raw, &doc) != nil || len(doc.Resources) == 0 {
		return invalid
	}
	bad := false
	for path, data := range doc.Resources {
		if liveAuditPath(args[1], path) || (args[2] != "" && filepath.Dir(path) == args[2]) {
			continue
		}
		var expected resource
		var required struct{ UID, GID *uint32 }
		item, err := inspect(path)
		if err != nil || json.Unmarshal(data, &expected) != nil || json.Unmarshal(data, &required) != nil ||
			required.UID == nil || required.GID == nil || expected != item {
			fmt.Println(path)
			bad = true
		}
	}
	if bad {
		return invalid
	}
	return nil
}
