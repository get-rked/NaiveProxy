package forwardproxy

import (
	"net"
	"os"
	"path/filepath"
	"testing"
)

func TestManagedReloadSharesState(t *testing.T) {
	dir, socket := t.TempDir(), filepath.Join(t.TempDir(), "ctl")
	handler := func() *Handler {
		return &Handler{LiveUsers: true, AuthCredentials: [][]byte{EncodeAuthCredentials("alice", "old")},
			UsageFile: filepath.Join(dir, "usage.json"), HardenedACL: true, PolicyFile: filepath.Join(dir, "policy.json")}
	}
	if err := os.WriteFile(handler().PolicyFile, []byte(`{"users":{}}`), 0600); err != nil {
		t.Fatal(err)
	}
	first, second := handler(), handler()
	if err := first.acquireRuntime(socket); err != nil {
		t.Fatal(err)
	}
	defer first.Cleanup()
	s := first.accounting
	if err := s.addBytes("alice", 42); err != nil {
		t.Fatal(err)
	}
	second.UOT = true
	if err := second.acquireRuntime(socket); err != nil {
		t.Fatal(err)
	}
	defer second.Cleanup()
	if err := first.Cleanup(); err != nil {
		t.Fatal(err)
	}
	if second.accounting != s || s.usage("alice").UsedBytes != 42 || s.routes == nil {
		t.Fatal("lost runtime on reload")
	}
	c, err := net.Dial("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	bad := handler()
	bad.ACLPreset = "other"
	if bad.acquireRuntime(socket) == nil {
		t.Fatal("accepted different ACL")
	}
	bad = handler()
	bad.AuthCredentials = nil
	if bad.acquireRuntime(socket) == nil {
		t.Fatal("accepted stale credentials")
	}
	change := liveChange{Operation: "users.create", Username: "bob", ReloadRoutes: true,
		Users: [][]string{{"alice", "old"}, {"bob", "new"}}}
	path := filepath.Join(dir, "outbounds.json")
	if err = os.WriteFile(path, []byte(`{"Default":"direct","Users":{"bob":"gone"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if s.applyChange(change) == nil || len(s.credentials) != 1 {
		t.Fatal("published account with invalid route")
	}
	if err = os.WriteFile(path, []byte(`{"Default":"direct","Users":{"bob":"block"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err = s.applyChange(change); err != nil || len(s.credentials) != 2 || s.routes.current.Load().cfg.Users["bob"] != "block" {
		t.Fatal("route and credentials not applied together", err)
	}
	if err = second.Cleanup(); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(socket); !os.IsNotExist(err) {
		t.Fatal("control listener still exists")
	}
}
