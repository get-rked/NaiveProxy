package manager

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fixture(t *testing.T, name, data string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}
func TestUserStagingNeverMutatesLiveFile(t *testing.T) {
	raw := "alice\tValidPassword12\nbob\tValidPassword34\n"
	src := fixture(t, "users.tsv", raw)
	dst := fixture(t, "new", "")
	for _, tt := range []struct{ op, name, next, pw, want string }{
		{"users.create", "carol", "", "ValidPassword56", raw + "carol\tValidPassword56\n"},
		{"users.delete", "bob", "", "", "alice\tValidPassword12\n"},
		{"users.rotate", "bob", "", "NewPassword99", "alice\tValidPassword12\nbob\tNewPassword99\n"},
		{"users.rename", "alice", "carol", "", strings.Replace(raw, "alice", "carol", 1)},
		{"users.rename", "alice", "carol", "NewPassword99", "carol\tNewPassword99\nbob\tValidPassword34\n"},
	} {
		c := change{Operation: tt.op, Username: tt.name, NewUsername: tt.next}
		if err := c.stage(src, dst, tt.pw); err != nil {
			t.Fatal(err)
		}
		if got, err := os.ReadFile(dst); err != nil || string(got) != tt.want {
			t.Fatal(tt.op, "invalid staging")
		}
		if got, err := os.ReadFile(src); err != nil || string(got) != raw {
			t.Fatal("modified live users")
		}
	}
	for _, c := range []change{{Operation: "users.create", Username: "bob"}, {Operation: "users.rename", Username: "alice", NewUsername: "bob"}, {Operation: "users.delete", Username: "missing"}} {
		if c.stage(src, dst, "ValidPassword99") == nil {
			t.Fatal("invalid mutation accepted", c.Operation)
		}
	}
	var many strings.Builder
	for i := 0; i < 500; i++ {
		fmt.Fprintf(&many, "user%d\tValidPassword12\n", i)
	}
	c := change{Operation: "users.create", Username: "other"}
	if c.stage(fixture(t, "full", many.String()), dst, "ValidPassword12") == nil {
		t.Fatal("account limit bypassed")
	}
}
func TestStrictRequest(t *testing.T) {
	for _, raw := range []string{
		`{"operation":"users.delete","payload":{"username":"alice","username":"bob"}}`,
		`{"operation":"users.delete","operation":"users.delete","payload":{"username":"alice"}}`,
		`{"operation":"users.delete","payload":{"username":"alice"}}{}`,
		`{"operation":"users.rotate","payload":{"username":"alice","password":false}}`,
		`{"operation":"users.rename","payload":{"username":"alice","new_username":"bob","extra":"x"}}`,
	} {
		if _, _, err := userRequest(strings.NewReader(raw)); err == nil {
			t.Fatal("unexpected success")
		}
	}
}
func TestPolicyRenamePreservesLimitsAndOtherUsers(t *testing.T) {
	path := fixture(t, "policy", `{"users":{"bob":{"disabled":true},"alice":{"traffic_limit_bytes":9223372036854775807}},"version":9}`)
	if renamePolicy(path, "alice", "bob") == nil {
		t.Fatal("overwriting an existing policy")
	}
	if err := renamePolicy(path, "alice", "carol"); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	var doc struct {
		Users   map[string]json.RawMessage
		Version int
	}
	if json.Unmarshal(raw, &doc) != nil || doc.Version != 9 || len(doc.Users) != 2 || string(doc.Users["carol"]) != `{"traffic_limit_bytes":9223372036854775807}` || doc.Users["bob"] == nil {
		t.Fatal("policy corruption")
	}
}
func TestPolicyPrecision(t *testing.T) {
	for _, in := range []string{"0", "1", "1610612736", "9223372036854775807"} {
		gb, err := policyValue("gb", in)
		if err != nil {
			t.Fatal(err)
		}
		n, err := policyValue("limit", gb)
		if err != nil || n != in {
			t.Fatal("incorrect conversion", in, gb, n)
		}
	}
	for _, in := range []string{"-1", "1e5", "8589934592", "abc"} {
		if _, err := policyValue("limit", in); err == nil {
			t.Fatal("invalid limit accepted", in)
		}
	}
}
func TestPinnedBranch(t *testing.T) {
	const main = "refs/heads/main"
	const feature = "refs/heads/feature/panel-architecture-migration"
	sha := strings.Repeat("a", 40)
	if checkTarget(sha, sha, main, main) != nil || checkTarget(sha, sha, feature, main) == nil || checkTarget(sha, strings.Repeat("b", 40), main, main) == nil {
		t.Fatal("pin validation")
	}
	if allowed("behind", main, main, true) || allowed("diverged", feature, main, false) || !allowed("diverged", feature, main, true) || allowed("unknown", feature, main, true) {
		t.Fatal("branch protection")
	}
	ref, err := source(t.TempDir(), main)
	if err != nil || ref != main {
		t.Fatal("main channel not preserved")
	}
}
func TestConnectionPreservesExtensionFields(t *testing.T) {
	src := fixture(t, "settings", `{"server":{"domain":"proxy.example.com","listen_port":443,"future":777},"privacy":{"probe_secret":"probe.example.com"},"extra":true}`)
	dst := fixture(t, "staged", "")
	if err := connectionPlan([]string{src, dst, "new.example.com", "probe.example.com", "true", "192.0.2.1"}); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(dst)
	var doc struct {
		Server struct {
			Future int
			HTTP3  bool
			Domain string
		}
		Extra bool
	}
	if json.Unmarshal(raw, &doc) != nil || doc.Server.Future != 777 || !doc.Extra || !doc.Server.HTTP3 || doc.Server.Domain != "new.example.com" {
		t.Fatal("settings lost")
	}
}

func TestUserResourceManifest(t *testing.T) {
	src := fixture(t, "original", `{"schema_version":1,"resources":{"other":{"future":true}}}`)
	dst := fixture(t, "staged", "")
	file := fixture(t, "users.tsv", "data")
	paths := []string{file, filepath.Dir(file)}
	if err := resources("stage-resources", append([]string{src, dst}, paths...)); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(dst)
	if !strings.Contains(string(data), `"future": true`) {
		t.Fatal("unrelated resource lost")
	}
	verify := func() error { return resources("verify-resources", append([]string{dst}, paths...)) }
	if err := verify(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if verify() == nil {
		t.Fatal("undetected drift")
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(src, file); err != nil {
		t.Fatal(err)
	}
	if resources("stage-resources", []string{src, dst, file}) == nil {
		t.Fatal("accepted symlink")
	}
}

func TestMoveOutboundOnRenameAndDelete(t *testing.T) {
	path := fixture(t, "outbounds.json", `{"Default":"direct","Users":{"alice":"warp","tom":"block"}}`)
	if moveUserKey(path, "Users", "alice", "tom") == nil {
		t.Fatal("collision")
	}
	if err := moveUserKey(path, "Users", "alice", "bob"); err != nil {
		t.Fatal(err)
	}
	if err := moveUserKey(path, "Users", "tom", ""); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if strings.TrimSpace(string(data)) != `{"Default":"direct","Users":{"bob":"warp"}}` {
		t.Fatal(string(data))
	}
}
