#!/usr/bin/env bash
set -Eeuo pipefail
umask 077

REPO_URL="${NAIVEPROXY_REPO_URL:-https://github.com/get-rked/NaiveProxy.git}"
BRANCH="${NAIVEPROXY_BRANCH:-rewrite/bash-wizard-panel}"
INSTALL_ROOT=/opt/NaiveProxy
LEGACY_INSTALL_ROOT=/opt/naiveproxy
DATA_DIR="$INSTALL_ROOT/data"
BIN_DIR="$INSTALL_ROOT/bin"
WEB_DIR="$INSTALL_ROOT/web"
CONFIG_DIR=/etc/naiveproxy
GO_VERSION="${NAIVEPROXY_GO_VERSION:-1.26.11}"
NODE_MAJOR=22
SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd -P)"
BUILD_DIR=""
TRANSACTION_DIR=""
TRANSACTION_SCRIPT=""

log(){ printf '\n[NaiveProxy] %s\n' "$*"; }
die(){ printf '[ОШИБКА] %s\n' "$*" >&2; exit 1; }
run(){ local label=$1; shift; log "$label"; "$@"; }

cleanup(){
  local status=$?
  if [[ $status -ne 0 && -n "$TRANSACTION_DIR" && -d "$TRANSACTION_DIR" && -n "$TRANSACTION_SCRIPT" && -f "$TRANSACTION_SCRIPT" ]]; then
    log "Сбой установки — возвращаю предыдущее состояние"
    bash "$TRANSACTION_SCRIPT" rollback "$TRANSACTION_DIR" || true
  fi
  [[ -z "$BUILD_DIR" ]] || rm -rf -- "$BUILD_DIR"
  exit "$status"
}
trap cleanup EXIT

[[ $EUID -eq 0 ]] || die "Запустите командой: sudo get-naiveproxy"
[[ -r /etc/os-release ]] || die "Не удалось определить ОС"
# shellcheck disable=SC1091
. /etc/os-release
[[ "$ID" == ubuntu || "$ID" == debian ]] || die "Поддерживаются Ubuntu и Debian"
command -v systemctl >/dev/null || die "Нужен systemd"
[[ -d /run/systemd/system ]] || die "systemd не запущен"
if [[ -d "$LEGACY_INSTALL_ROOT" && ! -L "$LEGACY_INSTALL_ROOT" && ! -e "$INSTALL_ROOT" ]]; then
  mv "$LEGACY_INSTALL_ROOT" "$INSTALL_ROOT"
  ln -s "$INSTALL_ROOT" "$LEGACY_INSTALL_ROOT"
elif [[ -d "$LEGACY_INSTALL_ROOT" && ! -L "$LEGACY_INSTALL_ROOT" && -d "$INSTALL_ROOT" ]]; then
  die "Обнаружены два реальных каталога установки: /opt/naiveproxy и /opt/NaiveProxy. Объедините их перед обновлением."
fi
install -d -o root -g root -m 0755 "$INSTALL_ROOT"
install -d -o root -g root -m 0755 "$INSTALL_ROOT/cache/go-build" "$INSTALL_ROOT/cache/go-mod" "$INSTALL_ROOT/cache/npm" "$INSTALL_ROOT/cache/caddy" "$INSTALL_ROOT/toolchain/go"
export GOCACHE="$INSTALL_ROOT/cache/go-build" GOMODCACHE="$INSTALL_ROOT/cache/go-mod" GOPATH="$INSTALL_ROOT/toolchain/go" npm_config_cache="$INSTALL_ROOT/cache/npm"

if [[ -t 0 ]]; then
  printf '\nNaiveProxy — установка / обновление\n'
  printf 'Домен подключения и панель будут использовать одну DNS-запись.\n'
  printf 'Второй домен используется только для probe-заглушки.\n\n'
fi

DOMAIN_HOSTNAME="${NAIVEPROXY_DOMAIN:-}"
PROBE_DOMAIN="${NAIVEPROXY_PROBE_DOMAIN:-}"
EXPECTED_SERVER_IPS="${NAIVEPROXY_SERVER_IPS:-}"
PANEL_BASE_PATH="${NAIVEPROXY_PANEL_BASE_PATH:-}"

