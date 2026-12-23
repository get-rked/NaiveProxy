package main

import (
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"
)

const warpDir = "/var/lib/cloudflare-warp"
const warpAddr = "127.0.0.1:40000"

type warpCredentials struct{ Team, ClientID, Secret string }
type warpProgress struct {
	ID      int64
	Step    int
	Running bool
	Error   string
}

var warpJob struct {
	sync.Mutex
	state warpProgress
}
var teamPattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
var tokenPattern = regexp.MustCompile(`^[!-~]{1,512}$`)

func (v warpCredentials) valid() bool {
	return teamPattern.MatchString(v.Team) && tokenPattern.MatchString(v.ClientID) && strings.HasSuffix(v.ClientID, ".access") && tokenPattern.MatchString(v.Secret)
}

func (v warpCredentials) config() string {
	var s strings.Builder
	s.WriteString("<dict>\n")
	for _, entry := range [][2]string{{"organization", v.Team}, {"auth_client_id", v.ClientID}, {"auth_client_secret", v.Secret}, {"service_mode", "proxy"}} {
		fmt.Fprintf(&s, "<key>%s</key><string>", entry[0])
		xml.EscapeText(&s, []byte(entry[1]))
		s.WriteString("</string>\n")
	}
	return s.String() + "<key>proxy_port</key><integer>40000</integer>\n<key>auto_connect</key><integer>1</integer>\n<key>onboarding</key><false/>\n</dict>\n"
}

// Publish only a complete root-private file. Link never replaces an existing MDM policy.
func writeWarpConfig(dir, data string) error {
	f, err := os.CreateTemp(dir, ".np-mdm-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(data)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Link(f.Name(), filepath.Join(dir, "mdm.xml"))
}

func warpReady(c net.Conn) bool {
	defer c.Close()
	c.SetDeadline(time.Now().Add(time.Second))
	if _, err := c.Write([]byte{5, 1, 0}); err != nil {
		return false
	}
	var reply [2]byte
	_, err := io.ReadFull(c, reply[:])
	return err == nil && reply == [2]byte{5, 0}
}

func provisionWarp(v warpCredentials, step func(int)) string {
	info, err := os.Lstat(warpDir)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0022 != 0 || info.Sys().(*syscall.Stat_t).Uid != 0 {
		return "Проверьте права /var/lib/cloudflare-warp и обновите службу менеджера."
	}
	if _, err := os.Lstat(warpDir + "/mdm.xml"); !os.IsNotExist(err) {
		return "mdm.xml уже существует или недоступен. Проверьте конфигурацию и выберите готовый клиент."
	}
	l, err := net.Listen("tcp4", warpAddr)
	if err != nil {
		return "Порт 40000 занят. Проверьте работающий клиент."
	}
	l.Close()
	if problem := ensureWarpClient(warpServiceExists, installWarpClient, step); problem != "" {
		return problem
	}
	if current, e := os.Lstat(warpDir); e != nil || !os.SameFile(info, current) || current.Mode().Perm()&0022 != 0 || current.Sys().(*syscall.Stat_t).Uid != 0 {
		return "Каталог WARP изменился. Проверьте права и перезапустите менеджер."
	}
	step(2)
	if writeWarpConfig(warpDir, v.config()) != nil {
		return "Не удалось создать mdm.xml. Проверьте права и перезапустите службу менеджера после установки клиента."
	}
	step(3)
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	if exec.CommandContext(ctx, "systemctl", "restart", "warp-svc.service").Run() != nil {
		return "mdm.xml создан. Проверьте журнал warp-svc и перезапустите службу."
	}
	step(4)
	until := time.Now().Add(90 * time.Second)
	for time.Now().Before(until) {
		if c, e := net.DialTimeout("tcp4", warpAddr, time.Second); e == nil && warpReady(c) {
			step(5)
			return ""
		}
		time.Sleep(time.Second)
	}
	return "mdm.xml создан, но SOCKS5 не ответил. Проверьте Service Auth, профиль MASQUE, UDP и журнал warp-svc. После исправления выберите готовый клиент."
}

func (b bridge) warpSetup(req request) response {
	warpJob.Lock()
	defer warpJob.Unlock()
	if req.Operation == "warp.progress" || warpJob.state.Running {
		return response{OK: true, Data: warpJob.state}
	}
	var v warpCredentials
	if decodeOutbound(req.Payload, &v) != nil || !v.valid() {
		return response{Error: "invalid Zero Trust settings"}
	}
	warpJob.state = warpProgress{ID: time.Now().UnixMilli(), Running: true}
	go func() {
		problem := provisionWarp(v, func(i int) { warpJob.Lock(); warpJob.state.Step = i; warpJob.Unlock() })
		status := "ok"
		if problem != "" {
			status = "error"
		}
		b.appendAudit("panel", "warp.setup", "", status)
		warpJob.Lock()
		defer warpJob.Unlock()
		warpJob.state.Running = false
		warpJob.state.Error = problem
	}()
	return response{OK: true, Data: warpJob.state}
}
