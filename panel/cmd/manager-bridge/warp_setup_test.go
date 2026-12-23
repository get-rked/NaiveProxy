package main

import (
	"encoding/json"
	"encoding/xml"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWarpMDM(t *testing.T) {
	v := warpCredentials{"my-team", "test.access", "a<&b"}
	if !v.valid() {
		t.Fatal("valid token rejected")
	}
	var doc struct {
		Strings []string `xml:"string"`
	}
	if xml.Unmarshal([]byte(v.config()), &doc) != nil || strings.Join(doc.Strings, ",") != "my-team,test.access,a<&b,proxy" || !strings.Contains(v.config(), "<integer>40000</integer>") {
		t.Fatal("bad XML")
	}
	for _, bad := range []warpCredentials{{"../", "test.access", "x"}, {"abc", "id", "x"}, {"abc", "test.access", "\n"}} {
		if bad.valid() {
			t.Fatal("invalid credentials accepted")
		}
	}
	dir := t.TempDir()
	if err := writeWarpConfig(dir, v.config()); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "mdm.xml")
	if s, e := os.Stat(path); e != nil || s.Mode().Perm() != 0600 {
		t.Fatal("unsafe permissions")
	}
	if writeWarpConfig(dir, "overwrite") == nil {
		t.Fatal("replaced existing policy")
	}
	if data, _ := os.ReadFile(path); string(data) != v.config() {
		t.Fatal("unexpected data")
	}
}
func TestWarpSOCKS(t *testing.T) {
	for _, reply := range [][]byte{{5, 0}, {5, 255}, {4, 0}, nil} {
		a, b := net.Pipe()
		go func() {
			defer b.Close()
			buf := make([]byte, 3)
			io.ReadFull(b, buf)
			if string(buf) == "\x05\x01\x00" {
				b.Write(reply)
			}
		}()
		if warpReady(a) != (len(reply) == 2 && reply[0] == 5 && reply[1] == 0) {
			t.Fatal(reply)
		}
	}
}
func TestWarpProgress(t *testing.T) {
	b := bridge{}
	if b.warpSetup(request{Operation: "warp.setup", Payload: json.RawMessage(`{"Team":"bad/","Secret":"example"}`)}).OK {
		t.Fatal("invalid request")
	}
	warpJob.Lock()
	old := warpJob.state
	warpJob.state = warpProgress{ID: 1, Running: true}
	warpJob.Unlock()
	defer func() { warpJob.Lock(); warpJob.state = old; warpJob.Unlock() }()
	for _, op := range []string{"warp.progress", "warp.setup"} {
		result := b.warpSetup(request{Operation: op})
		if !result.OK || result.Data.(warpProgress).ID != 1 {
			t.Fatal("duplicate job")
		}
	}
}