export DEBIAN_FRONTEND=noninteractive
if [[ "${NAIVEPROXY_TEST_SKIP_APT_UPDATE:-0}" == 1 ]]; then
  [[ "${NAIVEPROXY_TEST_FAIL_AFTER_DEPLOY:-0}" == 1 ]] || die "Пропуск apt-get update разрешён только в тесте аварийного отката"
  log "CI: повторное использование актуальных индексов пакетов"
else
  run "Установка bootstrap-зависимостей" apt-get update -y
fi
run "Установка curl, OpenSSL и Git" apt-get install -y ca-certificates curl openssl git python3

if [[ -f "$DATA_DIR/manager.db" ]] && command -v python3 >/dev/null 2>&1; then
  saved="$(python3 - "$DATA_DIR/manager.db" <<'PY'
import sqlite3,sys
try:
  with sqlite3.connect(f"file:{sys.argv[1]}?mode=ro",uri=True,timeout=3) as db:
    row=db.execute("SELECT hostname,probe_domain FROM domain_profiles ORDER BY created_at LIMIT 1").fetchone()
  if row: print((row[0] or "")+"\n"+(row[1] or ""))
except Exception: pass
PY
)" || saved=""
  mapfile -t old <<<"$saved"
  [[ -n "$DOMAIN_HOSTNAME" || -z "${old[0]:-}" ]] && DOMAIN_HOSTNAME="${DOMAIN_HOSTNAME:-${old[0]:-}}"
  [[ -n "$PROBE_DOMAIN" || -z "${old[1]:-}" ]] && PROBE_DOMAIN="${PROBE_DOMAIN:-${old[1]:-}}"
fi
if [[ -z "$PANEL_BASE_PATH" && -f "$CONFIG_DIR/manager.env" ]]; then
  PANEL_BASE_PATH="$(sed -n 's/^NAIVEPROXY_PANEL_BASE_PATH=//p' "$CONFIG_DIR/manager.env" | head -n1)"
fi

if [[ -z "$DOMAIN_HOSTNAME" || -z "$PROBE_DOMAIN" ]]; then
  if [[ -t 0 ]]; then
    read -e -r -i "$DOMAIN_HOSTNAME" -p "Домен подключения и панели (A/AAAA этого сервера): " DOMAIN_HOSTNAME
    read -e -r -i "$PROBE_DOMAIN" -p "Второй домен — probe-заглушка: " PROBE_DOMAIN
  else
    [[ -n "$DOMAIN_HOSTNAME" && -n "$PROBE_DOMAIN" ]] || die "Задайте NAIVEPROXY_DOMAIN и NAIVEPROXY_PROBE_DOMAIN"
  fi
fi
DOMAIN_HOSTNAME="${DOMAIN_HOSTNAME,,}"
PROBE_DOMAIN="${PROBE_DOMAIN,,}"
DOMAIN_RE='^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$'
[[ "$DOMAIN_HOSTNAME" =~ $DOMAIN_RE ]] || die "Некорректный домен подключения"
[[ "$PROBE_DOMAIN" =~ $DOMAIN_RE && "$PROBE_DOMAIN" != "$DOMAIN_HOSTNAME" ]] || die "Некорректный probe-домен"
[[ "$DOMAIN_HOSTNAME" != "$PROBE_DOMAIN" ]] || die "Домены должны различаться"

if [[ -z "$EXPECTED_SERVER_IPS" ]]; then
  command -v curl >/dev/null || { apt-get update -y; apt-get install -y curl ca-certificates; }
  EXPECTED_SERVER_IPS="$(bash "$SCRIPT_DIR/scripts/detect-server-ips.sh")"
fi
bash "$SCRIPT_DIR/scripts/domain-precheck.sh" "$DOMAIN_HOSTNAME" "$PROBE_DOMAIN" "$EXPECTED_SERVER_IPS"
[[ -n "$PANEL_BASE_PATH" ]] || PANEL_BASE_PATH="/p-$(openssl rand -hex 24)"
[[ "$PANEL_BASE_PATH" =~ ^/p-[a-f0-9]{48}$ ]] || die "Некорректный BasePath панели"

case "$(uname -m)" in x86_64|amd64) GO_ARCH=amd64;; aarch64|arm64) GO_ARCH=arm64;; *) die "Архитектура не поддерживается";; esac
PACKAGES=(build-essential pkg-config libsqlite3-dev iproute2 util-linux passwd)
if [[ "${NAIVEPROXY_SKIP_FAIL2BAN:-0}" != 1 ]]; then PACKAGES+=(fail2ban); fi
run "Установка пакетов" apt-get install -y "${PACKAGES[@]}"

