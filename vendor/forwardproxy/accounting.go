package forwardproxy

import (
	"encoding/json"
	"errors"
	"io"
	"net"
 "net/http"
 "strings"
	"os"
	"path/filepath"
	"sync"
	"time"
)

var errTrafficLimitReached = errors.New("user traffic limit reached")

type accountPolicy struct {
	ExpiresAt string `json:"expires_at,omitempty"`
	TrafficLimitBytes int64 `json:"traffic_limit_bytes,omitempty"`
	Disabled bool `json:"disabled,omitempty"`
}
type accountPolicyDocument struct { Users map[string]accountPolicy `json:"users"` }
type accountUsage struct {
 UsedBytes int64 `json:"used_bytes"`
 UploadedBytes int64 `json:"uploaded_bytes"`
 DownloadedBytes int64 `json:"downloaded_bytes"`
 ActiveSessions int64 `json:"active_sessions"`
 ActiveDevices int64 `json:"active_devices"`
 LastSeen time.Time `json:"last_seen"`
 LastRemoteIP string `json:"last_remote_ip"`
 LastUserAgent string `json:"last_user_agent"`
}
type accountUsageDocument struct { Users map[string]accountUsage `json:"users"`; needsMigration bool }

// UnmarshalJSON accepts the former flat username-to-usage format as well as
// the canonical {"users": {...}} document. The next write always emits the
// canonical format, preserving existing quota counters during migration.
func (d *accountUsageDocument) UnmarshalJSON(data []byte) error {
 var root map[string]json.RawMessage
 if err := json.Unmarshal(data, &root); err != nil { return err }
 if rawUsers, ok := root["users"]; ok {
  if err := json.Unmarshal(rawUsers, &d.Users); err != nil { return err }
  if d.Users == nil { d.Users = make(map[string]accountUsage) }
  var records map[string]json.RawMessage
  if err := json.Unmarshal(rawUsers, &records); err != nil { return err }
  required := []string{"used_bytes", "uploaded_bytes", "downloaded_bytes", "active_sessions", "active_devices", "last_seen", "last_remote_ip", "last_user_agent"}
  for _, rawUsage := range records {
   var fields map[string]json.RawMessage
   if err := json.Unmarshal(rawUsage, &fields); err != nil { return err }
   for _, field := range required {
    if _, exists := fields[field]; !exists { d.needsMigration = true; break }
   }
  }
  return nil
 }
 d.needsMigration = true
 d.Users = make(map[string]accountUsage, len(root))
 for username, rawUsage := range root {
  var usage accountUsage
  if err := json.Unmarshal(rawUsage, &usage); err != nil { return err }
  d.Users[username] = usage
 }
 return nil
}
func (u *accountUsage) UnmarshalJSON(data []byte) error {
 var v struct {
  Used *int64 `json:"used_bytes"`; OldUsed *int64 `json:"UsedBytes"`
  Uploaded *int64 `json:"uploaded_bytes"`; OldUploaded *int64 `json:"UploadedBytes"`
  Downloaded *int64 `json:"downloaded_bytes"`; OldDownloaded *int64 `json:"DownloadedBytes"`
  Sessions *int64 `json:"active_sessions"`; OldSessions *int64 `json:"ActiveSessions"`
  Devices *int64 `json:"active_devices"`
  Seen *time.Time `json:"last_seen"`; OldSeen *time.Time `json:"LastSeen"`
  RemoteIP *string `json:"last_remote_ip"`; OldRemoteIP *string `json:"LastRemoteIP"`
  UserAgent *string `json:"last_user_agent"`; OldUserAgent *string `json:"LastUserAgent"`
 }
 if err:=json.Unmarshal(data,&v);err!=nil{return err}
 chooseInt:=func(a,b *int64)int64{if a!=nil{return *a};if b!=nil{return *b};return 0}
 chooseString:=func(a,b *string)string{if a!=nil{return *a};if b!=nil{return *b};return ""}
 chooseTime:=func(a,b *time.Time)time.Time{if a!=nil{return *a};if b!=nil{return *b};return time.Time{}}
 u.UsedBytes=chooseInt(v.Used,v.OldUsed);u.UploadedBytes=chooseInt(v.Uploaded,v.OldUploaded);u.DownloadedBytes=chooseInt(v.Downloaded,v.OldDownloaded)
 u.ActiveSessions=chooseInt(v.Sessions,v.OldSessions);u.ActiveDevices=chooseInt(v.Devices,nil);u.LastSeen=chooseTime(v.Seen,v.OldSeen)
 u.LastRemoteIP=chooseString(v.RemoteIP,v.OldRemoteIP);u.LastUserAgent=chooseString(v.UserAgent,v.OldUserAgent)
 return nil
}

