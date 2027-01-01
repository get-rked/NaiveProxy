package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

type outboundExit struct {
	Transport string `json:"Transport,omitempty"`
	AllowedIPs                                                   string `json:"AllowedIPs,omitempty"`
	MTU                                                          int    `json:"MTU,omitempty"`
	PersistentKeepalive                                          *int   `json:"PersistentKeepalive,omitempty"`
	DisablePadding bool `json:"DisablePadding,omitempty"`
	UOT                                                          uint8  `json:"UOT,omitempty"`
	TFO                                                          bool   `json:"TFO,omitempty"`
	Name, Type, Endpoint, Username, Secret, PublicKey, Addresses string
	Disabled                                                     bool
}
type outboundConfig struct {
 ProbeSeconds int `json:"ProbeSeconds,omitempty"`
	SourceIPv4 string `json:"SourceIPv4,omitempty"`
	SourceIPv6 string `json:"SourceIPv6,omitempty"`
	Default    string
	Exits      []outboundExit
	Rules      []struct {
		Match, Target string
  Set string `json:"Set,omitempty"`
  Window string `json:"Window,omitempty"`
		Disabled      bool   `json:"Disabled,omitempty"`
		Comment       string `json:"Comment,omitempty"`
	}
	Groups []struct {
		Name, Mode string
		Members    []string
	}
	Users map[string]string
}
type outboundDraft struct {
	Revision string
	Config   outboundConfig
}

var outboundMu sync.Mutex
var badOutbound = errors.New("invalid or stale outbound settings")

func decodeOutbound(raw []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(v) != nil || d.Decode(new(any)) != io.EOF {
		return badOutbound
	}
	return nil
}
func readOutbound(path string) (outboundDraft, []byte, error) {
	var d outboundDraft
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		b = []byte(`{"Default":"direct","Exits":[],"Rules":[],"Groups":[],"Users":{}}`)
	} else if err != nil {
		return d, nil, err
	}
	if err = decodeOutbound(b, &d.Config); err != nil {
		return d, nil, err
	}
	for i, e := range d.Config.Exits {
		if e.Type == "warp-zero-trust" {
			d.Config.Exits[i] = outboundExit{Name: e.Name, Type: "retired", Disabled: true}
		}
	}
	digest := sha256.Sum256(b)
	d.Revision = hex.EncodeToString(digest[:])
	return d, b, nil
}
func (d outboundDraft) redact() outboundDraft {
	d.Config.Exits = append([]outboundExit{}, d.Config.Exits...)
	for i := range d.Config.Exits {
		d.Config.Exits[i].Secret = ""
	}
	return d
}
func (d *outboundDraft) merge(prev outboundDraft) error {
	if d.Revision != prev.Revision || d.Config.Exits == nil || d.Config.Rules == nil || d.Config.Groups == nil || d.Config.Users == nil {
		return badOutbound
	}
	for i, e := range d.Config.Exits {
		if e.Transport != "" && (e.Type != "naive" || (e.Transport != "h2" && e.Transport != "h3" && e.Transport != "auto")) {
			return badOutbound
		}
		if (e.UOT != 0 && e.UOT != 2) || (e.Type != "naive" && (e.UOT != 0 || e.TFO || e.DisablePadding)) {
			return badOutbound
		}
		if e.Secret != "" {
			continue
		}
		for _, o := range prev.Config.Exits {
			// Never forward an existing password or key to a changed peer.
			if e.Name == o.Name && e.Type == o.Type && e.Endpoint == o.Endpoint && e.Username == o.Username && e.PublicKey == o.PublicKey {
				d.Config.Exits[i].Secret = o.Secret
				break
			}
		}
	}
	return nil
}
func outboundRPC(op, name string, raw json.RawMessage, dst any) bool {
	c, err := net.DialTimeout("unix", "/run/naiveproxy-live/users.sock", time.Second)
	if err != nil {
		return false
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(2 * time.Second))
	if json.NewEncoder(c).Encode(map[string]any{"Operation": "outbounds." + op, "Username": name, "Config": raw}) != nil {
		return false
	}
	return json.NewDecoder(io.LimitReader(c, 128<<10)).Decode(dst) == nil
}
func outboundWrite(path string, data []byte, gid int) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".outbound-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if _, err = f.Write(data); err != nil {
		return err
	}
	if err = f.Chown(os.Geteuid(), gid); err != nil {
		return err
	}
	if err = f.Chmod(0640); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// Open every panel-controlled component without following symlinks.
func (b bridge) copyCountry(dir string, gid int) error {
	root, err := os.Open(filepath.Dir(b.subscriptionFile))
	if err != nil {
		return err
	}
	defer root.Close()
	for i, part := range []string{"auth", "geo-cache", "Country-without-asn.mmdb"} {
		flags := syscall.O_NOFOLLOW | syscall.O_RDONLY | syscall.O_CLOEXEC | syscall.O_NONBLOCK
		if i < 2 {
			flags |= syscall.O_DIRECTORY
		}
		fd, err := syscall.Openat(int(root.Fd()), part, flags, 0)
		if err != nil {
			return err
		}
		root = os.NewFile(uintptr(fd), part)
		defer root.Close()
	}
	st, err := root.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() > 64<<20 {
		return badOutbound
	}
	data, err := io.ReadAll(io.LimitReader(root, 64<<20))
	if err != nil {
		return err
	}
	return outboundWrite(filepath.Join(dir, "outbound-country.next"), data, gid)
}

