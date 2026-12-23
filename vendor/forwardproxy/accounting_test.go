package forwardproxy

import (
	"encoding/json"
 "io"
 "net/http"
 "net/http/httptest"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)


func TestAccountingStoreMigratesLegacyLastConnectionToDeviceHistory(t *testing.T) {
 path:=filepath.Join(t.TempDir(),"usage.json")
 raw:=`{"users":{"alice":{"used_bytes":89341035,"uploaded_bytes":668765,"downloaded_bytes":6562931,"active_sessions":3,"last_seen":"2026-12-10T03:47:38.02162187Z","last_remote_ip":"203.0.113.8","last_user_agent":"Mozilla/5.0 (iPhone; CPU iPhone OS 18_7 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/27.2.1 Mobile/15E148 Safari/604.1"}}}`
 if err:=os.WriteFile(path,[]byte(raw),0600);err!=nil{t.Fatal(err)}
 store,err:=newAccountingStore(path);if err!=nil{t.Fatal(err)}
 got:=store.usage("alice")
 if len(got.ActiveDeviceDetails)!=1{t.Fatalf("legacy last connection was not migrated: %+v",got)}
 d:=got.ActiveDeviceDetails[0]
 if d.RemoteIP!="203.0.113.8"||d.UserAgent==""||d.ClientApp==""||d.OS!="iOS"||d.Active||d.LastSeen.IsZero(){t.Fatalf("unexpected migrated last-device record: %+v",d)}
 saved,err:=os.ReadFile(path);if err!=nil{t.Fatal(err)}
 var doc accountUsageDocument;if err:=json.Unmarshal(saved,&doc);err!=nil{t.Fatal(err)}
 if len(doc.Users["alice"].ActiveDeviceDetails)!=1{t.Fatalf("migrated device record was not persisted: %s",saved)}
}

func TestAccountingStorePersistsTrafficAndResetsLiveSessions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "usage.json")
	store, err := newAccountingStore(path)
	if err != nil { t.Fatal(err) }
	if err := store.session("alice", 1, "203.0.113.8", "ExampleClient/1.0"); err != nil { t.Fatal(err) }
	if err := store.addBytes("alice", 12345); err != nil { t.Fatal(err) }
	if got := store.usage("alice"); got.UsedBytes != 12345 || got.ActiveSessions != 1 || got.LastRemoteIP!="203.0.113.8" || got.LastUserAgent!="ExampleClient/1.0" { t.Fatalf("unexpected live usage: %+v", got) }
	if err := store.session("alice", -1, "203.0.113.8", "ExampleClient/1.0"); err != nil { t.Fatal(err) }
	if err:=store.flush();err!=nil{t.Fatal(err)}
 reloaded, err := newAccountingStore(path)
	if err != nil { t.Fatal(err) }
	if got := reloaded.usage("alice"); got.UsedBytes != 12345 || got.ActiveSessions != 0 || got.ActiveDevices != 0 || len(got.ActiveDeviceDetails) != 1 || got.ActiveDeviceDetails[0].Active { t.Fatalf("usage or device history was not safely restored: %+v", got) }
}

