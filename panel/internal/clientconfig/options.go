package clientconfig

import (
	"encoding/json"
	"errors"
	"strings"
)

// Options are specific to sing-box. A missing object preserves legacy exports.
type Options struct {
	UserAgent string `json:"user_agent"`
	KeepAlive int    `json:"keepalive"`
	MTU       int    `json:"mtu"`
	QUIC      bool   `json:"quic"`
	BBR       bool   `json:"bbr"`
}

func (o *Options) Valid(h3 bool) bool {
	if o == nil {
		return true
	}
	if o.QUIC && !h3 || o.MTU != 0 && (o.MTU < 1280 || o.MTU > 9000) || o.KeepAlive < -1 || o.KeepAlive > 86400 || len(o.UserAgent) > 256 || strings.TrimSpace(o.UserAgent) != o.UserAgent {
		return false
	}
	for _, r := range o.UserAgent {
		if r < 32 || r > 126 {
			return false
		}
	}
	return true
}

func ParseOptions(raw string, h3 bool) (*Options, error) {
	var o Options
	d := json.NewDecoder(strings.NewReader(raw))
	d.DisallowUnknownFields()
	if !json.Valid([]byte(raw)) || strings.TrimSpace(raw) == "null" || d.Decode(&o) != nil || !o.Valid(h3) {
		return nil, errors.New("invalid sing-box options")
	}
	return &o, nil
}
