package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCompactDirectoryAndPartialPolicy(t *testing.T) {
	dir := t.TempDir()
	b := bridge{statusFile: writeStatus(t, `{"usernames":["alice"]}`), operations: newOperationRegistry(),
		policyFile: filepath.Join(dir, "policy"), usageFile: filepath.Join(dir, "usage")}
	if err := os.WriteFile(b.policyFile, []byte(`{"users":{"alice":{"traffic_limit_bytes":1234,"expires_at":"2035-01-01T00:00:00Z"}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	data := fmt.Sprintf(`{"users":{"alice":{"used_bytes":42,"last_activity":%q,"active_sessions":1,"active_device_details":[{"remote_ip":"192.0.2.1"}]}}}`, time.Now().UTC().Format(time.RFC3339))
	if err := os.WriteFile(b.usageFile, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	short, err := b.directory([]string{"alice"}, true)
	if err != nil || short["alice"].UsedBytes != 42 || !short["alice"].Online || len(short["alice"].ActiveDeviceDetails) != 0 {
		t.Fatal(short, err)
	}
	full, err := b.userDetails([]string{"alice"})
	if err != nil || len(full["alice"].ActiveDeviceDetails) != 1 {
		t.Fatal(full, err)
	}
	r := b.handle(request{Operation: "users.update", Payload: json.RawMessage(`{"username":"alice","disabled":true}`)})
	if !r.OK {
		t.Fatal(r)
	}
	policy, ok, err := b.readUserPolicy("alice")
	if err != nil || !ok || !policy.Disabled || policy.TrafficLimitBytes != 1234 || policy.ExpiresAt == "" {
		t.Fatal(policy, err)
	}
}

func BenchmarkUserDirectory(b *testing.B) {
	for _, size := range []int{1, 100, 500} {
		b.Run(fmt.Sprint(size), func(b *testing.B) {
			server := bridge{usageFile: filepath.Join(b.TempDir(), "usage")}
			var names []string
			doc := accountUsageDocument{Users: make(map[string]accountUsage)}
			for i := 0; i < size; i++ {
				name := fmt.Sprintf("user-%d", i)
				names = append(names, name)
				doc.Users[name] = accountUsage{UsedBytes: 10, ActiveDeviceDetails: make([]activeDeviceDetails, 4)}
			}
			raw, err := json.Marshal(doc)
			if err != nil {
				b.Fatal(err)
			}
			if err = os.WriteFile(server.usageFile, raw, 0600); err != nil {
				b.Fatal(err)
			}
			for _, compact := range []bool{false, true} {
				b.Run(fmt.Sprintf("compact=%t", compact), func(b *testing.B) {
					b.ReportAllocs()
					for i := 0; i < b.N; i++ {
						if _, err := server.directory(names, compact); err != nil {
							b.Fatal(err)
						}
					}
				})
			}
		})
	}
}

func TestCompactDirectoryPreservesLegacyUsage(t *testing.T) {
	b := bridge{usageFile: filepath.Join(t.TempDir(), "usage")}
	const raw = `{"users":{"alice":{"UsedBytes":99,"used_bytes":0,"UploadedBytes":45,"DownloadedBytes":54,"LastRemoteIP":"192.0.2.1","ActiveDeviceDetails":[{"RemoteIP":"192.0.2.1"}]},"bob":{"UsedBytes":12}}}`
	if err := os.WriteFile(b.usageFile, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	names := []string{"alice", "bob"}
	rows, err := b.directory(names, true)
	if err != nil {
		t.Fatal(err)
	}
	a := rows["alice"]
	if a.UsedBytes != 0 || a.UploadedBytes != 45 || a.DownloadedBytes != 54 || a.LastRemoteIP != "192.0.2.1" ||
		len(a.ActiveDeviceDetails) != 0 || rows["bob"].UsedBytes != 12 {
		t.Fatal(rows)
	}
	full, err := b.directory(names, false)
	if err != nil || len(full["alice"].ActiveDeviceDetails) != 1 {
		t.Fatal(full, err)
	}
}
