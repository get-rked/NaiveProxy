package forwardproxy

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var errTrafficLimitReached = errors.New("user traffic limit reached")

type userConstraints struct{
 MaxIPs,UpMbps,DownMbps,Days int
}
type accountPolicy struct {
 Constraints userConstraints `json:"constraints,omitempty"`
	ExpiresAt         string `json:"expires_at,omitempty"`
	TrafficLimitBytes int64  `json:"traffic_limit_bytes,omitempty"`
	Disabled          bool   `json:"disabled,omitempty"`
}
type accountPolicyDocument struct {
	Users map[string]accountPolicy `json:"users"`
}
type activeDeviceDetails struct {
	RemoteIP       string    `json:"remote_ip"`
	UserAgent      string    `json:"user_agent"`
	ClientApp      string    `json:"client_app,omitempty"`
	ClientVersion  string    `json:"client_version,omitempty"`
	OS             string    `json:"os,omitempty"`
	CountryCode    string    `json:"country_code,omitempty"`
	Country        string    `json:"country,omitempty"`
	Region         string    `json:"region,omitempty"`
	City           string    `json:"city,omitempty"`
	ASN            uint      `json:"asn,omitempty"`
	ASOrganization string    `json:"as_organization,omitempty"`
	Active         bool      `json:"active"`
	FirstSeen      time.Time `json:"first_seen"`
	LastSeen       time.Time `json:"last_seen"`
}

func (d *activeDeviceDetails) UnmarshalJSON(data []byte) error {
	var v struct {
		RemoteIP          *string    `json:"remote_ip"`
		OldRemoteIP       *string    `json:"RemoteIP"`
		UserAgent         *string    `json:"user_agent"`
		OldUserAgent      *string    `json:"UserAgent"`
		ClientApp         *string    `json:"client_app"`
		OldClientApp      *string    `json:"ClientApp"`
		ClientVersion     *string    `json:"client_version"`
		OldClientVersion  *string    `json:"ClientVersion"`
		OS                *string    `json:"os"`
		OldOS             *string    `json:"OS"`
		CountryCode       *string    `json:"country_code"`
		OldCountryCode    *string    `json:"CountryCode"`
		Country           *string    `json:"country"`
		OldCountry        *string    `json:"Country"`
		Region            *string    `json:"region"`
		OldRegion         *string    `json:"Region"`
		City              *string    `json:"city"`
		OldCity           *string    `json:"City"`
		ASN               *uint      `json:"asn"`
		OldASN            *uint      `json:"ASN"`
		ASOrganization    *string    `json:"as_organization"`
		OldASOrganization *string    `json:"ASOrganization"`
		Active            *bool      `json:"active"`
		OldActive         *bool      `json:"Active"`
		FirstSeen         *time.Time `json:"first_seen"`
		OldFirstSeen      *time.Time `json:"FirstSeen"`
		LastSeen          *time.Time `json:"last_seen"`
		OldLastSeen       *time.Time `json:"LastSeen"`
	}
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	choose := func(a, b *string) string {
		if a != nil {
			return *a
		}
		if b != nil {
			return *b
		}
		return ""
	}
	chooseTime := func(a, b *time.Time) time.Time {
		if a != nil {
			return *a
		}
		if b != nil {
			return *b
		}
		return time.Time{}
	}
	chooseUint := func(a, b *uint) uint {
		if a != nil {
			return *a
		}
		if b != nil {
			return *b
		}
		return 0
	}
	d.RemoteIP = choose(v.RemoteIP, v.OldRemoteIP)
	d.UserAgent = choose(v.UserAgent, v.OldUserAgent)
	d.ClientApp = choose(v.ClientApp, v.OldClientApp)
	d.ClientVersion = choose(v.ClientVersion, v.OldClientVersion)
	d.OS = choose(v.OS, v.OldOS)
	d.CountryCode = choose(v.CountryCode, v.OldCountryCode)
	d.Country = choose(v.Country, v.OldCountry)
	d.Region = choose(v.Region, v.OldRegion)
	d.City = choose(v.City, v.OldCity)
	d.ASN = chooseUint(v.ASN, v.OldASN)
	d.ASOrganization = choose(v.ASOrganization, v.OldASOrganization)
	if v.Active != nil {
		d.Active = *v.Active
	} else if v.OldActive != nil {
		d.Active = *v.OldActive
	}
	d.FirstSeen = chooseTime(v.FirstSeen, v.OldFirstSeen)
	d.LastSeen = chooseTime(v.LastSeen, v.OldLastSeen)
	return nil
}

