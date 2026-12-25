package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOutboundRedactionAndRevision(t *testing.T) {
	path := filepath.Join(t.TempDir(), "outbounds.json")
	d, _, err := readOutbound(path)
	if err != nil || d.Config.Default != "direct" {
		t.Fatal(err)
	}
	d.Config.Exits = []outboundExit{{Type: "naive", Name: "exit", Endpoint: "test.example:443", Username: "user", Secret: "sensitive"}}
	safe := d.redact()
	raw, _ := json.Marshal(safe)
	if strings.Contains(string(raw), "sensitive") || d.Config.Exits[0].Secret == "" {
		t.Fatal("redaction")
	}
	safe.Config.Exits[0].Endpoint = "other.example:443"
	if safe.merge(d) != nil || safe.Config.Exits[0].Secret != "" {
		t.Fatal("secret moved")
	}
	safe = d.redact()
	if safe.merge(d) != nil || safe.Config.Exits[0].Secret != "sensitive" {
		t.Fatal("lost credential")
	}
	safe.Revision = "old"
	if safe.merge(d) == nil {
		t.Fatal("stale revision accepted")
	}
	if decodeOutbound([]byte(`{"Config":{"Command":"unexpected"}}`), &safe) == nil {
		t.Fatal("unknown field")
	}
}
func TestOutboundGeoSymlinksRejected(t *testing.T) {
	root := t.TempDir()
	if err := os.Symlink(t.TempDir(), filepath.Join(root, "auth")); err != nil {
		t.Fatal(err)
	}
	b := bridge{subscriptionFile: filepath.Join(root, "subscriptions.json")}
	if b.copyCountry(root, 0) == nil {
		t.Fatal("followed symlink")
	}
}
func TestOutboundApplyAndRollback(t *testing.T) {
	dir := t.TempDir()
	b := bridge{lockFile: filepath.Join(dir, "lock"), policyFile: filepath.Join(dir, "policy"), statusFile: filepath.Join(dir, "status")}
	for path, data := range map[string]string{b.policyFile: "{}", b.statusFile: `{"usernames":["alice"]}`} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(dir, "outbounds.json")
	d, _, err := readOutbound(path)
	if err != nil {
		t.Fatal(err)
	}
	d.Config.Users["alice"] = "block"
	d.Config.SourceIPv4 = "192.0.2.10"
	d.Config.SourceIPv6 = "off"
	accepted := true
	calls := 0
	rpc := func(op, name string, raw json.RawMessage, dst any) bool {
		if op == "validate" {
			*dst.(*bool) = json.Valid(raw)
			return true
		}
		if op != "reload" {
			t.Fatal(op)
		}
		calls++
		*dst.(*bool) = accepted
		return true
	}
	send := func() response {
		raw, _ := json.Marshal(d)
		return b.serveOutbounds(request{Operation: "outbounds.update", Payload: raw}, rpc)
	}
	if !send().OK || calls != 1 {
		t.Fatal("valid settings rejected")
	}
	if send().OK || calls != 1 {
		t.Fatal("stale edit applied")
	}
	d, _, err = readOutbound(path)
	if err != nil {
		t.Fatal(err)
	}
	if d.Config.Users["alice"] != "block" || d.Config.SourceIPv4 != "192.0.2.10" || d.Config.SourceIPv6 != "off" {
		t.Fatal("assignment lost")
	}
	d.Config.Users["alice"] = "direct"
	d.Config.SourceIPv4 = ""
	accepted = false
	if send().OK || calls != 3 {
		t.Fatal("missing reload after failure", calls)
	}
	got, _, err := readOutbound(path)
	if err != nil || got.Revision != d.Revision || got.Config.Users["alice"] != "block" || got.Config.SourceIPv4 != "192.0.2.10" {
		t.Fatal("rollback failed", err)
	}
}

func TestOutboundTunnelEdit(t *testing.T) {
	var draft outboundDraft
	if decodeOutbound([]byte(`{"Revision":"rev","Config":{"Default":"direct","Exits":[{"Name":"wg","Type":"warp","MTU":1420,"AllowedIPs":"10.0.0.0/8","PersistentKeepalive":0}],"Rules":[],"Groups":[],"Users":{}}}`), &draft) != nil {
		t.Fatal("decode")
	}
	prev := outboundDraft{Revision: "rev", Config: outboundConfig{Exits: []outboundExit{{Name: "wg", Type: "warp", Secret: "test"}}}}
	if draft.merge(prev) != nil || draft.Config.Exits[0].Secret != "test" {
		t.Fatal("credential lost")
	}
	raw, _ := json.Marshal(draft.redact())
	for _, field := range []string{`"MTU":1420`, `"PersistentKeepalive":0`, `"AllowedIPs":"10.0.0.0/8"`} {
		if !strings.Contains(string(raw), field) {
			t.Fatal(field)
		}
	}
}