BUILD_DIR="$(mktemp -d "$INSTALL_ROOT/.build.XXXXXX")"
if ! command -v go >/dev/null 2>&1 || ! go version | grep -Fq "go$GO_VERSION "; then
  run "Загрузка Go $GO_VERSION" curl -fL --retry 3 "https://go.dev/dl/go$GO_VERSION.linux-$GO_ARCH.tar.gz" -o "$BUILD_DIR/go.tar.gz"
  rm -rf /usr/local/go
  tar -C /usr/local -xzf "$BUILD_DIR/go.tar.gz"
fi
export PATH="/usr/local/go/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"
go version | grep -Fq "go$GO_VERSION " || die "Не удалось подготовить Go $GO_VERSION"

node_major=0
command -v node >/dev/null 2>&1 && node_major="$(node -p 'Number(process.versions.node.split(".")[0])')"
if (( node_major < NODE_MAJOR )); then
  run "Подключение Node.js 22" bash -c 'curl -fsSL https://deb.nodesource.com/setup_22.x | bash -'
  run "Установка Node.js" apt-get install -y nodejs
fi

SOURCE="$BUILD_DIR/source"
if [[ -f "$SCRIPT_DIR/go.mod" && -d "$SCRIPT_DIR/.git" && "${NAIVEPROXY_FORCE_REMOTE_SOURCE:-0}" != 1 ]]; then
  mkdir -p "$SOURCE"
  tar -C "$SCRIPT_DIR" --exclude=.git --exclude=node_modules --exclude=dist -cf - . | tar -C "$SOURCE" -xf -
else
  if [[ -n "${GITHUB_TOKEN:-}" ]]; then
    # Keep the private-repository token out of command-line arguments and Git config.
    # Git invokes this short-lived helper only when HTTPS authentication is requested.
    GIT_ASKPASS="$BUILD_DIR/git-askpass"
    cat >"$GIT_ASKPASS" <<'ASKPASS'
#!/usr/bin/env bash
case "${1:-}" in
  *Username*) printf '%s\\n' 'x-access-token' ;;
  *Password*) printf '%s\\n' "${GITHUB_TOKEN:?GITHUB_TOKEN is required}" ;;
  *) exit 1 ;;
esac
ASKPASS
    chmod 0700 "$GIT_ASKPASS"
    export GIT_ASKPASS GIT_TERMINAL_PROMPT=0
    run "Получение приватных исходников $BRANCH" git clone --depth 1 --branch "$BRANCH" "$REPO_URL" "$SOURCE"
    unset GIT_ASKPASS GIT_TERMINAL_PROMPT
    rm -f -- "$GIT_ASKPASS"
  else
    run "Получение исходников $BRANCH" git clone --depth 1 --branch "$BRANCH" "$REPO_URL" "$SOURCE"
  fi
fi
cd "$SOURCE"
TRANSACTION_SCRIPT="$SOURCE/scripts/install-transaction.sh"
mkdir -p "$BUILD_DIR/output"
if [[ "${NAIVEPROXY_TEST_REUSE_INSTALLED_ARTIFACTS:-0}" == 1 ]]; then
  [[ "${NAIVEPROXY_TEST_FAIL_AFTER_DEPLOY:-0}" == 1 ]] || die "Переиспользование сборки разрешено только в тесте аварийного отката"
  [[ -x "$BIN_DIR/npmgr" && -x "$BIN_DIR/caddy" && -d "$WEB_DIR" ]] || die "Нет готовых артефактов предыдущей установки для теста отката"
  run "CI: повторное использование бинарников предыдущей установки" cp "$BIN_DIR/npmgr" "$BUILD_DIR/output/npmgr"
  cp "$BIN_DIR/caddy" "$BUILD_DIR/output/caddy"
  mkdir -p "$SOURCE/frontend/dist"
  cp -a "$WEB_DIR/." "$SOURCE/frontend/dist/"