type accountUsage struct {
 Activated int64 `json:"activated,omitempty"`
	LastActivity        time.Time             `json:"last_activity"`
	UsedBytes           int64                 `json:"used_bytes"`
	UploadedBytes       int64                 `json:"uploaded_bytes"`
	DownloadedBytes     int64                 `json:"downloaded_bytes"`
	ActiveSessions      int64                 `json:"active_sessions"`
	ActiveDevices       int64                 `json:"active_devices"`
	ActiveDeviceDetails []activeDeviceDetails `json:"active_device_details"`
	LastSeen            time.Time             `json:"last_seen"`
	LastRemoteIP        string                `json:"last_remote_ip"`
	LastUserAgent       string                `json:"last_user_agent"`
	LastCountryCode     string                `json:"last_country_code"`
	LastCountry         string                `json:"last_country"`
	LastRegion          string                `json:"last_region"`
	LastCity            string                `json:"last_city"`
	LastASN             uint                  `json:"last_asn"`
	LastASOrganization  string                `json:"last_as_organization"`
}
type accountUsageDocument struct {
	Users          map[string]accountUsage `json:"users"`
	needsMigration bool
}

// UnmarshalJSON accepts the former flat username-to-usage format as well as
// the canonical {"users": {...}} document. The next write always emits the
// canonical format, preserving existing quota counters during migration.
func (d *accountUsageDocument) UnmarshalJSON(data []byte) error {
	var root map[string]json.RawMessage
	if err := json.Unmarshal(data, &root); err != nil {
		return err
	}
	if rawUsers, ok := root["users"]; ok {
		if err := json.Unmarshal(rawUsers, &d.Users); err != nil {
			return err
		}
		if d.Users == nil {
			d.Users = make(map[string]accountUsage)
		}
		var records map[string]json.RawMessage
		if err := json.Unmarshal(rawUsers, &records); err != nil {
			return err
		}
		required := []string{"used_bytes", "uploaded_bytes", "downloaded_bytes", "active_sessions", "active_devices", "active_device_details", "last_seen", "last_remote_ip", "last_user_agent", "last_country_code", "last_country", "last_region", "last_city", "last_asn", "last_as_organization"}
		for _, rawUsage := range records {
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(rawUsage, &fields); err != nil {
				return err
			}
			for _, field := range required {
				if _, exists := fields[field]; !exists {
					d.needsMigration = true
					break
				}
			}
		}
		return nil
	}
	d.needsMigration = true
	d.Users = make(map[string]accountUsage, len(root))
	for username, rawUsage := range root {
		var usage accountUsage
		if err := json.Unmarshal(rawUsage, &usage); err != nil {
			return err
		}
		d.Users[username] = usage
	}
	return nil
}
func (u *accountUsage) UnmarshalJSON(data []byte) error {
	var v struct {
 Activated int64 `json:"activated,omitempty"`
		Used              *int64                `json:"used_bytes"`
		OldUsed           *int64                `json:"UsedBytes"`
		Uploaded          *int64                `json:"uploaded_bytes"`
		OldUploaded       *int64                `json:"UploadedBytes"`
		Downloaded        *int64                `json:"downloaded_bytes"`
		OldDownloaded     *int64                `json:"DownloadedBytes"`
		Sessions          *int64                `json:"active_sessions"`
		OldSessions       *int64                `json:"ActiveSessions"`
		Devices           *int64                `json:"active_devices"`
		OldDevices        *int64                `json:"ActiveDevices"`
		DeviceDetails     []activeDeviceDetails `json:"active_device_details"`
		OldDeviceDetails  []activeDeviceDetails `json:"ActiveDeviceDetails"`
		Activity          time.Time             `json:"last_activity"`
		Seen              *time.Time            `json:"last_seen"`
		OldSeen           *time.Time            `json:"LastSeen"`
		RemoteIP          *string               `json:"last_remote_ip"`
		OldRemoteIP       *string               `json:"LastRemoteIP"`
		UserAgent         *string               `json:"last_user_agent"`
		OldUserAgent      *string               `json:"LastUserAgent"`
		CountryCode       *string               `json:"last_country_code"`
		OldCountryCode    *string               `json:"LastCountryCode"`
		Country           *string               `json:"last_country"`
		OldCountry        *string               `json:"LastCountry"`
		Region            *string               `json:"last_region"`
		OldRegion         *string               `json:"LastRegion"`
		City              *string               `json:"last_city"`
		OldCity           *string               `json:"LastCity"`
		ASN               *uint                 `json:"last_asn"`
		OldASN            *uint                 `json:"LastASN"`
		ASOrganization    *string               `json:"last_as_organization"`
		OldASOrganization *string               `json:"LastASOrganization"`
	}
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	chooseInt := func(a, b *int64) int64 {
		if a != nil {
			return *a
		}
		if b != nil {
			return *b
		}
		return 0
	}
	chooseString := func(a, b *string) string {
		if a != nil {
			return *a
		}
		if b != nil {
			return *b
		}
		return ""
	}
	chooseTime := func(a, b *time.Time) time.Time {
		if a != nil {
			return *a
		}
		if b != nil {
			return *b
		}
		return time.Time{}
	}
	u.Activated=v.Activated
 u.UsedBytes = chooseInt(v.Used, v.OldUsed)
	u.UploadedBytes = chooseInt(v.Uploaded, v.OldUploaded)
	u.DownloadedBytes = chooseInt(v.Downloaded, v.OldDownloaded)
	u.ActiveSessions = chooseInt(v.Sessions, v.OldSessions)
	u.ActiveDevices = chooseInt(v.Devices, v.OldDevices)
	u.ActiveDeviceDetails = v.DeviceDetails
	if u.ActiveDeviceDetails == nil {
		u.ActiveDeviceDetails = v.OldDeviceDetails
	}
	u.LastSeen = chooseTime(v.Seen, v.OldSeen)
	u.LastActivity = v.Activity
	u.LastRemoteIP = chooseString(v.RemoteIP, v.OldRemoteIP)
	u.LastUserAgent = chooseString(v.UserAgent, v.OldUserAgent)
	u.LastCountryCode = chooseString(v.CountryCode, v.OldCountryCode)
	u.LastCountry = chooseString(v.Country, v.OldCountry)
	u.LastRegion = chooseString(v.Region, v.OldRegion)
	u.LastCity = chooseString(v.City, v.OldCity)
	if v.ASN != nil {
		u.LastASN = *v.ASN
	} else if v.OldASN != nil {
		u.LastASN = *v.OldASN
	}
	u.LastASOrganization = chooseString(v.ASOrganization, v.OldASOrganization)
	return nil
}

