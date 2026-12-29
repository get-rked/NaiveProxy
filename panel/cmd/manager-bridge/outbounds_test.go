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

func TestOutboundPasswordRequiresCurrentPeer(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "outbounds.json")
	b := bridge{policyFile: filepath.Join(dir, "policy")}
	for _, kind := range []string{"naive", "https", "socks5", "wireguard"} {
		e := outboundExit{Name: "edge", Type: kind, Username: "alice", Endpoint: "edge.example:443", Secret: "test-secret"}
		data, _ := json.Marshal(outboundConfig{Exits: []outboundExit{e}})
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		d, _, err := readOutbound(path)
		if err != nil {
			t.Fatal(err)
		}
		get := func(rev, endpoint string) response {
			raw, _ := json.Marshal(map[string]string{"Name": e.Name, "Revision": rev, "Type": kind, "Endpoint": endpoint, "Username": e.Username})
			return b.serveOutbounds(request{Operation: "outbounds.password", Payload: raw}, nil)
		}
		if get("stale", e.Endpoint).OK || get(d.Revision, "other.example:443").OK {
			t.Fatal("returned password for stale or changed peer")
		}
		r := get(d.Revision, e.Endpoint)
		if kind == "wireguard" {
			if r.OK {
				t.Fatal("returned private key through password endpoint")
			}
		} else if !r.OK || r.Data.(map[string]string)["Secret"] != e.Secret {
			t.Fatal("missing password", kind)
		}
	}
}

func TestCascadeTransportMerge(t *testing.T) {
	prev, _, err := readOutbound(filepath.Join(t.TempDir(), "outbounds.json"))
	if err != nil {
		t.Fatal(err)
	}
	prev.Config.Exits = []outboundExit{{Name: "eu", Type: "naive", Endpoint: "exit.example.org:443", Username: "a", Secret: "pw"}}
	for _, mode := range []string{"", "h2", "h3", "auto"} {
		next := prev.redact()
		next.Config.Exits[0].Transport = mode
		if err := next.merge(prev); err != nil || next.Config.Exits[0].Secret != "pw" {
			t.Fatal("changing transport lost credentials", mode, err)
		}
		raw, err := json.Marshal(next)
		var restored outboundDraft
		if err != nil || decodeOutbound(raw, &restored) != nil || restored.Config.Exits[0].Transport != mode {
			t.Fatal("transport was not persisted", mode)
		}
	}
	for _, pair := range [][2]string{{"naive", "unknown"}, {"https", "h3"}, {"socks5", "auto"}} {
		next := prev.redact()
		next.Config.Exits[0].Type = pair[0]
		next.Config.Exits[0].Transport = pair[1]
		next.Config.Exits[0].Secret = "new"
		if next.merge(prev) == nil {
			t.Fatal("unexpected transport accepted", pair)
		}
	}
}