func clientIPFromRequest(r *http.Request) string {
 peer:=parseRequestIP(r.RemoteAddr)
 if peer!=nil {
  if peer.IsLoopback()||peer.IsPrivate()||peer.IsLinkLocalUnicast() {
   for _,header:=range []string{"CF-Connecting-IP","X-Real-IP","X-Forwarded-For"} {
    if candidate:=firstValidForwardedIP(r.Header.Get(header));candidate!="" { return candidate }
   }
  }
  return peer.String()
 }
 for _,header:=range []string{"CF-Connecting-IP","X-Real-IP","X-Forwarded-For"} {
  if candidate:=firstValidForwardedIP(r.Header.Get(header));candidate!="" { return candidate }
 }
 return ""
}

func parseRequestIP(value string) net.IP {
 value=strings.TrimSpace(value)
 if host,_,err:=net.SplitHostPort(value);err==nil { value=host }
 value=strings.Trim(value,"[]")
 return net.ParseIP(value)
}

func firstValidForwardedIP(value string) string {
 for _,candidate:=range strings.Split(value,",") {
  if ip:=parseRequestIP(candidate);ip!=nil&&!ip.IsUnspecified()&&!ip.IsMulticast() { return ip.String() }
 }
 return ""
}

type accountingStore struct { mu sync.Mutex; path string; users map[string]accountUsage; activeClients map[string]map[string]int64; reserved map[string]int64; policyLimits map[string]int64; policyKnown map[string]bool; dirtyBytes int64; lastPersist time.Time; flushStop chan struct{}; flushDone chan struct{}; flushStartOnce sync.Once; flushCloseOnce sync.Once; flushErr error }

func newAccountingStore(path string) (*accountingStore, error) {
	s := &accountingStore{path:path, users:make(map[string]accountUsage), activeClients:make(map[string]map[string]int64), reserved:make(map[string]int64), policyLimits:make(map[string]int64), policyKnown:make(map[string]bool), lastPersist:time.Now()}
	if path == "" { return s, nil }
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) { return s, nil }
	if err != nil { return nil, err }
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0022 != 0 { return nil, errors.New("unsafe traffic usage file") }
	file, err := os.Open(path); if err != nil { return nil, err }; defer file.Close()
	decoder := json.NewDecoder(io.LimitReader(file, 4<<20))
	var doc accountUsageDocument
	if err := decoder.Decode(&doc); err != nil { return nil, err }
	if err := decoder.Decode(new(any)); err != io.EOF { return nil, errors.New("traffic usage file has trailing data") }
	resetSessions := false
	for username, usage := range doc.Users {
		if username == "" || usage.UsedBytes < 0 || usage.ActiveSessions < 0 { return nil, errors.New("invalid traffic usage record") }
		if usage.ActiveSessions != 0 || usage.ActiveDevices != 0 { resetSessions = true }
		usage.ActiveSessions = 0
		usage.ActiveDevices = 0
		s.users[username] = usage
	}
	if resetSessions || doc.needsMigration { if err := s.persistLocked(); err != nil { return nil, err } }
	return s, nil
}

func loadAccountPolicy(path, username string) (accountPolicy, error) {
	if path == "" { return accountPolicy{}, nil }
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) { return accountPolicy{}, errors.New("user policy file is missing") }
	if err != nil { return accountPolicy{}, err }
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0022 != 0 { return accountPolicy{}, errors.New("unsafe user policy file") }
	file, err := os.Open(path); if err != nil { return accountPolicy{}, err }; defer file.Close()
	decoder := json.NewDecoder(io.LimitReader(file, 1<<20))
	var doc accountPolicyDocument
	if err := decoder.Decode(&doc); err != nil { return accountPolicy{}, err }
	if err := decoder.Decode(new(any)); err != io.EOF { return accountPolicy{}, errors.New("user policy file has trailing data") }
	policy := doc.Users[username]
	if policy.TrafficLimitBytes < 0 { return accountPolicy{}, errors.New("invalid user traffic limit") }
	if policy.ExpiresAt != "" {
		expires, err := time.Parse(time.RFC3339, policy.ExpiresAt)
		if err != nil { return accountPolicy{}, errors.New("invalid user expiry") }
		if !time.Now().Before(expires) { return accountPolicy{}, errTrafficLimitReached }
	}
	if policy.Disabled { return accountPolicy{}, errTrafficLimitReached }
	return policy, nil
}

