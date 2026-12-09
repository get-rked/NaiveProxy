package forwardproxy

import (
	"encoding/json"
	"errors"
	"io"
	"net"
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
type clientDevice struct { RemoteIP string `json:"remote_ip,omitempty"`; UserAgent string `json:"user_agent,omitempty"`; LastSeen time.Time `json:"last_seen,omitempty"` }
type accountUsage struct {
 UsedBytes int64 `json:"used_bytes"`
 UploadedBytes int64 `json:"uploaded_bytes"`
 DownloadedBytes int64 `json:"downloaded_bytes"`
 ActiveSessions int64 `json:"active_sessions"`
 LastSeen time.Time `json:"last_seen,omitempty"`
 Devices []clientDevice `json:"devices,omitempty"`
}
type accountUsageDocument struct { Users map[string]accountUsage `json:"users"` }

type accountingStore struct { mu sync.Mutex; path string; users map[string]accountUsage; reserved map[string]int64; policyLimits map[string]int64; policyKnown map[string]bool; dirtyBytes int64; lastPersist time.Time; flushStop chan struct{}; flushDone chan struct{}; flushStartOnce sync.Once; flushCloseOnce sync.Once; flushErr error }

func newAccountingStore(path string) (*accountingStore, error) {
	s := &accountingStore{path:path, users:make(map[string]accountUsage), reserved:make(map[string]int64), policyLimits:make(map[string]int64), policyKnown:make(map[string]bool), lastPersist:time.Now()}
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
		if usage.ActiveSessions != 0 { resetSessions = true }
		usage.ActiveSessions = 0
		s.users[username] = usage
	}
	if resetSessions { if err := s.persistLocked(); err != nil { return nil, err } }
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
	if delta > 0 {
 now:=time.Now().UTC();value.LastSeen=now
 if remoteIP!="" { found:=false;for i:=range value.Devices {if value.Devices[i].RemoteIP==remoteIP&&value.Devices[i].UserAgent==userAgent {value.Devices[i].LastSeen=now;found=true;break}}
 if !found {value.Devices=append(value.Devices,clientDevice{RemoteIP:remoteIP,UserAgent:userAgent,LastSeen:now})}
 if len(value.Devices)>10 {value.Devices=append([]clientDevice(nil),value.Devices[len(value.Devices)-10:]...)}}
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
	value.LastSeen = time.Now().UTC()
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
	value.UsedBytes += count; value.LastSeen = time.Now().UTC(); s.users[username] = value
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