func clientIPFromRequest(r *http.Request) string {
	peer := parseRequestIP(r.RemoteAddr)
	if peer != nil {
		if peer.IsLoopback() || peer.IsPrivate() || peer.IsLinkLocalUnicast() {
			for _, header := range []string{"CF-Connecting-IP", "X-Real-IP", "X-Forwarded-For"} {
				if candidate := firstValidForwardedIP(r.Header.Get(header)); candidate != "" {
					return candidate
				}
			}
		}
		return peer.String()
	}
	for _, header := range []string{"CF-Connecting-IP", "X-Real-IP", "X-Forwarded-For"} {
		if candidate := firstValidForwardedIP(r.Header.Get(header)); candidate != "" {
			return candidate
		}
	}
	return ""
}

func parseRequestIP(value string) net.IP {
	value = strings.TrimSpace(value)
	if host, _, err := net.SplitHostPort(value); err == nil {
		value = host
	}
	value = strings.Trim(value, "[]")
	return net.ParseIP(value)
}

func firstValidForwardedIP(value string) string {
	for _, candidate := range strings.Split(value, ",") {
		if ip := parseRequestIP(candidate); ip != nil && !ip.IsUnspecified() && !ip.IsMulticast() {
			return ip.String()
		}
	}
	return ""
}

type accountingStore struct {
	runtimeState
	mu             sync.Mutex
	path           string
	geoIP          *geoIPResolver
	users          map[string]accountUsage
	activeClients  map[string]map[string]int64
	counters       sync.Map
	trafficDirty   atomic.Bool
	flushStop      chan struct{}
	flushDone      chan struct{}
	flushStartOnce sync.Once
	flushCloseOnce sync.Once
	flushErr       error
}

