package forwardproxy

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sync"
)

// Caddy provisions a new handler before draining the previous one. There
// must be exactly one control listener, counter writer and route manager
// for the managed service across both generations.
type runtimeLease struct {
	socket    string
	config    []byte
	store     *accountingStore
	refs      int
	protected map[string]bool
}

var liveStores = struct {
	sync.Mutex
	bySocket map[string]*runtimeLease
}{bySocket: make(map[string]*runtimeLease)}

func (h *Handler) acquireRuntime(socket string) error {
	shared := h.LiveUsers && socket != ""
	var signature []byte
	if shared {
		// Inbound transport switches don't affect route policy. Check the
		// actual live credentials separately as users can change via RPC.
		cfg := *h
		cfg.AuthCredentials, cfg.UOT = nil, false
		raw, err := json.Marshal(&cfg)
		if err != nil {
			return err
		}
		signature = raw
		liveStores.Lock()
		defer liveStores.Unlock()
		if old := liveStores.bySocket[socket]; old != nil {
			s := old.store
			s.authMu.RLock()
			match := reflect.DeepEqual(s.credentials, h.AuthCredentials)
			s.authMu.RUnlock()
			if !match || !bytes.Equal(signature, old.config) || !reflect.DeepEqual(h.protectedIPs, old.protected) {
				return errors.New("live policy or credentials changed; restart required")
			}
			old.refs++
			h.lease, h.accounting = old, s
			return nil
		}
	}
	s, err := openStore(h.UsageFile, !h.LiveUsers || shared)
	if err != nil {
		return fmt.Errorf("load user traffic accounting: %w", err)
	}
	h.accounting = s
	s.policyPath = h.PolicyFile
	s.reloadPolicies()
	if h.LiveUsers {
		s.credentials = h.AuthCredentials
		s.index = indexCredentials(s.credentials)
		s.sessions = make(map[*quotaTracker]struct{})
	}
	if shared {
		if h.HardenedACL {
			err = h.openRoutes()
		}
		if err == nil {
			err = s.listenControl(socket)
		}
		if err != nil {
			_ = h.Cleanup()
			h.accounting = nil
			return err
		}
		h.lease = &runtimeLease{socket: socket, config: signature, store: s, refs: 1, protected: h.protectedIPs}
		liveStores.bySocket[socket] = h.lease
	}
	s.startFlushLoop()
	return nil
}

func (h *Handler) releaseRuntime() error {
	liveStores.Lock()
	defer liveStores.Unlock()
	l := h.lease
	if h.released {
		return nil
	}
	h.released = true
	l.refs--
	if l.refs != 0 {
		return nil
	}
	delete(liveStores.bySocket, l.socket)
	err := l.store.close()
	if m := l.store.routes; m != nil {
		if t := m.current.Load(); t != nil {
			t.close()
		}
	}
	return err
}