else
  run "Подготовка Go-модулей" go mod tidy
  run "Сборка панели/API" env CGO_ENABLED=1 go build -trimpath -ldflags='-s -w' -o "$BUILD_DIR/output/npmgr" ./cmd/npmgr
  run "Сборка Caddy с upstream forwardproxy" env NAIVEPROXY_CADDY_CACHE_DIR="$INSTALL_ROOT/cache/caddy" bash "$SOURCE/scripts/build-caddy.sh" "$SOURCE" "$BUILD_DIR/output/caddy"
  cd "$SOURCE/frontend"
  run "Установка npm-зависимостей" npm install --no-audit --no-fund
  run "Проверка TypeScript" npm run typecheck
  run "Сборка панели" env VITE_BASE_PATH="$PANEL_BASE_PATH/" npm run build
fi

id naiveproxy >/dev/null 2>&1 || useradd --system --home-dir "$DATA_DIR" --shell /usr/sbin/nologin naiveproxy
install -d -o root -g root -m 0700 /var/backups/naiveproxy
TRANSACTION_DIR="$(mktemp -d /var/backups/naiveproxy/install.XXXXXX)"
bash "$SOURCE/scripts/install-transaction.sh" begin "$TRANSACTION_DIR"
install -d -o root -g root -m 0755 "$INSTALL_ROOT" "$BIN_DIR"
install -d -o naiveproxy -g naiveproxy -m 0700 "$DATA_DIR" "$DATA_DIR/certificates" "$DATA_DIR/traffic" "$DATA_DIR/caddy-home" "$DATA_DIR/caddy-data" "$DATA_DIR/caddy-config"
install -d -o root -g naiveproxy -m 0750 "$DATA_DIR/sites/site-one" "$DATA_DIR/sites/site-two"
install -d -o root -g naiveproxy -m 0750 "$WEB_DIR" "$CONFIG_DIR"

install -o root -g root -m 0755 "$BUILD_DIR/output/npmgr" "$BIN_DIR/npmgr"
install -o root -g root -m 0755 "$BUILD_DIR/output/caddy" "$BIN_DIR/caddy"
install -o root -g root -m 0755 "$SOURCE/scripts/diagnose-protocols.sh" "$BIN_DIR/diagnose-protocols"
install -d -o root -g root -m 0755 /usr/local/lib/naiveproxy
install -o root -g root -m 0755 "$SOURCE/scripts/manage.sh" /usr/local/lib/naiveproxy/manage.sh
install -o root -g root -m 0755 "$SOURCE/scripts/remove-fail2ban-rules.sh" /usr/local/lib/naiveproxy/remove-fail2ban-rules.sh
cat >/usr/local/bin/get-naiveproxy <<'ENTRY'
#!/usr/bin/env bash
set -Eeuo pipefail
exec /usr/local/lib/naiveproxy/manage.sh "$@"
ENTRY
chown root:root /usr/local/bin/get-naiveproxy
chmod 0755 /usr/local/bin/get-naiveproxy
ln -sfn "$BIN_DIR/caddy" /usr/local/bin/caddy
find "$WEB_DIR" -mindepth 1 -maxdepth 1 -exec rm -rf -- {} +
cp -a "$SOURCE/frontend/dist/." "$WEB_DIR/"
cp -a "$SOURCE/sites/site-one/." "$DATA_DIR/sites/site-one/"
cp -a "$SOURCE/sites/site-two/." "$DATA_DIR/sites/site-two/"
chown -R root:naiveproxy "$WEB_DIR" "$DATA_DIR/sites"
find "$WEB_DIR" "$DATA_DIR/sites" -type d -exec chmod 0750 {} +
find "$WEB_DIR" "$DATA_DIR/sites" -type f -exec chmod 0640 {} +
chown -R naiveproxy:naiveproxy "$DATA_DIR"
chown -R root:naiveproxy "$DATA_DIR/sites"
chmod 0700 "$DATA_DIR"

if [[ -L "$CONFIG_DIR/backup.key" ]]; then die "backup.key не может быть symlink"; fi
if [[ ! -s "$CONFIG_DIR/backup.key" ]]; then
  key_tmp="$(mktemp "$CONFIG_DIR/.backup.key.XXXXXX")"
  printf '%s\n' "$(openssl rand -hex 32)" >"$key_tmp"
  chown root:naiveproxy "$key_tmp"; chmod 0640 "$key_tmp"; mv -f "$key_tmp" "$CONFIG_DIR/backup.key"