func syncLastDeviceMetadata(usage *accountUsage) {
	if usage == nil || len(usage.ActiveDeviceDetails) == 0 {
		return
	}
	latest := -1
	for i := range usage.ActiveDeviceDetails {
		if latest < 0 || usage.ActiveDeviceDetails[i].LastSeen.After(usage.ActiveDeviceDetails[latest].LastSeen) {
			latest = i
		}
	}
	if latest < 0 {
		return
	}
	device := usage.ActiveDeviceDetails[latest]
	usage.LastRemoteIP = device.RemoteIP
	usage.LastUserAgent = device.UserAgent
	usage.LastCountryCode = device.CountryCode
	usage.LastCountry = device.Country
	usage.LastRegion = device.Region
	usage.LastCity = device.City
	usage.LastASN = device.ASN
	usage.LastASOrganization = device.ASOrganization
}

func deviceNeedsGeoIP(device activeDeviceDetails) bool {
	return device.CountryCode == "" || device.Country == "" || device.Region == "" ||
		device.City == "" || device.ASN == 0 || device.ASOrganization == ""
}

func newAccountingStore(path string) (*accountingStore, error) {
	return openStore(path, true)
}
func openStore(path string, writable bool) (*accountingStore, error) {
	geoIP, geoErr := openGeoIPResolver()
	if geoErr != nil {
		return nil, fmt.Errorf("initialize GeoIP resolver: %w", geoErr)
	}
	s := &accountingStore{path: path, geoIP: geoIP, users: make(map[string]accountUsage), activeClients: make(map[string]map[string]int64)}
	s.geoJobs = make(chan geoJob, 512)
	if path == "" {
		return s, nil
	}
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		_ = geoIP.close()
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0022 != 0 {
		_ = geoIP.close()
		return nil, errors.New("unsafe traffic usage file")
	}
	file, err := os.Open(path)
	if err != nil {
		_ = geoIP.close()
		return nil, err
	}
	defer file.Close()
	decoder := json.NewDecoder(file)
	var doc accountUsageDocument
	if err := decoder.Decode(&doc); err != nil {
		_ = geoIP.close()
		return nil, err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		_ = geoIP.close()
		return nil, errors.New("traffic usage file has trailing data")
	}
	resetSessions := false
	for username, usage := range doc.Users {
		if username == "" || usage.UsedBytes < 0 || usage.ActiveSessions < 0 {
			_ = geoIP.close()
			return nil, errors.New("invalid traffic usage record")
		}
		if usage.ActiveSessions != 0 || usage.ActiveDevices != 0 {
			resetSessions = true
		}
		usage.ActiveSessions = 0
		usage.ActiveDevices = 0
		for i := range usage.ActiveDeviceDetails {
			device := &usage.ActiveDeviceDetails[i]
			device.Active = false

		}
		// Older usage files only stored the most recent client in flat fields.
		// Restore it as historical device metadata so the panel can display it
		// even when no live session exists.
		if len(usage.ActiveDeviceDetails) == 0 && (usage.LastRemoteIP != "" || usage.LastUserAgent != "") {
			app, version, osName := parseClientDetails(usage.LastUserAgent)
			seen := usage.LastSeen
			if seen.IsZero() {
				seen = time.Now().UTC()
			}
			geo := geoIPInfo{CountryCode: usage.LastCountryCode, Country: usage.LastCountry, City: usage.LastCity, Region: usage.LastRegion, ASN: usage.LastASN, ASOrganization: usage.LastASOrganization}
			usage.ActiveDeviceDetails = []activeDeviceDetails{{
				RemoteIP: usage.LastRemoteIP, UserAgent: usage.LastUserAgent,
				ClientApp: app, ClientVersion: version, OS: osName,
				CountryCode: geo.CountryCode, Country: geo.Country,
				Region: geo.Region, City: geo.City, ASN: geo.ASN,
				ASOrganization: geo.ASOrganization, Active: false,
				FirstSeen: seen, LastSeen: seen,
			}}
			resetSessions = true
		}
		if trimHistory(&usage) {
			resetSessions = true
		}
		syncLastDeviceMetadata(&usage)
		s.users[username] = usage
	}
	if writable && (resetSessions || doc.needsMigration) {
		if err := s.persistLocked(); err != nil {
			_ = geoIP.close()
			return nil, err
		}
	}
	return s, nil
}

