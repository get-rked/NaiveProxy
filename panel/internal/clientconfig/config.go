// Package clientconfig owns all client credentials, share links and outbound
// definitions for the installer, CLI exports and live subscriptions.
package clientconfig

import (
	"naiveproxy-panel/internal/accounts"

	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/skip2/go-qrcode"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

type Profile struct {
	Server             string
	Port               int
	Username, Password string
	UOT                bool
	TFO                *bool
	Options            *Options
}

func (p Profile) Outbound(tag string, quic bool) map[string]any {
	out := map[string]any{
		"type": "naive", "tag": tag, "server": p.Server, "server_port": p.Port,
		"username": p.Username, "password": p.Password, "insecure_concurrency": 0,
		"extra_headers": map[string]string{"User-Agent": "sing-box"},
		"quic":          quic, "tls": map[string]any{"enabled": true, "server_name": p.Server},
	}
	if p.UOT {
		out["udp_over_tcp"] = map[string]any{"enabled": true, "version": 2}
	}
	if !quic && (p.TFO == nil || *p.TFO) {
		out["tcp_fast_open"] = true
	}
	if o := p.Options; o != nil {
		if o.UserAgent == "" {
			delete(out, "extra_headers")
		} else {
			out["extra_headers"] = map[string]string{"User-Agent": o.UserAgent}
		}
		if !quic && o.KeepAlive >= 0 {
			if o.KeepAlive == 0 {
				out["disable_tcp_keep_alive"] = true
			} else {
				out["tcp_keep_alive"] = fmt.Sprintf("%ds", o.KeepAlive)
			}
		}
	}
	if quic && (p.Options == nil || p.Options.BBR) {
		out["quic_congestion_control"] = "bbr"
	}
	return out
}

func escape(s string) string { return strings.ReplaceAll(url.QueryEscape(s), "+", "%20") }

func (p Profile) links() (string, string) {
	addr := fmt.Sprintf("%s:%d", p.Server, p.Port)
	label := escape(p.Username)
	encoded := base64.StdEncoding.EncodeToString([]byte(p.Username + ":" + p.Password + "@" + addr))
	params := "?padding=1"
	if p.UOT {
		params += "&uot=2"
	}
	if p.TFO == nil || *p.TFO {
		params += "&tfo=1"
	}
	return "naive+https://" + label + ":" + escape(p.Password) + "@" + addr + params + "#" + label,
		"http2://" + encoded + params + "#" + label
}

func write(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	if _, err = f.Write(data); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// RenderLegacy leaves report generation to installers predating --local clients.
func RenderLegacy(planPath, usersPath, dir string) error {
	return render(planPath, usersPath, dir, false)
}

func Render(planPath, usersPath, dir string) error {
	return render(planPath, usersPath, dir, true)
}

func render(planPath, usersPath, dir string, report bool) error {
	return renderFrom(planPath, usersPath, dir, report, exportCache{})
}

func renderFrom(planPath, usersPath, dir string, report bool, cache exportCache) error {
	var plan struct {
		Server struct {
			Domain  string
			Port    int `json:"listen_port"`
			HTTP3   bool
			UOT     bool
			TFO     *bool
			Options *Options `json:"client"`
		}
		Upstream struct {
			Release string `json:"recommended_client_release"`
		} `json:"upstream_versions"`
		PAC struct {
			Enabled bool
			Path    string
		}
	}
	raw, err := os.ReadFile(planPath)
	if err != nil {
		return err
	}
	if err = json.Unmarshal(raw, &plan); err != nil {
		return err
	}
	server := plan.Server
	if !server.Options.Valid(server.HTTP3) || server.Domain == "" || server.Port < 1 || server.Port > 65535 {
		return errors.New("invalid endpoint")
	}
	host := server.Domain
	if server.Port != 443 {
		host += fmt.Sprintf(":%d", server.Port)
	}
	users, err := accounts.Read(usersPath)
	if err != nil {
		return err
	}
	summary := []string{"NaiveProxy Server Manager", fmt.Sprintf("Server: %s:%d", server.Domain, server.Port),
		"Recommended native client: " + plan.Upstream.Release, "Keep this file private.", ""}
	// Bump this version when native or sing-box output semantics change.
	settings, err := json.Marshal(server)
	if err != nil {
		return err
	}
	generator := fmt.Sprintf("v1-%x", sha256.Sum256(settings))
	compatible := cache.compatible(generator)
	index := 0
	for _, record := range users {
		u, pw := record[0], record[1]
		index++
		p := Profile{Server: server.Domain, Port: server.Port, Username: u, Password: pw, UOT: server.UOT, TFO: server.TFO, Options: server.Options}
		naive, shadow := p.links()
		base := fmt.Sprintf("%03d-%s", index, u)
		sameUser := false
		for kind, link := range map[string]string{"naive": naive, "shadowrocket": shadow} {
			prefix := filepath.Join(dir, kind+"-"+base)
			uri := []byte(link + "\n")
			old := cache.prefix(kind, u)
			if cache.link(old+".uri", prefix+".uri", uri) {
				if kind == "naive" {
					sameUser = true
				}
				if cache.link(old+".png", prefix+".png", nil) {
					continue
				}
			} else if err = write(prefix+".uri", uri); err != nil {
				return err
			}
			png, e := qrcode.Encode(link, qrcode.Medium, -6)
			if e != nil {
				return e
			}
			if err = write(prefix+".png", png); err != nil {
				return err
			}
		}
		proxy := escape(u) + ":" + escape(pw) + "@" + host
		summary = append(summary, fmt.Sprintf("[%03d] %s", index, u), "Password: "+pw, "HTTPS/H2: https://"+proxy,
			"Naive share: "+naive, "Shadowrocket: "+shadow, "Naive QR: naive-"+base+".png", "Shadowrocket QR: shadowrocket-"+base+".png")
		for _, quic := range []bool{false, true} {
			version := "h2"
			if quic {
				if !server.HTTP3 {
					continue
				}
				version = "h3"
				summary = append(summary, "QUIC/H3: quic://"+proxy)
			}
			for _, kind := range []string{"native", "sing-box"} {
				suffix := "-" + version + ".json"
				target := filepath.Join(dir, kind+"-"+base+suffix)
				if compatible && sameUser && cache.link(cache.prefix(kind, u)+suffix, target, nil) {
					continue
				}
				var profile any
				if kind == "native" {
					profile = p.Native(quic)
				} else {
					profile = map[string]any{"outbounds": []any{p.Outbound("naive-"+version, quic)}}
				}
				data, e := json.MarshalIndent(profile, "", "  ")
				if e != nil {
					return e
				}
				data = append(data, '\n')
				if cache.link(cache.prefix(kind, u)+suffix, target, data) {
					continue
				}
				if err = write(target, data); err != nil {
					return err
				}
			}
		}
		summary = append(summary, "")
	}
	if plan.PAC.Enabled {
		summary = append(summary, "PAC: https://"+host+plan.PAC.Path, "")
	}
	if index == 0 {
		summary = append(summary, "No client accounts are configured.", "Authentication is closed until the first user is added.")
	}
	if err = write(filepath.Join(dir, "clients.txt"), []byte(strings.Join(summary, "\n"))); err != nil {
		return err
	}
	if !report {
		return nil
	}
	return finishExport(raw, dir, index, generator, cache.verified)
}
