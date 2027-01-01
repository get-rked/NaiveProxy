package forwardproxy

import (
	"errors"
	"math"
	"sync"
	"time"
)

// Metadata and membership use store.mu. Streams of an existing account
// only take its own lock. Lock order for snapshots is store.mu -> counter.mu.
type trafficCounter struct {
 nextUp,nextDown time.Time
	mu              sync.Mutex
	used, up, down  int64
	reserved, limit int64
	known           bool
	activity        time.Time
}

func (s *accountingStore) counter(name string) *trafficCounter {
	if v, ok := s.counters.Load(name); ok {
		return v.(*trafficCounter)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if v, ok := s.counters.Load(name); ok {
		return v.(*trafficCounter)
	}
	u := s.users[name]
	c := &trafficCounter{used: u.UsedBytes, up: u.UploadedBytes, down: u.DownloadedBytes}
	s.users[name] = u
	s.counters.Store(name, c)
	return c
}

func (s *accountingStore) mergeTrafficLocked(name string, u accountUsage) accountUsage {
	if v, ok := s.counters.Load(name); ok {
		c := v.(*trafficCounter)
		c.mu.Lock()
		u.UsedBytes, u.UploadedBytes, u.DownloadedBytes = c.used, c.up, c.down
		if c.activity.After(u.LastActivity) {
			u.LastActivity = c.activity
		}
		c.mu.Unlock()
	}
	return u
}

func (s *accountingStore) usedBytes(name string) int64 {
	c := s.counter(name)
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.used
}

func (s *accountingStore) setPolicyLimit(name string, limit int64) {
	c := s.counter(name)
	c.mu.Lock()
	c.limit, c.known = limit, true
	c.mu.Unlock()
}

func (s *accountingStore) reserve(name string, requested int, limit int64) (int, error) {
	if requested <= 0 {
		return 0, nil
	}
	c := s.counter(name)
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.known {
		c.limit, c.known = limit, true
	}
	// Include in-flight reads even on unlimited plans. An administrator
	// can impose a new limit before the outstanding bytes are committed.
	if c.limit > 0 {
		left := c.limit - c.used - c.reserved
		if left <= 0 {
			return 0, errTrafficLimitReached
		}
		if int64(requested) > left {
			requested = int(left)
		}
	}
	c.reserved += int64(requested)
	return requested, nil
}

func (s *accountingStore) commit(name string, reserved, actual int) error {
	return s.commitDirection(name, reserved, actual, "")
}

func (s *accountingStore) commitDirection(name string, reserved, actual int, direction string) error {
	return s.recordBytes(name, int64(reserved), int64(actual), direction)
}

func (s *accountingStore) addBytes(name string, count int64) error {
	if name == "" || count <= 0 {
		return nil
	}
	return s.recordBytes(name, 0, count, "")
}

func (s *accountingStore) recordBytes(name string, reserved, n int64, direction string) error {
	c := s.counter(name)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.reserved = max(0, c.reserved-reserved)
	if n <= 0 {
		return nil
	}
	if c.used > math.MaxInt64-n {
		return errors.New("traffic counter overflow")
	}
	c.used += n
	switch direction {
	case "upload":
		c.up += n
	case "download":
		c.down += n
	}
	c.activity = time.Now().UTC()
	if !s.trafficDirty.Load() {
		s.trafficDirty.Store(true)
	}
	return nil
}
