package manager

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestAtomicUserOptions(t *testing.T) {
	policy := fixture(t, "policy", `{"users":{"alice":{"disabled":true}}}`)
	routes := fixture(t, "outbounds", `{"Default":"direct","Exits":[{"Name":"hop","Type":"naive","Secret":"preserve"}],"Users":{}}`)
	src := fixture(t, "accounts", "alice\tPrivatePass1234\n")
	dst := fixture(t, "staged", "")
	req := `{"operation":"users.create","payload":{"username":"bob","password":"DummySecret1234","outbound":"hop","traffic_limit_bytes":999,"disabled":false}}`
	c, pw, err := userRequest(strings.NewReader(req))
	if err != nil {
		t.Fatal(err)
	}
	c.Username = "alice"
	if c.stage(src, dst, pw) == nil {
		t.Fatal("duplicate account allowed")
	}
	c.Username = "bob"
	if err = c.stage(src, dst, pw); err != nil {
		t.Fatal(err)
	}
	if err = c.saveOptions(dst + ".options"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(dst + ".options")
	if strings.Contains(string(b), pw) {
		t.Fatal("metadata duplicated the password")
	}
	if err = applyUserOptions(dst+".options", policy, routes); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(policy)
	var doc struct{ Users map[string]userPolicy }
	if json.Unmarshal(b, &doc) != nil || doc.Users["bob"].Traffic != 999 || !doc.Users["alice"].Disabled {
		t.Fatal("unrelated policy lost or quota missing")
	}
	b, _ = os.ReadFile(routes)
	if !strings.Contains(string(b), `"bob":"hop"`) || !strings.Contains(string(b), `"Secret":"preserve"`) {
		t.Fatal("route lost")
	}
	for _, bad := range []string{strings.Replace(req, "999", "-1", 1), strings.Replace(req, "hop", "a/b", 1), strings.Replace(req, "999", "1.5", 1)} {
		if _, _, err = userRequest(strings.NewReader(bad)); err == nil {
			t.Fatal("invalid options accepted")
		}
	}
}

func TestStaleEditCannotOverwritePolicy(t *testing.T) {
	policy := fixture(t, "policy", `{"users":{"alice":{"disabled":true}}}`)
	routes := fixture(t, "routes", `{"Users":{}}`)
	dst := fixture(t, "options", "")
	c, _, err := userRequest(strings.NewReader(`{"operation":"users.edit","payload":{"username":"alice","policy_revision":"0:false:","disabled":false}}`))
	if err != nil {
		t.Fatal(err)
	}
	if err = c.saveOptions(dst); err != nil {
		t.Fatal(err)
	}
	if applyUserOptions(dst, policy, routes) == nil {
		t.Fatal("stale policy accepted")
	}
	c.Revision = "0:true:"
	if err = c.saveOptions(dst); err != nil {
		t.Fatal(err)
	}
	if err = applyUserOptions(dst, policy, routes); err != nil {
		t.Fatal(err)
	}
}
