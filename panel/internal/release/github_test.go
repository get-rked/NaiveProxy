package release

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestValidBranch(t *testing.T) {
	for _, s := range []string{"main", "feature/panel-architecture-migration", "release/v1.2"} {
		if !ValidBranch(s) {
			t.Fatalf("rejected %q", s)
		}
	}
	for _, s := range []string{"", "/main", "main/", ".private", "feature/.hidden", "feature/test.lock", "feature//test", "feature/../main", "branch.", strings.Repeat("a", 201)} {
		if ValidBranch(s) {
			t.Fatalf("accepted %q", s)
		}
	}
}
func TestGitHubJSONResponses(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/get-rked/NaiveProxy/commits/main" || r.Header.Get("User-Agent") != "NaiveProxy-Manager" {
			http.Error(w, "wrong request", 400)
			return
		}
		switch r.URL.RawQuery {
		case "bad":
			http.Error(w, "not found", 404)
		case "invalid":
			fmt.Fprint(w, "{broken")
		case "redirect":
			http.Redirect(w, r, "https://example.net/hijack", http.StatusFound)
		case "oversized":
			fmt.Fprint(w, strings.Repeat(" ", 4<<20)+`{"sha":"too late"}`)
		default:
			fmt.Fprint(w, `{"sha":"abc"}`)
		}
	}))
	defer server.Close()
	for _, tc := range []struct {
		name, suffix, want string
		failure            bool
	}{{"success", "", "abc", false}, {"status", "?bad", "", true}, {"malformed", "?invalid", "", true}, {"cross host redirect", "?redirect", "", true}, {"oversized", "?oversized", "", true}} {
		t.Run(tc.name, func(t *testing.T) {
			var got struct {
				SHA string `json:"sha"`
			}
			err := githubJSON(context.Background(), server.URL, "commits/main"+tc.suffix, &got, nil)
			if (err != nil) != tc.failure || err == nil && got.SHA != tc.want {
				t.Fatalf("sha=%q err=%v", got.SHA, err)
			}
		})
	}
	if err := githubJSON(context.Background(), "invalid endpoint", "commits/main", new(json.RawMessage), nil); err == nil {
		t.Fatal("invalid URL accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := githubJSON(ctx, server.URL, "commits/main", new(json.RawMessage), nil); err == nil {
		t.Fatal("cancelled request accepted")
	}
}
