package accounts

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fixture(t *testing.T, s string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "users.tsv")
	if err := os.WriteFile(p, []byte(s), 0600); err != nil {
		t.Fatal(err)
	}
	return p
}
func TestReadOrderAndCredentials(t *testing.T) {
	got, err := Read(fixture(t, "\nalice\tValidPassword12\n\nbob\tSpecial@/=1234\n"))
	if err != nil || len(got) != 2 || got[0][0] != "alice" || got[0][1] != "ValidPassword12" || got[1][0] != "bob" || got[1][1] != "Special@/=1234" {
		t.Fatalf("%v %v", got, err)
	}
}
func TestReadRejectsMalformedAndDuplicate(t *testing.T) {
	for name, data := range map[string]string{"duplicate": "alice\tValidPassword12\nalice\tValidPassword34\n", "extra field": "alice\tValidPassword12\textra\n", "invalid name": "bad:name\tValidPassword12\n", "short password": "alice\tshort\n", "empty name": "\tValidPassword12\n"} {
		t.Run(name, func(t *testing.T) {
			if _, err := Read(fixture(t, data)); err == nil {
				t.Fatal("accepted invalid account")
			}
		})
	}
	if _, err := Read("/missing/users.tsv"); err == nil {
		t.Fatal("missing file accepted")
	}
}
func TestReadMaximumAccounts(t *testing.T) {
	var s strings.Builder
	for i := 0; i < MaxUsers; i++ {
		fmt.Fprintf(&s, "user%d\tValidPassword12\n", i)
	}
	p := fixture(t, s.String())
	if got, err := Read(p); err != nil || len(got) != MaxUsers {
		t.Fatalf("%d %v", len(got), err)
	}
	f, err := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.WriteString("overflow\tValidPassword12\n"); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err = Read(p); err == nil {
		t.Fatal("over limit accepted")
	}
}
