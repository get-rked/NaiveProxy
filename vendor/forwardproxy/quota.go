package forwardproxy

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
)

var ErrTrafficQuotaExceeded = errors.New("proxy traffic quota exhausted or user revoked")

type TrafficLimit struct {
	Username string `json:"username"`
	UserID string `json:"user_id,omitempty"`
	LimitBytes int64 `json:"limit_bytes"`
	UsedBytes int64 `json:"used_bytes"`
}

type userQuota struct {
	used atomic.Int64
	limit atomic.Int64
	revoked atomic.Bool
	credentialHash [32]byte
	userID string
}

var quotaRegistry = struct {
	sync.Mutex
	states map[string]*userQuota
}{states: make(map[string]*userQuota)}

func configureUserQuotas(credentials [][]byte, limits []TrafficLimit) map[string]*userQuota {
	quotaRegistry.Lock()
	defer quotaRegistry.Unlock()

	configs := make(map[string]TrafficLimit, len(limits))
	for _, limit := range limits { configs[limit.Username] = limit }
	result := make(map[string]*userQuota, len(credentials))
	for _, encoded := range credentials {
		raw, err := base64.StdEncoding.DecodeString(string(encoded))
		if err != nil { continue }
		split := bytes.IndexByte(raw, ':')
		if split <= 0 { continue }
		username := string(raw[:split])
		hash := sha256.Sum256(raw)
		config := configs[username]
		identity := config.UserID
		if identity == "" {
			// Handlers without an explicit manager user ID (including independent
			// Caddy instances and upstream tests) must not revoke each other's
			// credentials merely because they share a username.
			identity = fmt.Sprintf("%s:%x", username, hash)
		}
		state := quotaRegistry.states[identity]
		if state == nil || state.revoked.Load() || state.credentialHash != hash {
			previousUsed := int64(0)
			if state != nil { previousUsed = state.used.Load(); state.revoked.Store(true) }
			state = &userQuota{credentialHash: hash, userID: config.UserID}
			if config.UsedBytes > previousUsed { previousUsed = config.UsedBytes }
			state.used.Store(previousUsed)
			state.limit.Store(config.LimitBytes)
			quotaRegistry.states[identity] = state
		} else {
			if config.UsedBytes > state.used.Load() { state.used.Store(config.UsedBytes) }
			state.limit.Store(config.LimitBytes)
		}
		result[username] = state
	}
	return result
}

func (q *userQuota) Reserve(request int64) (int64, bool) {
	if request <= 0 { return 0, false }
	if q == nil { return request, false }
	if q.revoked.Load() { return 0, false }
	for {
		limit := q.limit.Load()
		if limit <= 0 { return request, false }
		used := q.used.Load()
		remaining := limit - used
		if remaining <= 0 { return 0, true }
		grant := request
		if grant > remaining { grant = remaining }
		if q.used.CompareAndSwap(used, used+grant) { return grant, true }
	}
}

func (q *userQuota) Refund(reserved, actual int64, tracked bool) {
	if q != nil && tracked && reserved > actual { q.used.Add(actual-reserved) }
}

func (q *userQuota) Exceeded() bool {
	if q == nil { return false }
	if q.revoked.Load() { return true }
	limit := q.limit.Load()
	return limit > 0 && q.used.Load() >= limit
}
