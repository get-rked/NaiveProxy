package forwardproxy

import (
	"os"
	"path/filepath"
	"testing"
)

func TestGeoIPResolverGracefullyHandlesMissingDatabases(t *testing.T) {
	resolver, err := openGeoIPResolver(filepath.Join(t.TempDir(), "missing-city.mmdb"), filepath.Join(t.TempDir(), "missing-asn.mmdb"))
	if err != nil { t.Fatalf("missing optional databases should not prevent startup: %v", err) }
	if got := resolver.lookup("203.0.113.8"); got != (geoIPInfo{}) { t.Fatalf("lookup without databases returned data: %+v", got) }
	if got := resolver.lookup("not-an-ip"); got != (geoIPInfo{}) { t.Fatalf("invalid IP returned data: %+v", got) }
	if got := resolver.lookup("127.0.0.1"); got != (geoIPInfo{}) { t.Fatalf("loopback IP returned data: %+v", got) }
	if err := resolver.close(); err != nil { t.Fatal(err) }
}

func TestGeoIPResolverRejectsInvalidDatabaseFiles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "invalid.mmdb")
	if err := os.WriteFile(path, []byte("not an MMDB database"), 0600); err != nil { t.Fatal(err) }
	if _, err := openGeoIPResolver(path, ""); err == nil { t.Fatal("invalid MMDB database was accepted") }
}