func (b bridge) outbounds(req request) response {
	return b.serveOutbounds(req, outboundRPC)
}
func (b bridge) serveOutbounds(req request, rpc func(string, string, json.RawMessage, any) bool) response {
	outboundMu.Lock()
	defer outboundMu.Unlock()
	fail := response{Error: "outbound configuration unavailable, stale or invalid"}
	if req.Operation == "outbounds.explain" {
		var result struct{ Target string; Rule int; Personal bool }
		if len(req.Payload)>2048 || !rpc("explain", "", req.Payload, &result) || result.Target=="" { return fail }
		return response{OK:true, Data:result}
	}
	if req.Operation == "outbounds.check" {
		var v struct{ Name string }
		var ok bool
		if decodeOutbound(req.Payload, &v) != nil || v.Name == "" || !rpc("check", v.Name, nil, &ok) || !ok {
			return fail
		}
		return response{OK: true, Data: true}
	}
	if req.Operation == "outbounds.status" {
		var status map[string]json.RawMessage
		if !rpc("status", "", nil, &status) {
			return fail
		}
		return response{OK: true, Data: status}
	}
	dir := filepath.Dir(b.policyFile)
	path := filepath.Join(dir, "outbounds.json")
	if req.Operation == "outbounds.update" {
		unlock, err := acquireManagerLock(b.lockFile)
		if err != nil {
			return response{Error: "outbounds.busy"}
		}
		defer unlock()
	}
	prev, original, err := readOutbound(path)
	if err != nil {
		return fail
	}
	if req.Operation == "outbounds.password" {
		var q struct{ Name, Revision, Type, Endpoint, Username string }
		if decodeOutbound(req.Payload, &q) != nil || q.Name == "" || q.Revision != prev.Revision {
			return fail
		}
		for _, e := range prev.Config.Exits {
			if e.Name == q.Name && e.Type == q.Type && e.Endpoint == q.Endpoint && e.Username == q.Username &&
				(e.Type == "naive" || e.Type == "https" || e.Type == "socks5") {
				return response{OK: true, Data: map[string]string{"Secret": e.Secret}}
			}
		}
		return fail
	}
	if req.Operation == "outbounds.get" {
		snap, err := b.readSnapshot()
		if err != nil {
			return fail
		}
		return response{OK: true, Data: map[string]any{"draft": prev.redact(), "users": snap.Usernames, "sources": availableSources()}}
	}
	if req.Operation != "outbounds.update" {
		return fail
	}
	var d outboundDraft
	if decodeOutbound(req.Payload, &d) != nil {
		return fail
	}
	if d.Revision != prev.Revision {
		return response{Error: "outbounds.stale"}
	}
	if d.merge(prev) != nil {
		return fail
	}
	snap, err := b.readSnapshot()
	if err != nil {
		return fail
	}
	users := map[string]bool{}
	for _, u := range snap.Usernames {
		users[u] = true
	}
	for u := range d.Config.Users {
		if !users[u] {
			return response{Error: "outbounds.stale"}
		}
	}
	st, err := os.Stat(b.policyFile)
	if err != nil {
		return fail
	}
	gid := int(st.Sys().(*syscall.Stat_t).Gid)
	geo := filepath.Join(dir, "outbound-country.mmdb")
	candidate := filepath.Join(dir, "outbound-country.next")
	useGeo := false
	for _, r := range d.Config.Rules {
		if !r.Disabled && strings.HasPrefix(r.Match, "geo:") {
			useGeo = true
			defer os.Remove(candidate)
			if b.copyCountry(dir, gid) != nil {
				return response{Error: "outbounds.geo"}
			}
			break
		}
	}
	raw, err := json.Marshal(d.Config)
	var ok bool
	if err != nil || len(raw) > 96<<10 {
		return fail
	}
	if !rpc("validate", "", raw, &ok) {
		return response{Error: "outbounds.offline"}
	}
	if !ok {
		return response{Error: "outbounds.invalid"}
	}
	committed := false
	changed := false
	defer func() {
		if changed && !committed {
			rpc("reload", "", nil, &ok)
		}
	}()
	if useGeo {
		// Preserve the last known good database until Caddy accepts both files.
		saved := geo + ".previous"
		if err := os.Remove(saved); err != nil && !os.IsNotExist(err) {
			return fail
		}
		err := os.Link(geo, saved)
		if err != nil && !os.IsNotExist(err) {
			return fail
		}
		hadOld := err == nil
		if os.Rename(candidate, geo) != nil {
			return fail
		}
		defer func() {
			if committed {
				os.Remove(saved)
			} else if hadOld {
				os.Rename(saved, geo)
			} else {
				os.Remove(geo)
			}
		}()
	}
	if outboundWrite(path, raw, gid) != nil {
		return fail
	}
	changed = true
	if !rpc("reload", "", nil, &ok) || !ok {
		_ = outboundWrite(path, original, gid)
		return fail
	}
	committed = true
	next, _, err := readOutbound(path)
	if err != nil {
		return fail
	}
	return response{OK: true, Data: next.redact()}
}