fi
backup_key="$(tr -d '\r\n' <"$CONFIG_DIR/backup.key")"
[[ "$backup_key" =~ ^[a-f0-9]{64}$ ]] || die "Некорректный backup.key"
chown root:naiveproxy "$CONFIG_DIR/backup.key"; chmod 0640 "$CONFIG_DIR/backup.key"

if [[ -L "$CONFIG_DIR/manager.env" ]]; then die "manager.env не может быть symlink"; fi
if [[ ! -s "$CONFIG_DIR/manager.env" ]]; then
  panel_login="admin-$(openssl rand -hex 4)"
  panel_password="$(openssl rand -hex 32)"
  printf 'NAIVEPROXY_ADMIN_LOGIN=%s\nNAIVEPROXY_ADMIN_PASSWORD=%s\n' "$panel_login" "$panel_password" >"$CONFIG_DIR/manager.env"
fi
panel_login="$(sed -n 's/^NAIVEPROXY_ADMIN_LOGIN=//p' "$CONFIG_DIR/manager.env" | head -n1)"
panel_password="$(sed -n 's/^NAIVEPROXY_ADMIN_PASSWORD=//p' "$CONFIG_DIR/manager.env" | head -n1)"
if [[ -z "$panel_login" || -z "$panel_password" ]]; then
  panel_login="admin-$(openssl rand -hex 4)"
  panel_password="$(openssl rand -hex 32)"
  migrated_env="$(mktemp "$CONFIG_DIR/.manager.credentials.XXXXXX")"
  awk '!/^NAIVEPROXY_ADMIN_TOKEN=/ && !/^NAIVEPROXY_ADMIN_LOGIN=/ && !/^NAIVEPROXY_ADMIN_PASSWORD=/' "$CONFIG_DIR/manager.env" >"$migrated_env"
  printf 'NAIVEPROXY_ADMIN_LOGIN=%s\nNAIVEPROXY_ADMIN_PASSWORD=%s\n' "$panel_login" "$panel_password" >>"$migrated_env"
  chown root:root "$migrated_env"; chmod 0600 "$migrated_env"; mv -f "$migrated_env" "$CONFIG_DIR/manager.env"
fi
[[ "$panel_login" =~ ^[a-zA-Z0-9_-]{3,64}$ && "$panel_password" =~ ^[a-f0-9]{64}$ ]] || die "Некорректные учётные данные панели"
env_tmp="$(mktemp "$CONFIG_DIR/.manager.env.XXXXXX")"
awk -v path="$PANEL_BASE_PATH" '
 /^NAIVEPROXY_PANEL_BASE_PATH=/ {next}
 /^NAIVEPROXY_PANEL_DOMAIN=/ {next}
 {print}
 END {printf "NAIVEPROXY_PANEL_BASE_PATH=%s\n",path}
' "$CONFIG_DIR/manager.env" >"$env_tmp"
chown root:root "$env_tmp"; chmod 0600 "$env_tmp"; mv -f "$env_tmp" "$CONFIG_DIR/manager.env"
printf 'NAIVEPROXY_PANEL_BASE_PATH=%s\n' "$PANEL_BASE_PATH" >"$CONFIG_DIR/panel.env"
chown root:root "$CONFIG_DIR/panel.env"; chmod 0600 "$CONFIG_DIR/panel.env"
chown root:root "$CONFIG_DIR/manager.env"; chmod 0600 "$CONFIG_DIR/manager.env"

install -o root -g root -m 0644 "$SOURCE/systemd/naiveproxy-caddy.service" /etc/systemd/system/naiveproxy-caddy.service
install -o root -g root -m 0644 "$SOURCE/systemd/naiveproxy-manager.service" /etc/systemd/system/naiveproxy-manager.service
if [[ "${NAIVEPROXY_SKIP_FAIL2BAN:-0}" != 1 ]]; then
  install -d -m 0755 /etc/fail2ban/filter.d /etc/fail2ban/jail.d
  install -o root -g root -m 0644 "$SOURCE/fail2ban/filter.d/naiveproxy-auth.conf" /etc/fail2ban/filter.d/naiveproxy-auth.conf
  install -o root -g root -m 0644 "$SOURCE/fail2ban/filter.d/naiveproxy-admin.conf" /etc/fail2ban/filter.d/naiveproxy-admin.conf
  install -o root -g root -m 0644 "$SOURCE/fail2ban/jail.d/naiveproxy.local" /etc/fail2ban/jail.d/naiveproxy.local
