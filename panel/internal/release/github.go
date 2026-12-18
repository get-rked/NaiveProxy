package release

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

var updateBranch = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9._/-]{0,199}$")

func ValidBranch(branch string) bool {
	if !updateBranch.MatchString(branch) || strings.Contains(branch, "..") || strings.HasSuffix(branch, ".") {
		return false
	}
	for _, part := range strings.Split(branch, "/") {
		if part == "" || strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".lock") {
			return false
		}
	}
	return true
}
func GitHubJSON(ctx context.Context, path string, out any) error {
	return githubJSON(ctx, "https://api.github.com", path, out, nil)
}

func githubJSON(ctx context.Context, base, path string, out any, transport http.RoundTripper) error {
	endpoint, err := url.Parse(base)
	if err != nil || (endpoint.Scheme != "https" && endpoint.Scheme != "http") || endpoint.Host == "" {
		return errors.New("invalid API endpoint")
	}
	req, err := http.NewRequestWithContext(ctx, "GET", base+"/repos/get-rked/NaiveProxy/"+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "NaiveProxy-Manager")
	client := http.Client{Timeout: 12 * time.Second, Transport: transport, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if r.URL.Scheme != endpoint.Scheme || r.URL.Host != endpoint.Host || len(via) > 2 {
			return errors.New("unsafe redirect")
		}
		return nil
	}}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return errors.New("GitHub API unavailable")
	}
	return json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(out)
}