func TestAccountingStorePersistsGeoIPAndDeviceHistory(t *testing.T) {
 path := filepath.Join(t.TempDir(), "usage.json")
 store, err := newAccountingStore(path)
 if err != nil { t.Fatal(err) }
 server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
  if r.URL.Path != "/8.8.8.8" { t.Errorf("unexpected GeoIP path: %s", r.URL.Path) }
  _, _ = io.WriteString(w, `{"success":true,"country_code":"US","country":"United States","region":"California","city":"Mountain View","connection":{"asn":"AS15169","org":"Google LLC"}}`)
 }))
 defer server.Close()
 store.geoIP.client = server.Client()
 store.geoIP.client.Transport = rewriteHostTransport{base: server.Client().Transport, target: server.URL}

 if err := store.session("alice", 1, "8.8.8.8", "ExampleClient/1.0"); err != nil { t.Fatal(err) }
 if err := store.session("alice", -1, "8.8.8.8", "ExampleClient/1.0"); err != nil { t.Fatal(err) }

 store.enrich(<-store.geoJobs)
 if err:=store.flush();err!=nil{t.Fatal(err)}
 raw, err := os.ReadFile(path)
 if err != nil { t.Fatal(err) }
 var doc accountUsageDocument
 if err := json.Unmarshal(raw, &doc); err != nil { t.Fatal(err) }
 devices := doc.Users["alice"].ActiveDeviceDetails
 if len(devices) != 1 { t.Fatalf("device history not persisted: %+v", doc.Users["alice"]) }
 device := devices[0]
 if device.Active || device.CountryCode != "US" || device.Country != "United States" || device.Region != "California" || device.City != "Mountain View" || device.ASN != 15169 || device.ASOrganization != "Google LLC" {
  t.Fatalf("GeoIP/device metadata not persisted after disconnect: %+v", device)
 }
 latest := doc.Users["alice"]
 if latest.LastCountryCode != "US" || latest.LastCountry != "United States" || latest.LastRegion != "California" || latest.LastCity != "Mountain View" || latest.LastASN != 15169 || latest.LastASOrganization != "Google LLC" {
  t.Fatalf("latest connection GeoIP fields not persisted at user level: %+v", latest)
 }

 reloaded, err := newAccountingStore(path)
 if err != nil { t.Fatal(err) }
 restored := reloaded.usage("alice")
 if restored.ActiveSessions != 0 || restored.ActiveDevices != 0 || len(restored.ActiveDeviceDetails) != 1 || restored.ActiveDeviceDetails[0].City != "Mountain View" || restored.ActiveDeviceDetails[0].ASN != 15169 {
  t.Fatalf("device history not restored after restart: %+v", restored)
 }
}

func TestAccountingStoreCountsUniqueActiveDevicesNotParallelSessions(t *testing.T) {
 store, err := newAccountingStore("")
 if err != nil { t.Fatal(err) }
 // Several concurrent proxy streams from one client are one device.
 for i:=0;i<5;i++ {
  if err:=store.session("alice",1,"198.51.100.10","ExampleClient/1.0");err!=nil{t.Fatal(err)}
 }
 if got:=store.usage("alice");got.ActiveSessions!=5||got.ActiveDevices!=1||len(got.ActiveDeviceDetails)!=1{t.Fatalf("same client counted incorrectly: %+v",got)}
 device:=store.usage("alice").ActiveDeviceDetails[0]
 if device.RemoteIP!="198.51.100.10"||device.ClientApp!="ExampleClient"||device.ClientVersion!="1.0"||device.OS!=""||device.FirstSeen.IsZero()||device.LastSeen.IsZero(){t.Fatalf("active device metadata was not parsed: %+v",device)}
 // A different client fingerprint is a second active device.
 if err:=store.session("alice",1,"198.51.100.11","ExampleClient/1.0");err!=nil{t.Fatal(err)}
 if got:=store.usage("alice");got.ActiveSessions!=6||got.ActiveDevices!=2{t.Fatalf("second client not counted: %+v",got)}
 // Closing parallel streams only removes the device after its final stream closes.
 for i:=0;i<5;i++ {
  if err:=store.session("alice",-1,"198.51.100.10","ExampleClient/1.0");err!=nil{t.Fatal(err)}
 }
 if got:=store.usage("alice");got.ActiveSessions!=1||got.ActiveDevices!=1{t.Fatalf("device count did not follow remaining active clients: %+v",got)}
 if err:=store.session("alice",-1,"198.51.100.11","ExampleClient/1.0");err!=nil{t.Fatal(err)}
 if got:=store.usage("alice");got.ActiveSessions!=0||got.ActiveDevices!=0||len(got.ActiveDeviceDetails)!=2||got.ActiveDeviceDetails[0].Active||got.ActiveDeviceDetails[1].Active{t.Fatalf("device history was not retained after disconnect: %+v",got)}
}

func TestAccountingStorePeriodicallyFlushesIdleSessionTraffic(t *testing.T) {
	path := filepath.Join(t.TempDir(), "usage.json")
	store, err := newAccountingStore(path)
	if err != nil { t.Fatal(err) }
	store.startFlushLoop()
	if err := store.addBytes("alice", 100); err != nil { t.Fatal(err) }
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		body, readErr := os.ReadFile(path)
		var doc accountUsageDocument
		if readErr == nil && json.Unmarshal(body, &doc) == nil && doc.Users["alice"].UsedBytes == 100 { break }
		time.Sleep(25 * time.Millisecond)
	}
	body, err := os.ReadFile(path)
	if err != nil { t.Fatal(err) }
	var doc accountUsageDocument
	if err := json.Unmarshal(body, &doc); err != nil { t.Fatal(err) }
	if doc.Users["alice"].UsedBytes != 100 { t.Fatalf("idle traffic was not flushed: %+v", doc.Users["alice"]) }
	if err := store.close(); err != nil { t.Fatal(err) }
}

