package main

import (
	"encoding/json"
	"encoding/xml"
	"io"
	"net"
	"os"
	"os/exec"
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

func TestWarpAutoInstall(t *testing.T) {
	for _, tc := range []struct {
		name                          string
		existing, successful, missing bool
	}{
		{"existing", true, true, false}, {"new", false, true, false}, {"apt failure", false, false, false}, {"no unit after install", false, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls, steps := 0, 0
			problem := ensureWarpClient(func() bool { return tc.existing || calls == 1 && !tc.missing }, func() error {
				calls++
				if !tc.successful {
					return io.ErrUnexpectedEOF
				}
				return nil
			}, func(i int) {
				steps++
				if i != 1 {
					t.Fatal(i)
				}
			})
			if (problem == "") != (tc.successful && !tc.missing) || steps != calls || calls > 1 || (calls == 0) != tc.existing {
				t.Fatal(calls, steps, problem)
			}
		})
	}
}

func TestWarpInstallerSandbox(t *testing.T) {
	// Stub all host and network operations. Use a disposable working directory.
	stub := `ID=ubuntu
VERSION_CODENAME=noble
dpkg(){ echo amd64; }
dpkg-query(){ return 1; }
curl(){ echo key; }
gpg(){ cat >key.gpg; }
apt-get(){
 echo "$*" >>"$LOG"
 if [[ "$*" == *"download cloudflare-mesh"* ]]; then
   grep -q 'signed-by=.*key.gpg.*https://pkg.cloudflareclient.com/ noble main' cloudflare.list || exit 2
   touch cloudflare-mesh_test.deb
 fi
}
systemctl(){ echo "$*" >>"$LOG"; }
`
	dir := t.TempDir()
	cmd := exec.Command("bash", "-s")
	cmd.Env = []string{"PATH=/usr/bin:/bin", "TMPDIR=" + dir, "LOG=" + dir + "/result"}
	cmd.Stdin = strings.NewReader(strings.Replace(warpInstaller, "source /etc/os-release", stub, 1))
	if out, e := cmd.CombinedOutput(); e != nil {
		t.Fatalf("%v %s", e, out)
	}
	data, _ := os.ReadFile(dir + "/result")
	if !strings.Contains(string(data), "--no-remove ./cloudflare-mesh_test.deb") || !strings.HasSuffix(string(data), "enable warp-svc.service\n") {
		t.Fatal(string(data))
	}
	if entries, e := os.ReadDir(dir); e != nil || len(entries) != 1 {
		t.Fatal("temporary apt state left behind")
	}
}
