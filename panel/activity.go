package main

import (
	"encoding/json"
	"context"
	"sync"
	"net/http"
	"time"
)

func (s *server) editLink(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	name := r.PathValue("username")
	var result struct {
		Link string `json:"naive_link"`
	}
	if !panelUsernamePattern.MatchString(name) || (panelServices{manager: s.manager}).call(
		r.Context(), "users.edit-link", map[string]string{"username": name}, &result) != nil {
		http.NotFound(w, r)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *server) deviceDetails(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	name := r.PathValue("username")
	if !panelUsernamePattern.MatchString(name) {
		http.NotFound(w, r)
		return
	}
	var result struct {
		Devices []panelActiveDeviceDetails `json:"active_device_details"`
	}
	if (panelServices{manager: s.manager}).call(r.Context(), "users.devices", map[string]string{"username": name}, &result) != nil {
		http.NotFound(w, r)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *server) activityList(w http.ResponseWriter, r *http.Request) {
	// An authenticated tab can start with empty sessionStorage.
	if _, session, ok := s.auth.session(r); ok {
		w.Header().Set("X-CSRF-Token", session.CSRF)
	}
	w.Header().Set("Cache-Control", "no-store")
	var users []panelUser
	var err error
	if r.URL.Query().Get("initial")=="1" { users,err=s.streamUsers(r.Context()) } else {
		users,err=(panelServices{manager:s.manager}).directory(r.Context(),"users.activity")
	}
	if err != nil {
		http.Error(w, "user directory unavailable", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": users})
}

type activityDelta struct {
	Users   []panelUser `json:"users"`
	Removed []string    `json:"removed"`
	Full    bool        `json:"full"`
}

func diffActivity(prev map[string]string, rows []panelUser) (activityDelta, map[string]string) {
	next := make(map[string]string, len(rows))
	delta := activityDelta{Full: prev == nil, Users: []panelUser{}, Removed: []string{}}
	for _, row := range rows {
		data, _ := json.Marshal(row)
		next[row.Username] = string(data)
		if prev[row.Username] != next[row.Username] {
			delta.Users = append(delta.Users, row)
		}
	}
	for name := range prev {
		if _, ok := next[name]; !ok {
			delta.Removed = append(delta.Removed, name)
		}
	}
	return delta, next
}

// Keep each stream below the server write deadline. No credentials, device
// histories or connection parameters are ever placed on the event stream.
type activityCache struct {
	mu sync.Mutex
	rows []panelUser
	until time.Time
	revision uint64
	frameRevision uint64
	previous map[string]string
	full,delta []byte
}

// A single snapshot per polling interval, even with multiple open tabs.
// Explicit refreshes and post-mutation reads remain uncached.
func (s *server) streamUsers(ctx context.Context) ([]panelUser,error) {
	c := &s.activity
	c.mu.Lock()
	defer c.mu.Unlock()
	if time.Now().Before(c.until) { return c.rows,nil }
	rows,err := (panelServices{manager:s.manager}).directory(ctx,"users.activity")
	if err == nil {
		c.rows = rows
		c.revision++
		c.until = time.Now().Add(4500*time.Millisecond)
	}
	return rows,err
}

// Build the full and incremental frames once per revision. Slow readers
// never block other streams and receive a complete snapshot after a gap.
func (c *activityCache) frame(last uint64) ([]byte,uint64,error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	keepalive:=[]byte(": alive\n\n")
	if last==c.revision{return keepalive,last,nil}
	if c.frameRevision!=c.revision{
		delta,next:=diffActivity(c.previous,c.rows)
		encode:=func(v activityDelta)([]byte,error){
			buf,err:=json.Marshal(v)
			if err!=nil{return nil,err}
			return append(append([]byte("data: "),buf...), '\n','\n'),nil
		}
		full,err:=encode(activityDelta{Full:true,Users:append([]panelUser{},c.rows...),Removed:[]string{}})
		if err!=nil{return nil,last,err}
		diff:=full
		if c.frameRevision+1==c.revision && !delta.Full{
			diff=keepalive
			if len(delta.Users)+len(delta.Removed)>0{
				diff,err=encode(delta)
				if err!=nil{return nil,last,err}
			}
		}
		c.full,c.delta,c.previous,c.frameRevision=full,diff,next,c.revision
	}
	if last!=0 && last+1==c.revision{return c.delta,c.revision,nil}
	return c.full,c.revision,nil
}

var activityStreams = make(chan struct{}, 8)

func (s *server) activityEvents(w http.ResponseWriter, r *http.Request) {
	select {
	case activityStreams <- struct{}{}:
		defer func() { <-activityStreams }()
	default:
		http.Error(w, "busy", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	rc := http.NewResponseController(w)
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	done := time.NewTimer(36 * time.Second)
	defer done.Stop()
	var last uint64
	for {
		_, err := s.streamUsers(r.Context())
		if err != nil {
			return
		}
		if _, _, ok := s.auth.session(r); !ok {
			return
		}
		data,revision,err:=s.activity.frame(last)
		if err!=nil{return}
		last=revision
		if _,err=w.Write(data);err!=nil{return}
		if rc.Flush() != nil {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-done.C:
			_, _ = w.Write([]byte("event: renew\ndata: {}\n\n"))
			return
		case <-tick.C:
		}
	}
}

func (s *server) userTargets(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	name := r.URL.Query().Get("username")
	var result struct {
		Names   []string `json:"names"`
		Current string   `json:"current"`
	}
	if name != "" && !panelUsernamePattern.MatchString(name) || (panelServices{manager: s.manager}).call(
		r.Context(), "users.targets", map[string]string{"username": name}, &result) != nil {
		http.Error(w, "routes unavailable", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusOK, result)
}
