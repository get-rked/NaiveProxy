package forwardproxy

import (
	"sync"
	"time"
)

type exitHealth struct {
	mu sync.Mutex
	failures int
	retry, average int64
}

func (h *exitHealth) record(now time.Time, ok bool, latency int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if ok {
		h.failures, h.retry = 0, 0
		if latency > 0 {
			if h.average == 0 { h.average = latency }
			h.average = (3*h.average + latency + 2)/4
		}
		return
	}
	h.failures++
	if h.failures >= 2 && h.retry <= now.Unix() {
		h.retry = now.Add(60*time.Second).Unix()
	}
}

func (h *exitHealth) read() (int64, int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.retry, h.average
}

// Never add an unconfigured fallback or bypass a block. Retain cooling
// members as a last resort if all preferred routes are unavailable.
func (t *routeTable) availableFirst(names []string, now time.Time) []string {
	var ready, deferred []string
	for i, name := range names {
		e := t.exits[name]
		if e == nil { continue }
		until, _ := e.health.read()
		if until > now.Unix() {
			if deferred == nil {
				ready = append(make([]string, 0, len(names)), names[:i]...)
			}
			deferred = append(deferred, name)
		} else if deferred != nil {
			ready = append(ready, name)
		}
	}
	if deferred == nil { return names }
	return append(ready, deferred...)
}
