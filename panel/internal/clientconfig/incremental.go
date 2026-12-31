package clientconfig

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

type exportCache struct {
	root string
	old map[string]string
	hashes map[string]string
}

// The live export is immutable and root-only. Reuse its contents only
// after matching the manifest, not just filenames or current usernames.
// The ordinal can change when an earlier account has been removed.
func RenderIncremental(plan, users, dir, root, manifest string) error {
	cache := exportCache{}
	var doc struct {
		Resources map[string]struct {
			SHA string `json:"sha256"`
		}
	}
	st, err := os.Lstat(root)
	if err == nil && st.IsDir() && st.Mode().Perm() == 0700 {
		raw, err := os.ReadFile(manifest)
		if err == nil && json.Unmarshal(raw, &doc) == nil {
			cache = exportCache{root, make(map[string]string), make(map[string]string)}
			for path, item := range doc.Resources {
				if item.SHA == "" || filepath.Dir(path) != root {
					continue
				}
				cache.hashes[path] = item.SHA
				name := filepath.Base(path)
				if strings.HasPrefix(name,"naive-") && strings.HasSuffix(name,".uri") {
					base := strings.TrimSuffix(strings.TrimPrefix(name,"naive-"),".uri")
					if len(base) > 4 && base[3] == '-' {
						cache.old[base[4:]] = base
					}
				}
			}
		}
	}
	return renderFrom(plan,users,dir,true,cache)
}

func (c exportCache) prefix(kind, user string) string {
	if name, ok := c.old[user]; ok {
		return filepath.Join(c.root,kind+"-"+name)
	}
	return ""
}

func (c exportCache) link(src, dst string, want []byte) bool {
	hash := c.hashes[src]
	if hash == "" {
		return false
	}
	st, err := os.Lstat(src)
	if err != nil || !st.Mode().IsRegular() || st.Mode().Perm()!=0600 ||
		int(st.Sys().(*syscall.Stat_t).Uid) != os.Geteuid() || st.Size()>1<<20 {
		return false
	}
	data, err := os.ReadFile(src)
	if err != nil || (want!=nil && !bytes.Equal(data,want)) || fmt.Sprintf("%x",sha256.Sum256(data))!=hash {
		return false
	}
	return os.Link(src,dst)==nil
}
