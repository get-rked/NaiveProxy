package manager

import (
	"encoding/json"
	"io"
	"strings"
	"testing"
)

type mockControl struct {
	io.Reader
	io.Writer
}

func TestDirectHealthConfig(t *testing.T) {
	for _, reply := range []string{"false", "null", `"short"`, `"` + strings.Repeat("x", 64) + `"`, `"` + strings.Repeat("b", 64) + `"`} {
		var sent strings.Builder
		cfg, err := directCheckConfig(mockControl{strings.NewReader(reply), &sent}, "proxy.example.org", "alice", "TestPassword123", 8443)
		var req map[string]string
		if json.Unmarshal([]byte(sent.String()), &req) != nil || req["Operation"] != "health.direct" || req["Username"] != "alice" || len(req) != 2 {
			t.Fatal("unexpected socket request")
		}
		if strings.Contains(reply, "bbbb") {
			if err != nil || !strings.Contains(cfg, `resolve = "proxy.example.org:8443:127.0.0.1"`) || !strings.Contains(cfg, `proxy-header = "X-Naiveproxy-Health: `+strings.Repeat("b", 64)) || !strings.Contains(cfg, "alice:TestPassword123") {
				t.Fatal("invalid curl config")
			}
		} else if err == nil || cfg != "" {
			t.Fatal("invalid grant accepted")
		}
	}
}