func (s *accountingStore) startFlushLoop() {
	s.flushStartOnce.Do(func() {
		s.flushStop = make(chan struct{})
		s.flushDone = make(chan struct{})
		go func() {
			ticker := time.NewTicker(time.Second)
			defer ticker.Stop()
			defer close(s.flushDone)
			flush := func() {
				s.mu.Lock()
				defer s.mu.Unlock()
				if s.dirtyBytes == 0 { return }
				if err := s.persistLocked(); err != nil { s.flushErr = err } else { s.flushErr = nil }
			}
			for {
				select {
				case <-ticker.C: flush()
				case <-s.flushStop: flush(); return
				}
			}
		}()
	})
}

func (s *accountingStore) close() error {
	if s.flushStop == nil { return nil }
	s.flushCloseOnce.Do(func(){ close(s.flushStop) })
	<-s.flushDone
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.flushErr
}

func (s *accountingStore) usage(username string) accountUsage {
	s.mu.Lock(); defer s.mu.Unlock(); return s.users[username]
}
func (s *accountingStore) session(username string, delta int64, remoteIP, userAgent string) error {
	if username == "" { return nil }
	s.mu.Lock(); defer s.mu.Unlock()
	value := s.users[username]; value.ActiveSessions += delta
	if value.ActiveSessions < 0 { value.ActiveSessions = 0 }
	deviceKey := remoteIP + "\x00" + userAgent
	if s.activeClients[username] == nil { s.activeClients[username] = make(map[string]int64) }
	if delta > 0 {
		if s.activeClients[username][deviceKey] == 0 { value.ActiveDevices++ }
		s.activeClients[username][deviceKey] += delta
	} else if delta < 0 {
		remaining := s.activeClients[username][deviceKey] + delta
		if remaining <= 0 {
			if s.activeClients[username][deviceKey] > 0 && value.ActiveDevices > 0 { value.ActiveDevices-- }
			delete(s.activeClients[username], deviceKey)
		} else { s.activeClients[username][deviceKey] = remaining }
	}
	if value.ActiveDevices < 0 { value.ActiveDevices = 0 }
	if delta > 0 {
		value.LastSeen = time.Now().UTC()
		value.LastRemoteIP = remoteIP
		value.LastUserAgent = userAgent
	}
	s.users[username] = value
	return s.persistLocked()
}
func (s *accountingStore) setPolicyLimit(username string, limit int64) {
	s.mu.Lock()
	s.policyLimits[username] = limit
	s.policyKnown[username] = true
	s.mu.Unlock()
}

func (s *accountingStore) reserve(username string, requested int, limit int64) (int, error) {
	if requested <= 0 { return 0, nil }
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.policyKnown[username] { limit = s.policyLimits[username] } else { s.policyLimits[username] = limit; s.policyKnown[username] = true }
	if limit > 0 {
		used := s.users[username].UsedBytes
		remaining := limit - used - s.reserved[username]
		if remaining <= 0 { return 0, errTrafficLimitReached }
		if int64(requested) > remaining { requested = int(remaining) }
	}
	s.reserved[username] += int64(requested)
	return requested, nil
}

func (s *accountingStore) commit(username string, reserved, actual int) error { return s.commitDirection(username,reserved,actual,"") }
func (s *accountingStore) commitDirection(username string,reserved,actual int,direction string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reserved[username] -= int64(reserved)
	if s.reserved[username] < 0 { s.reserved[username] = 0 }
	if actual <= 0 { return nil }
	value := s.users[username]
	if value.UsedBytes > int64(^uint64(0)>>1)-int64(actual) { return errors.New("traffic counter overflow") }
	value.UsedBytes += int64(actual)
	if direction == "upload" { value.UploadedBytes += int64(actual) } else if direction == "download" { value.DownloadedBytes += int64(actual) }
	s.users[username] = value
	s.dirtyBytes += int64(actual)
	if s.dirtyBytes >= 16<<20 || time.Since(s.lastPersist) >= time.Second { return s.persistLocked() }
	return nil
}