func TestAccountPolicyEnforcesExpiryDisableAndTrafficLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "policy.json")
	doc := accountPolicyDocument{Users:map[string]accountPolicy{
		"alice": {TrafficLimitBytes:2048},
		"expired": {ExpiresAt:time.Now().Add(-time.Minute).UTC().Format(time.RFC3339)},
		"disabled": {Disabled:true},
	}}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil { t.Fatal(err) }
	if err := json.NewEncoder(file).Encode(doc); err != nil { t.Fatal(err) }
	if err := file.Close(); err != nil { t.Fatal(err) }
	policy, err := loadAccountPolicy(path, "alice")
	if err != nil || policy.TrafficLimitBytes != 2048 { t.Fatalf("valid policy not loaded: %+v, %v", policy, err) }
	for _, username := range []string{"expired","disabled"} {
		if _, err := loadAccountPolicy(path, username); !errors.Is(err, errTrafficLimitReached) { t.Errorf("%s policy was not rejected: %v", username, err) }
	}
}

func TestQuotaTrackerCapsReadsAtRemainingBytes(t *testing.T) {
	store, err := newAccountingStore("")
	if err != nil { t.Fatal(err) }
	if err := store.addBytes("alice", 7); err != nil { t.Fatal(err) }
	tracker := &quotaTracker{store:store, username:"alice", limit:10}
	reserved, err := tracker.reserve(8)
	if err != nil || reserved != 3 { t.Fatalf("reserve = %d, %v; want 3, nil", reserved, err) }
	if err := tracker.commit(reserved, reserved); err != nil { t.Fatal(err) }
	if _, err := tracker.reserve(1); !errors.Is(err, errTrafficLimitReached) { t.Fatalf("quota was not enforced: %v", err) }
}

func TestQuotaTrackerReservesLimitAcrossConcurrentSessions(t *testing.T) {
	store, err := newAccountingStore("")
	if err != nil { t.Fatal(err) }
	first := &quotaTracker{store:store, username:"alice", limit:10}
	second := &quotaTracker{store:store, username:"alice", limit:10}
	firstReserved, err := first.reserve(8)
	if err != nil || firstReserved != 8 { t.Fatalf("first reservation = %d, %v", firstReserved, err) }
	secondReserved, err := second.reserve(8)
	if err != nil || secondReserved != 2 { t.Fatalf("second reservation = %d, %v; want 2, nil", secondReserved, err) }
	if err := first.commit(firstReserved, firstReserved); err != nil { t.Fatal(err) }
	if err := second.commit(secondReserved, secondReserved); err != nil { t.Fatal(err) }
	if got := store.usage("alice").UsedBytes; got != 10 { t.Fatalf("concurrent sessions used %d bytes, want exactly 10", got) }
	if _, err := first.reserve(1); !errors.Is(err, errTrafficLimitReached) { t.Fatalf("shared quota was not exhausted: %v", err) }
}

func TestQuotaTrackerAppliesPolicyChangesAcrossActiveSessions(t *testing.T) {
	store, err := newAccountingStore("")
	if err != nil { t.Fatal(err) }
	first := &quotaTracker{store:store, username:"alice", limit:100}
	second := &quotaTracker{store:store, username:"alice", limit:100}
	if reserved, err := first.reserve(5); err != nil || reserved != 5 { t.Fatalf("initial reservation = %d, %v", reserved, err) }
	store.setPolicyLimit("alice", 4)
	if _, err := second.reserve(1); !errors.Is(err, errTrafficLimitReached) { t.Fatalf("reduced shared limit was not enforced: %v", err) }
}

