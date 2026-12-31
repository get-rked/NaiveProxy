package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func artifact(t *testing.T, dir, name, data string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	return p
}
func TestRenderBundleAndExistingOutput(t *testing.T) {
	// The production binary renders both QR files in process, even on a
	// fresh host without any command line generators installed.
	t.Setenv("PATH", t.TempDir())
	tmp := t.TempDir()
	plan := artifact(t, tmp, "plan.json", `{"manager_version":"1.0","server":{"domain":"proxy.example.com","listen_port":443,"http3":true},"tls":{"mode":"acme"},"decoy":{"mode":"static"},"privacy":{"probe_mode":"secret_domain"},"egress":{"acl_mode":"hardened"}}`)
	users := artifact(t, tmp, "users.tsv", "alice\tValidPassword12\n")
	out := filepath.Join(tmp, "clients")
	if err := os.Mkdir(out, 0700); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{plan, users, out}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"native-001-alice-h2.json", "native-001-alice-h3.json", "sing-box-001-alice-h2.json", "sing-box-001-alice-h3.json", "naive-001-alice.png", "shadowrocket-001-alice.png", "install-report.json", "checksums.sha256"} {
		if _, err := os.Stat(filepath.Join(out, name)); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	raw, err := os.ReadFile(filepath.Join(out, "sing-box-001-alice-h3.json"))
	if err != nil {
		t.Fatal(err)
	}
	var profile struct{ Outbounds []map[string]any }
	if err = json.Unmarshal(raw, &profile); err != nil || len(profile.Outbounds) != 1 {
		t.Fatal(err)
	}
	headers, ok := profile.Outbounds[0]["extra_headers"].(map[string]any)
	if !ok || headers["User-Agent"] != "sing-box" || profile.Outbounds[0]["quic"] != true {
		t.Fatalf("unexpected profile: %v", profile)
	}
	report, _ := os.ReadFile(filepath.Join(out, "install-report.json"))
	if strings.Contains(string(report), "ValidPassword12") || !strings.Contains(string(report), `"user_count": 1`) {
		t.Fatal("report leaks credentials or count is incorrect")
	}
	sums, _ := os.ReadFile(filepath.Join(out, "checksums.sha256"))
	if !strings.Contains(string(sums), fmt.Sprintf("%x  sing-box-001-alice-h3.json", sha256.Sum256(raw))) {
		t.Fatal("checksum is missing or incorrect")
	}
	if err = run([]string{plan, users, out}); err == nil {
		t.Fatal("overwrote previous bundle")
	}
}
func TestRenderRejectsInvalidInput(t *testing.T) {
	tmp := t.TempDir()
	out := filepath.Join(tmp, "out")
	if err := os.Mkdir(out, 0700); err != nil {
		t.Fatal(err)
	}
	users := artifact(t, tmp, "users.tsv", "alice\tValidPassword12\n")
	for _, args := range [][]string{nil, {"only"}, {filepath.Join(tmp, "missing"), users, out}, {artifact(t, tmp, "invalid.json", `{"server":{"domain":""}}`), users, out}, {artifact(t, tmp, "valid.json", `{"server":{"domain":"proxy.example.com","listen_port":443}}`), filepath.Join(tmp, "missing-users"), out}} {
		if err := run(args); err == nil {
			t.Fatalf("accepted %v", args)
		}
	}
}