func (s *accountingStore) addBytes(username string, count int64) error {
	if username == "" || count <= 0 { return nil }
	s.mu.Lock(); defer s.mu.Unlock()
	value := s.users[username]
	if value.UsedBytes > int64(^uint64(0)>>1)-count { return errors.New("traffic counter overflow") }
	value.UsedBytes += count; s.users[username] = value
	s.dirtyBytes += count
	if s.dirtyBytes >= 16<<20 || time.Since(s.lastPersist) >= time.Second { return s.persistLocked() }
	return nil
}
func (s *accountingStore) snapshot() map[string]accountUsage {
	s.mu.Lock(); defer s.mu.Unlock()
	result := make(map[string]accountUsage, len(s.users))
	for username, value := range s.users { result[username] = value }
	return result
}
func (s *accountingStore) persistLocked() error {
	if s.path == "" { s.dirtyBytes = 0; s.lastPersist = time.Now(); return nil }
	tmp, err := os.CreateTemp(filepath.Dir(s.path), ".traffic-usage-*"); if err != nil { return err }
	name := tmp.Name(); defer os.Remove(name)
	if err := tmp.Chmod(0600); err != nil { tmp.Close(); return err }
	if err := json.NewEncoder(tmp).Encode(accountUsageDocument{Users:s.users}); err != nil { tmp.Close(); return err }
	if err := tmp.Sync(); err != nil { tmp.Close(); return err }
	if err := tmp.Close(); err != nil { return err }
	if err := os.Rename(name, s.path); err != nil { return err }
	s.dirtyBytes = 0
	s.lastPersist = time.Now()
	return nil
}

type quotaTracker struct { mu sync.Mutex; store *accountingStore; username string; policyPath string; limit int64; policyChecked time.Time; cachedPolicy accountPolicy; stop func(); stopOnce sync.Once }
func (q *quotaTracker) abort() { if q.stop != nil { q.stopOnce.Do(q.stop) } }
func (q *quotaTracker) reserve(requested int) (int, error) {
	if requested <= 0 { return 0, nil }
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.policyPath != "" && (q.policyChecked.IsZero() || time.Since(q.policyChecked) >= time.Second) {
		policy, policyErr := loadAccountPolicy(q.policyPath, q.username)
		q.policyChecked = time.Now()
		if policyErr != nil { go q.abort(); return 0, errTrafficLimitReached }
		q.cachedPolicy = policy
		q.store.setPolicyLimit(q.username, policy.TrafficLimitBytes)
	}
	if q.policyPath != "" { q.limit = q.cachedPolicy.TrafficLimitBytes }
	reserved, err := q.store.reserve(q.username, requested, q.limit)
	if errors.Is(err, errTrafficLimitReached) { go q.abort() }
	return reserved, err
}
func (q *quotaTracker) commit(reserved,actual int)error{return q.commitDirection(reserved,actual,"")}
func (q *quotaTracker) commitDirection(reserved,actual int,direction string)error{q.mu.Lock();defer q.mu.Unlock();return q.store.commitDirection(q.username,reserved,actual,direction)}
type accountingReader struct { source io.Reader; tracker *quotaTracker; direction string }
func (r accountingReader) Read(p []byte) (int, error) {
	reserved, err := r.tracker.reserve(len(p)); if err != nil { return 0, err }; if reserved == 0 { return 0, nil }
	n, readErr := r.source.Read(p[:reserved])
	if commitErr := r.tracker.commitDirection(reserved, n, r.direction); commitErr != nil { return n, commitErr }
	if n == 0 && readErr == nil { return 0, io.ErrNoProgress }; return n, readErr
}
type accountingReadCloser struct { io.ReadCloser; tracker *quotaTracker; direction string }
func (r accountingReadCloser) Read(p []byte) (int, error) { return accountingReader{source:r.ReadCloser, tracker:r.tracker, direction:r.direction}.Read(p) }
type accountingConn struct { net.Conn; tracker *quotaTracker; direction string }
func (c accountingConn) Read(p []byte) (int, error) { return accountingReader{source:c.Conn, tracker:c.tracker, direction:c.direction}.Read(p) }
func (c accountingConn) CloseWrite() error {
	if half, ok := c.Conn.(interface{ CloseWrite() error }); ok { return half.CloseWrite() }
	return nil
}
