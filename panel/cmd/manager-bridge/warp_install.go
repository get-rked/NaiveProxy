package main

import (
	"context"
	"os/exec"
	"strings"
	"time"
)

// Run only this fixed installer outside the bridge's network and filesystem sandbox.
// No enrollment data, user arguments or environment are passed to the unit.
const warpInstaller = `set -euo pipefail
install_client() {
  source /etc/os-release
  case "$ID:$VERSION_CODENAME" in
    ubuntu:jammy|ubuntu:noble) ;;
    *) exit 20 ;;
  esac
  case "$(dpkg --print-architecture)" in amd64|arm64) ;; *) exit 20 ;; esac
  for package in cloudflare-warp cloudflare-mesh; do
    if dpkg-query -W -f='${db:Status-Status}' "$package" 2>/dev/null | grep -qx installed; then
      exit 21
    fi
  done
  export DEBIAN_FRONTEND=noninteractive NEEDRESTART_MODE=l
  apt=(apt-get -o DPkg::Lock::Timeout=60 -o Acquire::Retries=2)
  if ! command -v gpg >/dev/null; then
    "${apt[@]}" update
    "${apt[@]}" install -y --no-install-recommends --no-remove gpg
  fi
  tmp=$(mktemp -d)
  trap 'rm -rf -- "$tmp"' EXIT
  cd "$tmp"
  chmod 0755 .
  curl -fsS --proto '=https' --connect-timeout 10 --max-time 45 --retry 2 https://pkg.cloudflareclient.com/pubkey.gpg |
    gpg --batch --dearmor -o key.gpg
  echo "deb [signed-by=$tmp/key.gpg] https://pkg.cloudflareclient.com/ $VERSION_CODENAME main" >cloudflare.list
  chmod 0644 key.gpg cloudflare.list
  mkdir lists
  cf=("${apt[@]}" -o Dir::Etc::sourcelist="$tmp/cloudflare.list" -o Dir::Etc::sourceparts=- -o Dir::State::lists="$tmp/lists" -o APT::Update::Error-Mode=any)
  "${cf[@]}" update
  "${cf[@]}" download cloudflare-mesh
  "${apt[@]}" install -y --no-install-recommends --no-remove ./cloudflare-mesh_*.deb
  systemctl daemon-reload
  systemctl enable warp-svc.service
}
install_client </dev/null
`

func installWarpClient() error {
	ctx, cancel := context.WithTimeout(context.Background(), 11*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "systemd-run", "--unit=naiveproxy-warp-install", "--collect", "--wait", "--pipe", "--quiet", "--property=RuntimeMaxSec=600", "--property=PrivateTmp=yes", "/usr/bin/systemd-cat", "--identifier=naiveproxy-warp-install", "/bin/bash", "-s")
	cmd.Stdin = strings.NewReader(warpInstaller)
	return cmd.Run()
}

func warpServiceExists() bool {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, "systemctl", "cat", "warp-svc.service").Run() == nil
}

func ensureWarpClient(exists func() bool, install func() error, step func(int)) string {
	if exists() {
		return ""
	}
	step(1)
	if err := install(); err != nil {
		if e, ok := err.(*exec.ExitError); ok {
			switch e.ExitCode() {
			case 20:
				return "Установка поддерживается на Ubuntu 22.04 и 24.04, amd64 и arm64."
			case 21:
				return "Пакет Cloudflare уже установлен, но служба warp-svc недоступна. Проверьте systemctl status warp-svc."
			}
		}
		return "Не удалось установить Cloudflare One Client. Проверьте доступ к pkg.cloudflareclient.com, блокировки APT и журнал naiveproxy-warp-install.service."
	}
	if !exists() {
		return "После установки не найдена служба warp-svc. Проверьте пакет cloudflare-mesh."
	}
	return ""
}