func TestAccountingReaderCountsBothReadAndQuotaExhaustion(t *testing.T) {
	store, err := newAccountingStore("")
	if err != nil { t.Fatal(err) }
	tracker := &quotaTracker{store:store, username:"alice", limit:5}
	reader := accountingReader{source:strings.NewReader("abcdefgh"), tracker:tracker}
	buffer := make([]byte, 8)
	n, err := reader.Read(buffer)
	if err != nil || n != 5 || string(buffer[:n]) != "abcde" { t.Fatalf("first read = %q, %d, %v", buffer[:n], n, err) }
	if _, err := reader.Read(buffer); !errors.Is(err, errTrafficLimitReached) { t.Fatalf("second read did not stop at quota: %v", err) }
	if got := store.usage("alice").UsedBytes; got != 5 { t.Fatalf("counted %d bytes, want 5", got) }
}

func TestDirectionalAccountingPersistsUploadAndDownload(t *testing.T) { store,err:=newAccountingStore("");if err!=nil{t.Fatal(err)};if err:=store.session("alice",1,"198.51.100.27","Client/1");err!=nil{t.Fatal(err)};connectedAt:=store.usage("alice").LastSeen;if err:=store.commitDirection("alice",0,120,"upload");err!=nil{t.Fatal(err)};if err:=store.commitDirection("alice",0,340,"download");err!=nil{t.Fatal(err)};if err:=store.addBytes("alice",10);err!=nil{t.Fatal(err)};got:=store.usage("alice");if got.UsedBytes!=470||got.UploadedBytes!=120||got.DownloadedBytes!=340{t.Fatalf("unexpected directional counters: %+v",got)};if !got.LastSeen.Equal(connectedAt){t.Fatalf("last connection timestamp changed during traffic accounting: got %s want %s",got.LastSeen,connectedAt)} }

func TestAccountingStorePersistsCanonicalSnakeCaseFields(t *testing.T) {
 path:=filepath.Join(t.TempDir(),"usage.json");store,err:=newAccountingStore(path);if err!=nil{t.Fatal(err)}
 if err:=store.session("alice",1,"203.0.113.8","ExampleClient/1.0");err!=nil{t.Fatal(err)}
 if err:=store.commitDirection("alice",0,120,"upload");err!=nil{t.Fatal(err)}
 if err:=store.commitDirection("alice",0,340,"download");err!=nil{t.Fatal(err)}
 store.mu.Lock();err=store.persistLocked();store.mu.Unlock();if err!=nil{t.Fatal(err)}
 raw,err:=os.ReadFile(path);if err!=nil{t.Fatal(err)}
 var doc map[string]map[string]map[string]json.RawMessage;if err:=json.Unmarshal(raw,&doc);err!=nil{t.Fatal(err)}
 user:=doc["users"]["alice"]
 for _,key:=range []string{"used_bytes","uploaded_bytes","downloaded_bytes","last_remote_ip","last_user_agent","last_seen","active_device_details","last_country_code","last_country","last_region","last_city","last_asn","last_as_organization"}{if _,ok:=user[key];!ok{t.Errorf("missing canonical field %q in %s",key,raw)}}
 if string(user["uploaded_bytes"])!="120"||string(user["downloaded_bytes"])!="340"{t.Fatalf("direction counters missing: %s",raw)}
}

func TestAccountingStoreLoadsLegacyFlatUsageAndMigratesWithoutLosingQuota(t *testing.T) {
 path := filepath.Join(t.TempDir(), "usage.json")
 legacy := `{"user":{"used_bytes":82109339,"active_sessions":0,"last_seen":"2026-12-10T01:48:11.256031863Z"}}`
 if err := os.WriteFile(path, []byte(legacy), 0600); err != nil { t.Fatal(err) }
 store, err := newAccountingStore(path)
 if err != nil { t.Fatal(err) }
 got := store.usage("user")
 if got.UsedBytes != 82109339 { t.Fatalf("legacy quota usage was not preserved: %+v", got) }
 // Migration must happen during store initialization, without waiting for
 // a new client session or another traffic-accounting write.
 raw, err := os.ReadFile(path)
 if err != nil { t.Fatal(err) }
 var canonical map[string]map[string]map[string]json.RawMessage
 if err := json.Unmarshal(raw, &canonical); err != nil { t.Fatal(err) }
 user := canonical["users"]["user"]
 if string(user["used_bytes"]) != "82109339" { t.Fatalf("quota usage changed during migration: %s", raw) }
 for _, key := range []string{"uploaded_bytes", "downloaded_bytes", "last_remote_ip", "last_user_agent", "last_seen"} {
  if _, ok := user[key]; !ok { t.Errorf("canonical field %q missing after migration: %s", key, raw) }
 }
}