func loadAccountPolicy(path, username string) (accountPolicy, error) {
	doc, err := readPolicies(path)
	if err != nil {
		return accountPolicy{}, err
	}
	return checkedPolicy(doc.Users[username])
}

func checkedPolicy(policy accountPolicy) (accountPolicy, error) {
	if policy.TrafficLimitBytes < 0 {
		return accountPolicy{}, errors.New("invalid user traffic limit")
	}
	if policy.ExpiresAt != "" {
		expires, err := time.Parse(time.RFC3339, policy.ExpiresAt)
		if err != nil {
			return accountPolicy{}, errors.New("invalid user expiry")
		}
		if !time.Now().Before(expires) {
			return accountPolicy{}, errTrafficLimitReached
		}
	}
	if policy.Disabled {
		return accountPolicy{}, errTrafficLimitReached
	}
	return policy, nil
}

func (s *accountingStore) startFlushLoop() {
	s.flushStartOnce.Do(func() {
		s.flushStop = make(chan struct{})
		s.flushDone = make(chan struct{})
		s.startWorkers()
		go func() {
			ticker := time.NewTicker(time.Second)
			defer ticker.Stop()
			defer close(s.flushDone)
			for {
				select {
				case <-ticker.C:
					err := s.flush()
					if err != nil && s.flushErr == nil {
						log.Printf("traffic snapshot failed; retrying: %v", err)
					}
					s.flushErr = err
				case <-s.flushStop:
					s.workers.Wait()
					s.flushErr = s.flush()
					return
				}
			}
		}()
	})
}

func (s *accountingStore) close() error {
	if s.flushStop == nil {
		return s.geoIP.close()
	}
	if s.listener != nil {
		_ = s.listener.Close()
	}
	s.flushCloseOnce.Do(func() { close(s.flushStop) })
	<-s.flushDone
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.geoIP.close(); s.flushErr == nil {
		s.flushErr = err
	}
	return s.flushErr
}

func (s *accountingStore) usage(username string) accountUsage {
	s.mu.Lock()
	defer s.mu.Unlock()
	return cloneUsage(s.mergeTrafficLocked(username, s.users[username]))
}
func parseClientDetails(userAgent string) (app, version, osName string) {
	ua := strings.TrimSpace(userAgent)
	if ua == "" {
		return "", "", ""
	}
	lower := strings.ToLower(ua)
	switch {
	case strings.Contains(lower, "shadowrocket"):
		app = "Shadowrocket"
	case strings.Contains(lower, "sing-box"):
		app = "sing-box"
	case strings.Contains(lower, "clash"):
		app = "Clash"
	case strings.Contains(lower, "nekoray"):
		app = "NekoRay"
	case strings.Contains(lower, "v2ray"):
		app = "V2Ray"
	case strings.Contains(lower, "naiveproxy"):
		app = "NaiveProxy"
	case strings.Contains(lower, "curl/"):
		app = "curl"
	case strings.Contains(lower, "mozilla/"):
		app = "Браузер"
	default:
		first := strings.Fields(ua)[0]
		if slash := strings.IndexByte(first, '/'); slash > 0 {
			app, version = first[:slash], first[slash+1:]
		} else {
			app = first
		}
	}
	if version == "" {
		if i := strings.Index(lower, strings.ToLower(app)+"/"); i >= 0 {
			v := ua[i+len(app)+1:]
			if j := strings.IndexAny(v, " ;()"); j >= 0 {
				v = v[:j]
			}
			version = v
		}
	}
	switch {
	case strings.Contains(lower, "android"):
		osName = "Android"
	case strings.Contains(lower, "iphone") || strings.Contains(lower, "ipad") || strings.Contains(lower, "ios"):
		osName = "iOS"
	case strings.Contains(lower, "windows"):
		osName = "Windows"
	case strings.Contains(lower, "mac os") || strings.Contains(lower, "macintosh"):
		osName = "macOS"
	case strings.Contains(lower, "linux"):
		osName = "Linux"
	case strings.Contains(lower, "openbsd"):
		osName = "OpenBSD"
	case strings.Contains(lower, "freebsd"):
		osName = "FreeBSD"
	}
	return app, version, osName
}

