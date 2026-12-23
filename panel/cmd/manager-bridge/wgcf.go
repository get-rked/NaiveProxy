package main

import (
	"bufio"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"io"
	"net"
	"net/netip"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Pass the license via stdin only, never via command line or unit properties.
// wgcf logs contain account data and must not reach journald.
const wgcfScript = `set -euo pipefail
umask 077
IFS= read -r license
HOME=$(mktemp -d)
export HOME
cd "$HOME"
trap 'rm -rf -- "$HOME"' EXIT
case "$(uname -m)" in
 x86_64) arch=amd64; digest=4fb7a136aa470ece11d17949c7db07b040ec9c604742dc8680bcf1889f85d0c8 ;;
 aarch64|arm64) arch=arm64; digest=710ab2d8ac145d81a4cf0c11bdb0e05914f77ae2a45f67b87e718d84b4cb7301 ;;
 *) exit 1 ;;
esac
curl -fsSL --proto '=https' --proto-redir '=https' --connect-timeout 10 --max-time 60 --retry 1 -o wgcf "https://github.com/ViRb3/wgcf/releases/download/v2.3.1/wgcf_2.3.1_linux_$arch"
echo "$digest  wgcf" | sha256sum --check --status
chmod 700 wgcf
echo register
./wgcf register --accept-tos </dev/null >/dev/null 2>&1
if [[ -n "$license" ]]; then
 echo license
 WGCF_LICENSE_KEY="$license" ./wgcf update </dev/null >/dev/null 2>&1
 unset license
fi
echo generate
./wgcf generate </dev/null >/dev/null 2>&1
cat wgcf-profile.conf
`

type wgResult struct {
	ID              string
	Step            int
	Error           string
	Exit            *outboundExit `json:",omitempty"`
	ClientPublicKey string        `json:",omitempty"`
}

var wgJob struct {
	sync.Mutex
	state   wgResult
	running bool
}

func clientKey(secret string) string {
	raw, err := base64.StdEncoding.DecodeString(secret)
	if err != nil {
		return ""
	}
	key, err := ecdh.X25519().NewPrivateKey(raw)
	if err != nil {
		return ""
	}
	return base64.StdEncoding.EncodeToString(key.PublicKey().Bytes())
}

func parseWGCF(profile string) *outboundExit {
	fields := map[string]string{}
	for _, line := range strings.Split(profile, "\n") {
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		if _, found := fields[k]; found || k == "Reserved" || k == "PresharedKey" {
			return nil
		}
		fields[k] = strings.TrimSpace(v)
	}
	e := &outboundExit{Type: "warp", Secret: fields["PrivateKey"], PublicKey: fields["PublicKey"], Addresses: fields["Address"], Endpoint: fields["Endpoint"]}
	pub, err := base64.StdEncoding.DecodeString(e.PublicKey)
	if err != nil || len(pub) != 32 || clientKey(e.Secret) == "" || strings.ReplaceAll(fields["AllowedIPs"], " ", "") != "0.0.0.0/0,::/0" {
		return nil
	}
	host, port, err := net.SplitHostPort(e.Endpoint)
	n, pe := strconv.ParseUint(port, 10, 16)
	if err != nil || host == "" || pe != nil || n == 0 {
		return nil
	}
	ips := strings.Split(e.Addresses, ",")
	if len(ips) != 2 {
		return nil
	}
	for i, s := range ips {
		p, err := netip.ParsePrefix(strings.TrimSpace(s))
		if err != nil || !p.Addr().IsGlobalUnicast() || p.Addr().Is4() != (i == 0) {
			return nil
		}
	}
	return e
}

var licenseFormat = regexp.MustCompile(`^[a-zA-Z0-9-]{8,128}$`)

func runWGCF(license string, step func(int)) *outboundExit {
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "systemd-run", "--unit=naiveproxy-wgcf", "--collect", "--wait", "--pipe", "--quiet", "--property=DynamicUser=yes", "--property=PrivateTmp=yes", "--property=ProtectHome=yes", "--property=RuntimeMaxSec=180", "--property=LimitCORE=0", "/bin/bash", "-c", wgcfScript)
	cmd.Stdin = strings.NewReader(license + "\n")
	pipe, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return nil
	}
	scan := bufio.NewScanner(io.LimitReader(pipe, 8192))
	var profile strings.Builder
	for scan.Scan() {
		switch scan.Text() {
		case "register":
			step(1)
		case "license":
			step(2)
		case "generate":
			step(3)
		default:
			profile.WriteString(scan.Text() + "\n")
		}
	}
	if cmd.Wait() != nil || scan.Err() != nil {
		return nil
	}
	e := parseWGCF(profile.String())
	if e != nil && license != "" {
		e.Type = "warp-plus"
	}
	return e
}

func (b bridge) wireguardRequest(req request) response {
	fail := response{Error: "profile unavailable"}
	if req.Operation == "outbounds.wireguard" {
		var p struct{ Name, Revision string }
		if decodeOutbound(req.Payload, &p) != nil || p.Name == "" {
			return fail
		}
		outboundMu.Lock()
		defer outboundMu.Unlock()
		d, _, err := readOutbound(filepath.Join(filepath.Dir(b.policyFile), "outbounds.json"))
		if err != nil || d.Revision != p.Revision {
			return fail
		}
		for _, e := range d.Config.Exits {
			if e.Name == p.Name && (e.Type == "warp" || e.Type == "warp-plus" || e.Type == "wireguard") {
				return response{OK: true, Data: wgResult{Exit: &e, ClientPublicKey: clientKey(e.Secret)}}
			}
		}
		return fail
	}
	wgJob.Lock()
	defer wgJob.Unlock()
	if req.Operation == "wgcf.poll" {
		var p struct{ ID string }
		if decodeOutbound(req.Payload, &p) != nil || p.ID == "" || p.ID != wgJob.state.ID {
			return fail
		}
		return response{OK: true, Data: wgJob.state}
	}
	var p struct {
		AcceptTerms bool
		Plus bool
		License string
	}
	if req.Operation != "wgcf.start" || decodeOutbound(req.Payload, &p) != nil || !p.AcceptTerms || p.Plus != (p.License != "") || (p.Plus && !licenseFormat.MatchString(p.License)) {
		return fail
	}
	if wgJob.running {
		return response{OK: true, Data: wgResult{Error: "Регистрация уже выполняется. Дождитесь завершения."}}
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return fail
	}
	id := hex.EncodeToString(nonce[:])
	wgJob.state = wgResult{ID: id}
	wgJob.running = true
	go func() {
		e := runWGCF(p.License, func(i int) { wgJob.Lock(); wgJob.state.Step = i; wgJob.Unlock() })
		wgJob.Lock()
		defer wgJob.Unlock()
		wgJob.running = false
		if e == nil {
			wgJob.state.Error = []string{"Не удалось загрузить или проверить wgcf. Проверьте доступ к GitHub.", "Регистрация Cloudflare не завершена. Повторите позже или импортируйте профиль.", "Не удалось привязать WARP+. Проверьте лицензию и лимит устройств.", "Не удалось сформировать профиль. Используйте ручной импорт."}[wgJob.state.Step]
		} else {
			wgJob.state.Step = 4
			wgJob.state.Exit = e
			wgJob.state.ClientPublicKey = clientKey(e.Secret)
		}
		time.AfterFunc(2*time.Minute, func() {
			wgJob.Lock()
			defer wgJob.Unlock()
			if wgJob.state.ID == id {
				wgJob.state = wgResult{}
			}
		})
	}()
	return response{OK: true, Data: wgJob.state}
}
