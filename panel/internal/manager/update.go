package manager

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"naiveproxy-panel/internal/release"
)

var revision = regexp.MustCompile("^[0-9a-f]{40}$")

func validRef(ref string) bool {
	return strings.HasPrefix(ref, "refs/heads/") && release.ValidBranch(strings.TrimPrefix(ref, "refs/heads/"))
}
func allowed(relation, current, target string, explicit bool) bool {
	return relation == "ahead" || explicit && current != target && (relation == "behind" || relation == "diverged")
}
func source(dir, fallback string) (string, error) {
	path := filepath.Join(dir, "update-source")
	st, err := os.Lstat(path)
	if os.IsNotExist(err) && validRef(fallback) {
		return fallback, nil
	}
	if err != nil || !st.Mode().IsRegular() || st.Mode().Perm() != 0644 || st.Size() > 212 || st.Sys().(*syscall.Stat_t).Uid != 0 {
		return "", errors.New("unsafe update source")
	}
	raw, err := os.ReadFile(path)
	ref := strings.TrimSuffix(string(raw), "\n")
	if err != nil || !validRef(ref) {
		return "", invalid
	}
	return ref, nil
}
func latest(ref string) (string, error) {
	if !validRef(ref) {
		return "", invalid
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	raw, err := exec.CommandContext(ctx, "git", "ls-remote", "--exit-code", "--refs", "https://github.com/get-rked/NaiveProxy.git", ref).Output()
	sha, actual, ok := strings.Cut(strings.TrimSuffix(string(raw), "\n"), "\t")
	if err != nil || !ok || actual != ref || !revision.MatchString(sha) {
		return "", errors.New("не удалось определить коммит ветки")
	}
	return sha, nil
}

type install struct{ Commit, Branch string }

func installed(dir string) (install, error) {
	var v install
	path := filepath.Join(dir, "release.json")
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() || st.Size() > 4096 || st.Mode().Perm()&0022 != 0 || st.Sys().(*syscall.Stat_t).Uid != 0 {
		return v, invalid
	}
	raw, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(raw, &v) != nil || !revision.MatchString(v.Commit) || !validRef(v.Branch) {
		return v, errors.New("версия установки неизвестна")
	}
	return v, nil
}
func checkTarget(requested, head, selected, ref string) error {
	if !revision.MatchString(requested) || requested != head || selected != ref || !validRef(ref) {
		return errors.New("источник или коммит обновления изменился")
	}
	return nil
}
func update(a []string) error {
	// This local-only entry is not registered as a bridge RPC. systemd-run
	// invokes the installed manager, which rechecks the exact ref and SHA.
	if os.Geteuid() != 0 || len(a) != 5 && len(a) != 7 {
		return invalid
	}
	dir, defaultRef, self, mode, flag := a[0], a[1], a[2], a[3], a[4]
	if flag != "0" && flag != "1" {
		return invalid
	}
	ref, err := source(dir, defaultRef)
	if err != nil {
		return err
	}
	v, err := installed(dir)
	if err != nil {
		return err
	}
	head, err := latest(ref)
	if err != nil {
		return err
	}
	if mode == "verify" {
		if len(a) != 7 {
			return invalid
		}
		if err = checkTarget(a[5], head, ref, a[6]); err != nil {
			return err
		}
	} else if mode != "--yes" && mode != "--check" {
		return invalid
	}
	fmt.Printf("Источник: %s\nУстановленная ветка: %s\nУстановлено: %s\nДоступно: %s\n", strings.TrimPrefix(ref, "refs/heads/"), strings.TrimPrefix(v.Branch, "refs/heads/"), v.Commit, head)
	if head == v.Commit {
		if mode == "verify" {
			return invalid
		}
		fmt.Println("Установлена актуальная версия.")
		return nil
	}
	var cmp struct{ Status string }
	if err = release.GitHubJSON(context.Background(), "compare/"+v.Commit+"..."+head, &cmp); err != nil {
		return err
	}
	if !allowed(cmp.Status, v.Branch, ref, flag == "1") {
		if allowed(cmp.Status, v.Branch, ref, true) {
			msg := "Для перехода на другую ветку используйте update --yes --allow-branch-switch"
			if mode == "--check" {
				fmt.Println(msg)
				return nil
			}
			return errors.New(msg)
		}
		return errors.New("понижение версии в пределах одной ветки запрещено")
	}
	if mode == "--check" {
		fmt.Println("Доступно обновление. Для установки: naiveproxy-manager update --yes")
		return nil
	}
	if mode == "verify" {
		return nil
	}
	cmd := exec.Command("systemd-run", "--unit=naiveproxy-stable-update", "--collect", "--wait", "--pipe", "--property=Type=exec", "--property=RuntimeMaxSec=3600", "--property=TimeoutStopSec=120", self, "--internal-update-stable", head, ref, flag)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}
func download(a []string) error {
	if len(a) != 5 || os.Geteuid() != 0 || !revision.MatchString(a[0]) || !validRef(a[1]) {
		return invalid
	}
	sha, ref, path, dir, schema := a[0], a[1], a[2], a[3], a[4]
	v, err := installed(dir)
	if err != nil {
		return err
	}
	client := http.Client{Timeout: 60 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Get("https://raw.githubusercontent.com/get-rked/NaiveProxy/" + sha + "/naiveproxy-manager.sh")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return errors.New("installer download failed")
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, (4<<20)+1))
	if err != nil || len(raw) > 4<<20 || !strings.HasPrefix(string(raw), "#!/usr/bin/env bash\n") {
		return invalid
	}
	if _, err = os.Lstat(filepath.Join(dir, "update-source")); !os.IsNotExist(err) || ref != v.Branch {
		if !strings.Contains(string(raw), "\nreadonly UPDATE_SOURCE_SCHEMA="+schema+"\n") {
			return errors.New("версия не поддерживает выбор источника")
		}
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0700)
	if err != nil {
		return err
	}
	if _, err = file.Write(raw); err != nil {
		file.Close()
		return err
	}
	if err = file.Close(); err != nil {
		return err
	}
	return exec.Command("bash", "-n", path).Run()
}

// PanelUpdateRef resolves only the locally selected root-owned channel.
// The independent updater verifies the remote head and ancestry again.
func PanelUpdateRef(dir, current, requested string) (string,error) {
 installedRelease,err:=installed(dir)
 if err!=nil || installedRelease.Commit!=current || !revision.MatchString(requested) || current==requested{return "",invalid}
 ref,err:=source(dir,installedRelease.Branch)
 if err!=nil || ref!=installedRelease.Branch{return "",invalid}
 return ref,nil
}