fi

for port in 80 443 8787 2019; do
  if ss -H -ltn "sport = :$port" | grep -q .; then die "TCP-порт $port уже занят"; fi
done
if ss -H -lun 'sport = :443' | grep -q .; then die "UDP-порт 443 уже занят"; fi

runuser -u naiveproxy -- "$BIN_DIR/npmgr" -db "$DATA_DIR/manager.db" init-db
# Domain creation is idempotent on upgrades: create only if DB currently has no profile.
domain_count="$(python3 - "$DATA_DIR/manager.db" <<'PY'
import sqlite3,sys
try:
  with sqlite3.connect(sys.argv[1]) as db:
    print(db.execute("SELECT count(*) FROM domain_profiles").fetchone()[0])
except Exception: print(0)
PY
)"
if [[ "$domain_count" == 0 ]]; then
  runuser -u naiveproxy -- "$BIN_DIR/npmgr" -db "$DATA_DIR/manager.db" domain-add -hostname "$DOMAIN_HOSTNAME" -probe-domain "$PROBE_DOMAIN" -expected-ips "$EXPECTED_SERVER_IPS"
else
  log "Существующие доменные профили и пользователи сохраняются"
fi
runuser -u naiveproxy -- env NAIVEPROXY_PANEL_BASE_PATH="$PANEL_BASE_PATH" "$BIN_DIR/npmgr" -db "$DATA_DIR/manager.db" caddy-config
bash "$SOURCE/scripts/configure-firewall.sh"
systemctl daemon-reload
if [[ "${NAIVEPROXY_SKIP_FAIL2BAN:-0}" != 1 ]]; then
  systemctl enable --now fail2ban.service
  fail2ban_ready=0
  for _ in $(seq 1 45); do
    if timeout 3s fail2ban-client ping >/dev/null 2>&1; then fail2ban_ready=1; break; fi
    sleep 1
  done
  [[ "$fail2ban_ready" -eq 1 ]] || die "Fail2ban не запустился за отведённое время"
  if ! timeout 30s fail2ban-client reload; then
    systemctl restart fail2ban.service
    fail2ban_ready=0
    for _ in $(seq 1 45); do
      if timeout 3s fail2ban-client ping >/dev/null 2>&1; then fail2ban_ready=1; break; fi
      sleep 1
    done
    [[ "$fail2ban_ready" -eq 1 ]] || die "Fail2ban не восстановился после перезагрузки конфигурации"
  fi
fi
systemctl enable --now naiveproxy-caddy.service
systemctl enable --now naiveproxy-manager.service
for _ in $(seq 1 30); do
  if systemctl is-active --quiet naiveproxy-caddy.service && systemctl is-active --quiet naiveproxy-manager.service && curl -fsS http://127.0.0.1:8787/api/health >/dev/null; then break; fi
  sleep 1
done
systemctl is-active --quiet naiveproxy-caddy.service || die "Caddy не запущен"
systemctl is-active --quiet naiveproxy-manager.service || die "Менеджер не запущен"
curl -fsS http://127.0.0.1:8787/api/health >/dev/null || die "Health-check панели не пройден"

# CI-only fault injection verifies that the transaction trap restores a live installation.
if [[ "${NAIVEPROXY_TEST_FAIL_AFTER_DEPLOY:-0}" == 1 ]]; then
  die "Тестовый отказ после развёртывания"
fi

bash "$SOURCE/scripts/install-transaction.sh" commit "$TRANSACTION_DIR"
TRANSACTION_DIR=""
log "Установка / обновление завершены"
printf '\nПанель: https://%s%s/\n' "$DOMAIN_HOSTNAME" "$PANEL_BASE_PATH"
printf 'Домен probe: %s\n' "$PROBE_DOMAIN"
printf 'Логин панели (сохраните): %s\n' "$panel_login"
printf 'Пароль панели (сохраните): %s\n' "$panel_password"
printf 'Ключ резервных копий: %s/backup.key (сохраните отдельно)\n' "$CONFIG_DIR"
printf 'Логи: journalctl -u naiveproxy-caddy -u naiveproxy-manager -f\n'
