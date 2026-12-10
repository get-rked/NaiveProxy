package forwardproxy

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestGeoIPResolverUsesPublicAPIAndCachesResults(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Path != "/8.8.8.8" { t.Errorf("unexpected lookup path: %s", r.URL.Path) }
		fmt.Fprint(w, `{"success":true,"country_code":"US","country":"United States","region":"California","city":"Mountain View","connection":{"asn":"AS15169","org":"Google LLC","isp":"Google LLC"}}`)
	}))
	defer server.Close()

	resolver, err := openGeoIPResolver()
	if err != nil { t.Fatal(err) }
	resolver.client = server.Client()
	// Use a test transport that redirects the production endpoint to httptest.
	resolver.client.Transport = rewriteHostTransport{base: http.DefaultTransport, target: server.URL}
	defer resolver.close()

	got := resolver.lookup("8.8.8.8")
	if got.CountryCode != "US" || got.Country != "United States" || got.City != "Mountain View" || got.ASN != 15169 || got.ASOrganization != "Google LLC" {
		t.Fatalf("unexpected GeoIP result: %+v", got)
	}
	_ = resolver.lookup("8.8.8.8")
	if requests.Load() != 1 { t.Fatalf("expected one API request due to cache, got %d", requests.Load()) }
}

func TestGeoIPResolverFallsBackWhenPrimaryProviderFails(t *testing.T) {
	var fallbackRequests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/json/") {
			fallbackRequests.Add(1)
			fmt.Fprint(w, `{"status":"success","countryCode":"DE","country":"Germany","regionName":"Hesse","city":"Frankfurt","as":"AS3320 Deutsche Telekom AG","isp":"Deutsche Telekom","org":"Deutsche Telekom AG"}`)
			return
		}
		http.Error(w, "provider unavailable", http.StatusServiceUnavailable)
	}))
	defer server.Close()
	resolver, err := openGeoIPResolver()
	if err != nil { t.Fatal(err) }
	resolver.client = server.Client()
	resolver.client.Transport = rewriteHostTransport{base: http.DefaultTransport, target: server.URL}
	defer resolver.close()
	got := resolver.lookup("8.8.4.4")
	if got.CountryCode != "DE" || got.Country != "Germany" || got.Region != "Hesse" || got.City != "Frankfurt" || got.ASN != 3320 || got.ASOrganization != "Deutsche Telekom AG" {
		t.Fatalf("unexpected fallback GeoIP result: %+v", got)
	}
	if fallbackRequests.Load() != 1 { t.Fatalf("expected fallback provider request, got %d", fallbackRequests.Load()) }
}

func TestGeoIPResolverSkipsInvalidAndPrivateAddresses(t *testing.T) {
	resolver, err := openGeoIPResolver()
	if err != nil { t.Fatal(err) }
	defer resolver.close()
	for _, ip := range []string{"not-an-ip", "127.0.0.1", "10.0.0.1", "::1"} {
		if got := resolver.lookup(ip); got != (geoIPInfo{}) { t.Errorf("lookup(%q) returned data: %+v", ip, got) }
	}
}

type rewriteHostTransport struct {
	base http.RoundTripper
	target string
}

func (t rewriteHostTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	clone.URL.Scheme = "http"
	clone.URL.Host = strings.TrimPrefix(strings.TrimPrefix(t.target, "http://"), "https://")
	return t.base.RoundTrip(clone)
}