func TestAccountUsageUnmarshalReadsLegacyActiveDeviceFields(t *testing.T) {
 raw:=`{"ActiveSessions":2,"ActiveDevices":2,"ActiveDeviceDetails":[{"RemoteIP":"198.51.100.10","UserAgent":"ExampleClient/1.0","FirstSeen":"2026-12-09T16:20:15Z","LastSeen":"2026-12-09T16:20:15Z"}]}`
 var got accountUsage
 if err:=json.Unmarshal([]byte(raw),&got);err!=nil{t.Fatal(err)}
 if got.ActiveSessions!=2||got.ActiveDevices!=2||len(got.ActiveDeviceDetails)!=1||got.ActiveDeviceDetails[0].RemoteIP!="198.51.100.10"{t.Fatalf("legacy active-device metadata lost: %+v",got)}
}

func TestAccountingStoreLoadsLegacyGoFieldNames(t *testing.T) {
 path:=filepath.Join(t.TempDir(),"usage.json")
 legacy:=`{"users":{"alice":{"UsedBytes":38600000,"UploadedBytes":1200,"DownloadedBytes":38598800,"ActiveSessions":1,"LastRemoteIP":"203.0.113.8","LastUserAgent":"ExampleClient/1.0"}}}`
 if err:=os.WriteFile(path,[]byte(legacy),0600);err!=nil{t.Fatal(err)}
 store,err:=newAccountingStore(path);if err!=nil{t.Fatal(err)}
 got:=store.usage("alice")
 if got.UsedBytes!=38600000||got.UploadedBytes!=1200||got.DownloadedBytes!=38598800||got.LastRemoteIP!="203.0.113.8"||got.LastUserAgent!="ExampleClient/1.0"{t.Fatalf("legacy counters lost: %+v",got)}
}

func TestAccountingReaderPersistsDirectionalTraffic(t *testing.T) {
 store,err:=newAccountingStore("");if err!=nil{t.Fatal(err)}
 tracker:=&quotaTracker{store:store,username:"alice",limit:0}
 for _,tc:=range []struct{direction,payload string}{{"upload","client-to-proxy"},{"download","proxy-to-client"}} {
  reader:=accountingReader{source:strings.NewReader(tc.payload),tracker:tracker,direction:tc.direction}
  data,readErr:=io.ReadAll(reader);if readErr!=nil{t.Fatal(readErr)}
  if string(data)!=tc.payload{t.Fatalf("%s read %q",tc.direction,data)}
 }
 got:=store.usage("alice")
 if got.UploadedBytes!=int64(len("client-to-proxy"))||got.DownloadedBytes!=int64(len("proxy-to-client"))||got.UsedBytes!=int64(len("client-to-proxy")+len("proxy-to-client")){t.Fatalf("directional accounting mismatch: %+v",got)}
}

func TestClientIPFromRequestUsesRemoteAndTrustedForwardedHeaders(t *testing.T) {
 direct:=httptest.NewRequest(http.MethodConnect,"https://proxy.example:443",nil)
 direct.RemoteAddr="198.51.100.27:41234"
 if got:=clientIPFromRequest(direct);got!="198.51.100.27"{t.Fatalf("direct client IP = %q",got)}
 proxied:=httptest.NewRequest(http.MethodConnect,"https://proxy.example:443",nil)
 proxied.RemoteAddr="127.0.0.1:41234"
 proxied.Header.Set("X-Forwarded-For","203.0.113.9, 127.0.0.1")
 if got:=clientIPFromRequest(proxied);got!="203.0.113.9"{t.Fatalf("forwarded client IP = %q",got)}
}

func TestAccountingTrafficRefreshesPresenceOnly(t *testing.T) {
	s, err := newAccountingStore("")
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	if err := s.session("alice", 1, "", ""); err != nil {
		t.Fatal(err)
	}
	start := s.usage("alice")
	if start.LastActivity.IsZero() {
		t.Fatal("session start did not set activity")
	}
	before := time.Now()
	if err := s.commitDirection("alice", 0, 100, "download"); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(s.usage("alice"))
	if err != nil {
		t.Fatal(err)
	}
	var got accountUsage
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if got.LastActivity.Before(before) || !got.LastSeen.Equal(start.LastSeen) || got.DownloadedBytes != 100 {
		t.Fatalf("unexpected snapshot: %+v", got)
	}
}
