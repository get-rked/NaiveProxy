package manager

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

type resource struct {
	Kind string `json:"kind"`
	Mode string `json:"mode"`
	UID  uint32 `json:"uid"`
	GID  uint32 `json:"gid"`
	SHA  string `json:"sha256,omitempty"`
}

func inspect(path string) (resource, error) {
	var item resource
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return item, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return item, err
	}
	stat := st.Sys().(*syscall.Stat_t)
	item.Mode = fmt.Sprintf("0o%o", st.Mode().Perm())
	item.UID, item.GID = stat.Uid, stat.Gid
	switch {
	case st.IsDir():
		item.Kind = "directory"
	case st.Mode().IsRegular():
		item.Kind = "file"
		sum := sha256.New()
		if _, err = io.Copy(sum, f); err != nil {
			return item, err
		}
		item.SHA = fmt.Sprintf("%x", sum.Sum(nil))
	default:
		return item, invalid
	}
	return item, nil
}

// Only update the resources involved in a user transaction. Unrelated paths
// must retain their original manifest entries for future drift detection.
func resources(op string, a []string) error {
	stage := op == "stage-resources" || op == "stage-client-resources"
	if len(a) < 2 || stage && len(a) < 3 {
		return invalid
	}
	raw, err := os.ReadFile(a[0])
	if err != nil {
		return err
	}
	var doc, items map[string]json.RawMessage
	if json.Unmarshal(raw, &doc) != nil || json.Unmarshal(doc["resources"], &items) != nil || items == nil {
		return invalid
	}
	paths := a[1:]
	if stage {
		paths = a[2:]
	}
	for _, path := range paths {
		item, err := inspect(path)
		if err != nil {
			return err
		}
		if stage {
			items[path], err = json.Marshal(item)
			if err != nil {
				return err
			}
			continue
		}
		var expected resource
		var required map[string]json.RawMessage
		if json.Unmarshal(items[path], &expected) != nil || json.Unmarshal(items[path], &required) != nil || string(required["uid"]) != fmt.Sprint(item.UID) || string(required["gid"]) != fmt.Sprint(item.GID) || item != expected {
			return invalid
		}
	}
	if !stage {
		return nil
	}
	// Client bundles are replaced as a whole. Remove entries for retired
	// credentials and record the new files, leaving unrelated paths intact.
	if op == "stage-client-resources" {
		root := paths[len(paths)-1]
		if !filepath.IsAbs(root) || filepath.Clean(root) != root || root == "/" {
			return invalid
		}
		for name := range items {
			if strings.HasPrefix(name, root+"/") {
				delete(items, name)
			}
		}
		entries, err := os.ReadDir(root)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			path := filepath.Join(root, entry.Name())
			item, err := inspect(path)
			if err != nil || item.Kind != "file" {
				return invalid
			}
			items[path], err = json.Marshal(item)
			if err != nil {
				return err
			}
		}
	}
	doc["resources"], err = json.Marshal(items)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(a[1], append(data, '\n'), 0600)
}

// VerifyPanelResources mirrors the checks performed before connection edits.
func VerifyPanelResources(dir, status, clients string) error {
	return resources("verify-resources", []string{filepath.Join(dir, "manifest.json"), dir, filepath.Join(dir, "settings.json"), filepath.Join(dir, "users.tsv"), filepath.Join(dir, "Caddyfile"), filepath.Dir(status), status, clients})
}