func (s *accountingStore) session(username string, delta int64, remoteIP, userAgent string, limits ...userConstraints) error {
	if username == "" {
		return nil
	}
	if len(userAgent) > 512 {
		userAgent = strings.ToValidUTF8(userAgent[:512], "?")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	value := s.users[username]
 if delta>0 && len(limits)>0{
  c:=limits[0]
  if !allowIP(s.activeClients[username],remoteIP,c.MaxIPs){return errTrafficLimitReached}
  if c.Days>0{
   now:=time.Now().Unix()
   if value.Activated==0{value.Activated=now}
   if expiredActivation(value.Activated,c.Days,now){return errTrafficLimitReached}
  }
 }
	value.ActiveSessions += delta
	if value.ActiveSessions < 0 {
		value.ActiveSessions = 0
	}

	deviceKey := remoteIP + "\x00" + userAgent
	if s.activeClients[username] == nil {
		s.activeClients[username] = make(map[string]int64)
	}
	now := time.Now().UTC()

	deviceIndex := -1
	for i := range value.ActiveDeviceDetails {
		device := &value.ActiveDeviceDetails[i]
		if device.RemoteIP == remoteIP && device.UserAgent == userAgent {
			deviceIndex = i
			break
		}
	}

	if delta > 0 {
		if s.activeClients[username][deviceKey] == 0 {
			value.ActiveDevices++
			app, version, osName := parseClientDetails(userAgent)
			geo := geoIPInfo{}
			if deviceIndex < 0 || deviceNeedsGeoIP(value.ActiveDeviceDetails[deviceIndex]) {
				s.enqueueGeo(username, remoteIP, userAgent)
			}
			detail := activeDeviceDetails{
				RemoteIP: remoteIP, UserAgent: userAgent,
				ClientApp: app, ClientVersion: version, OS: osName,
				CountryCode: geo.CountryCode, Country: geo.Country,
				Region: geo.Region, City: geo.City, ASN: geo.ASN,
				ASOrganization: geo.ASOrganization, Active: true,
				FirstSeen: now, LastSeen: now,
			}
			if deviceIndex >= 0 {
				old := value.ActiveDeviceDetails[deviceIndex]
				detail.FirstSeen = old.FirstSeen
				if detail.ClientApp == "" {
					detail.ClientApp = old.ClientApp
				}
				if detail.ClientVersion == "" {
					detail.ClientVersion = old.ClientVersion
				}
				if detail.OS == "" {
					detail.OS = old.OS
				}
				if detail.CountryCode == "" {
					detail.CountryCode = old.CountryCode
				}
				if detail.Country == "" {
					detail.Country = old.Country
				}
				if detail.Region == "" {
					detail.Region = old.Region
				}
				if detail.City == "" {
					detail.City = old.City
				}
				if detail.ASN == 0 {
					detail.ASN = old.ASN
				}
				if detail.ASOrganization == "" {
					detail.ASOrganization = old.ASOrganization
				}
				value.ActiveDeviceDetails[deviceIndex] = detail
			} else {
				value.ActiveDeviceDetails = append(value.ActiveDeviceDetails, detail)
			}
		} else if deviceIndex >= 0 {
			value.ActiveDeviceDetails[deviceIndex].LastSeen = now
			value.ActiveDeviceDetails[deviceIndex].Active = true
		}
		s.activeClients[username][deviceKey] += delta
	} else if delta < 0 {
		remaining := s.activeClients[username][deviceKey] + delta
		if remaining <= 0 {
			if s.activeClients[username][deviceKey] > 0 && value.ActiveDevices > 0 {
				value.ActiveDevices--
			}
			delete(s.activeClients[username], deviceKey)
			if deviceIndex >= 0 {
				value.ActiveDeviceDetails[deviceIndex].Active = false
				value.ActiveDeviceDetails[deviceIndex].LastSeen = now
				// Move the closed device to the end of the eviction order.
				d := value.ActiveDeviceDetails[deviceIndex]
				copy(value.ActiveDeviceDetails[deviceIndex:], value.ActiveDeviceDetails[deviceIndex+1:])
				value.ActiveDeviceDetails[len(value.ActiveDeviceDetails)-1] = d
			}
		} else {
			s.activeClients[username][deviceKey] = remaining
		}
	}
	if value.ActiveDevices < 0 {
		value.ActiveDevices = 0
	}
	if delta > 0 {
		value.LastActivity = now
		value.LastSeen = now
		value.LastRemoteIP = remoteIP
		value.LastUserAgent = userAgent
	}
	trimHistory(&value)
	syncLastDeviceMetadata(&value)
	s.users[username] = value
	s.invalidateUsageLocked(username)
	return nil
}
func (s *accountingStore) snapshot() map[string]accountUsage {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := make(map[string]accountUsage, len(s.users))
	for username, value := range s.users {
		result[username] = cloneUsage(s.mergeTrafficLocked(username, value))
	}
	return result
}

// Only used during initialization and by a detached snapshot writer.
func (s *accountingStore) persistLocked() error {
	if s.path == "" {
		return nil
	}
	for name, u := range s.users {
		s.users[name] = s.mergeTrafficLocked(name, u)
	}
	data, err := json.Marshal(accountUsageDocument{Users: s.users})
	if err != nil {
		return err
	}
	return publishUsage(s.path, append(data, '\n'))
}

type quotaTracker struct {
	key           []byte
	revoked       chan struct{}
	mu            sync.Mutex
	store         *accountingStore
	username      string
	policyPath    string
	limit         int64
	policyChecked time.Time
	cachedPolicy  accountPolicy
	stop          func()
	stopOnce      sync.Once
}

func (q *quotaTracker) abort() {
	if q.stop != nil {
		q.stopOnce.Do(q.stop)
	}
}
func (q *quotaTracker) reserve(requested int) (int, error) {
	if requested <= 0 {
		return 0, nil
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	select {
	case <-q.revoked:
		return 0, errTrafficLimitReached
	default:
	}
	if q.policyPath != "" && (q.policyChecked.IsZero() || time.Since(q.policyChecked) >= time.Second) {
		policy, policyErr := q.store.policy(q.policyPath, q.username)
		q.policyChecked = time.Now()
		if policyErr != nil {
			go q.abort()
			return 0, errTrafficLimitReached
		}
		q.cachedPolicy = policy
		q.store.setPolicyLimit(q.username, policy.TrafficLimitBytes)
	}
	if q.policyPath != "" {
		q.limit = q.cachedPolicy.TrafficLimitBytes
	}
	reserved, err := q.store.reserve(q.username, requested, q.limit)
	if errors.Is(err, errTrafficLimitReached) {
		go q.abort()
	}
	return reserved, err
}
func (q *quotaTracker) commit(reserved, actual int) error {
	return q.commitDirection(reserved, actual, "")
}
func (q *quotaTracker) commitDirection(reserved, actual int, direction string) error {
	q.mu.Lock()
	limits:=q.cachedPolicy.Constraints
	err:=q.store.commitDirection(q.username,reserved,actual,direction)
	q.mu.Unlock()
	if err!=nil || actual<1{return err}
	mbps:=limits.DownMbps
	if direction=="upload"{mbps=limits.UpMbps}
	if mbps<=0{return nil}
	delay:=q.store.counter(q.username).pace(time.Now(),actual,mbps,direction=="upload")
	timer:=time.NewTimer(delay)
	defer timer.Stop()
	select{case <-timer.C:return nil;case <-q.revoked:return errTrafficLimitReached}
}

type accountingReader struct {
	source    io.Reader
	tracker   *quotaTracker
	direction string
}

func (r accountingReader) Read(p []byte) (int, error) {
	reserved, err := r.tracker.reserve(len(p))
	if err != nil {
		return 0, err
	}
	if reserved == 0 {
		return 0, nil
	}
	n, readErr := r.source.Read(p[:reserved])
	if commitErr := r.tracker.commitDirection(reserved, n, r.direction); commitErr != nil {
		return n, commitErr
	}
	if n == 0 && readErr == nil {
		return 0, io.ErrNoProgress
	}
	return n, readErr
}

type accountingReadCloser struct {
	io.ReadCloser
	tracker   *quotaTracker
	direction string
}

func (r accountingReadCloser) Read(p []byte) (int, error) {
	return accountingReader{source: r.ReadCloser, tracker: r.tracker, direction: r.direction}.Read(p)
}

type accountingConn struct {
	net.Conn
	tracker   *quotaTracker
	direction string
}

func (c accountingConn) Read(p []byte) (int, error) {
	return accountingReader{source: c.Conn, tracker: c.tracker, direction: c.direction}.Read(p)
}
func (c accountingConn) CloseWrite() error {
	if half, ok := c.Conn.(interface{ CloseWrite() error }); ok {
		return half.CloseWrite()
	}
	return nil
}
