package clientconfig

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func BenchmarkIncrementalExport(b *testing.B) {
	for _, size := range []int{1, 100, 499} {
		b.Run(fmt.Sprint(size), func(b *testing.B) {
			root := b.TempDir()
			plan, users, manifest := filepath.Join(root, "plan"), filepath.Join(root, "users"), filepath.Join(root, "manifest")
			write := func(name, data string) {
				if err := os.WriteFile(name, []byte(data), 0600); err != nil {
					b.Fatal(err)
				}
			}
			write(plan, `{"server":{"domain":"proxy.example.org","listen_port":443,"http3":true}}`)
			var lines strings.Builder
			for i := 0; i < size; i++ {
				fmt.Fprintf(&lines, "user-%d\tExampleSecret1234\n", i)
			}
			write(users, lines.String())
			prev := b.TempDir()
			if err := os.Chmod(prev, 0700); err != nil {
				b.Fatal(err)
			}
			if err := Render(plan, users, prev); err != nil {
				b.Fatal(err)
			}
			entries, err := os.ReadDir(prev)
			if err != nil {
				b.Fatal(err)
			}
			items := make(map[string]map[string]string)
			for _, entry := range entries {
				path := filepath.Join(prev, entry.Name())
				data, err := os.ReadFile(path)
				if err != nil {
					b.Fatal(err)
				}
				items[path] = map[string]string{"sha256": fmt.Sprintf("%x", sha256.Sum256(data))}
			}
			raw, err := json.Marshal(map[string]any{"resources": items})
			if err != nil {
				b.Fatal(err)
			}
			write(manifest, string(raw))
			write(users, lines.String()+"extra\tNewExampleSecret123\n")
			for _, incremental := range []bool{false, true} {
				b.Run(fmt.Sprintf("incremental=%t", incremental), func(b *testing.B) {
					b.ReportAllocs()
					for i := 0; i < b.N; i++ {
						next := b.TempDir()
						var err error
						if incremental {
							err = RenderIncremental(plan, users, next, prev, manifest)
						} else {
							err = Render(plan, users, next)
						}
						if err != nil {
							b.Fatal(err)
						}
					}
				})
			}
		})
	}
}
