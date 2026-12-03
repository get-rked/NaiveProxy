#!/usr/bin/env bash
set -Eeuo pipefail

REPO_URL="${NAIVEPROXY_REPO_URL:-https://github.com/get-rked/NaiveProxy.git}"
BRANCH="${NAIVEPROXY_BRANCH:-feature/panel-architecture-migration}"
INSTALL_ROOT="${NAIVEPROXY_INSTALL_ROOT:-/opt/NaiveProxy}"
DATA_DIR="$INSTALL_ROOT/data"
BIN_DIR="$INSTALL_ROOT/bin"
WEB_DIR="$INSTALL_ROOT/web"
CONFIG_DIR="${NAIVEPROXY_CONFIG_DIR:-${INSTALL_ROOT}/config}"
GO_VERSION="${NAIVEPROXY_GO_VERSION:-1.26.11}"
NODE_MAJOR=22
SKIP_FAIL2BAN="${NAIVEPROXY_SKIP_FAIL2BAN:-0}"
SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd -P)"
BUILD_DIR=""
TRANSACTION_DIR=""
on_exit(){
  status=$?
  if [[ "$status" -ne 0 && -n "$TRANSACTION_DIR" && -d "$TRANSACTION_DIR" ]]; then
    log "Ошибка установки: выполняется восстановление предыдущего состояния"
    bash "$SCRIPT_DIR/scripts/install-transaction.sh" rollback "$TRANSACTION_DIR" || printf '[ОШИБКА] Автоматический откат завершился с ошибкой. Снимок: %s\n' "$TRANSACTION_DIR" >&2
    TRANSACTION_DIR=""
  fi
  [[ -z "$BUILD_DIR" ]] || rm -rf "$BUILD_DIR"
  exit "$status"
}
trap on_exit EXIT

log(){ printf '\n[NaiveProxy] %s\n' "$*"; }
die(){ printf '\n[ОШИБКА] %s\n' "$*" >&2; exit 1; }
need_root(){ [[ "${EUID}" -eq 0 ]] || die "Запустите установщик от root: sudo bash install.sh"; }

# Long-running quiet commands emit a heartbeat every five seconds.
run_with_progress(){
  local description="$1"
  shift
  local heartbeat_pid elapsed=0 status=0
  log "$description"
  (
    while :; do
      sleep 5
      elapsed=$((elapsed + 5))
      printf '[NaiveProxy] Всё ещё выполняется: %s (%s сек.)\n' "$description" "$elapsed"
    done
  ) &
  heartbeat_pid=$!
  if "$@"; then
    status=0
  else
    status=$?
  fi
  kill "$heartbeat_pid" >/dev/null 2>&1 || true
  wait "$heartbeat_pid" 2>/dev/null || true
  if [[ "$status" -ne 0 ]]; then
    printf '[ОШИБКА] Этап завершился с кодом %s: %s\n' "$status" "$description" >&2
  fi
  return "$status"
}

need_root

if [[ -t 0 && "${NAIVEPROXY_MENU_BYPASS:-0}" != "1" && -d "$INSTALL_ROOT" ]]; then
  bash "$SCRIPT_DIR/scripts/manage.sh"
  exit $?
fi

SKIP_DOMAIN_SETUP="${NAIVEPROXY_SKIP_DOMAIN_SETUP:-0}"
DOMAIN_HOSTNAME="${NAIVEPROXY_DOMAIN:-}"
PROBE_DOMAIN="${NAIVEPROXY_PROBE_DOMAIN:-}"
PANEL_BASE_PATH="${NAIVEPROXY_PANEL_BASE_PATH:-}"
if [[ -z "$PANEL_BASE_PATH" && -f "$CONFIG_DIR/manager.env" ]]; then
 PANEL_BASE_PATH="$(sed -n 's/^NAIVEPROXY_PANEL_BASE_PATH=//p' "$CONFIG_DIR/manager.env" | head -n1)"
fi
EXPECTED_SERVER_IPS="${NAIVEPROXY_SERVER_IPS:-}"
if [[ -z "$PANEL_BASE_PATH" && -f "$INSTALL_ROOT/panel-data/auth/panel-auth.json" ]] && command -v python3 >/dev/null 2>&1; then
 PANEL_BASE_PATH="$(python3 - "$INSTALL_ROOT/panel-data/auth/panel-auth.json" <<'PY'
import json,re,sys
try:
 value=json.load(open(sys.argv[1],encoding="utf-8")).get("base_path","")
 if re.fullmatch(r"p-[a-f0-9]{48}",value): print("/"+value)
except (OSError,ValueError,TypeError): pass
PY
)"
fi
if [[ -f "$CONFIG_DIR/settings.json" ]] && command -v python3 >/dev/null 2>&1; then
 legacy_domains="$(python3 - "$CONFIG_DIR/settings.json" <<'PY'
import json,sys
try:
 data=json.load(open(sys.argv[1],encoding="utf-8"))
 print(data.get("server",{}).get("domain",""))
 print(data.get("privacy",{}).get("probe_secret",""))
except (OSError,ValueError,TypeError): pass
PY
)" || legacy_domains=""
 if [[ -n "$legacy_domains" ]]; then
  mapfile -t legacy_domain_values <<< "$legacy_domains"
  [[ -n "$DOMAIN_HOSTNAME" || -z "${legacy_domain_values[0]:-}" ]] || DOMAIN_HOSTNAME="${legacy_domain_values[0]}"
  [[ -n "$PROBE_DOMAIN" || -z "${legacy_domain_values[1]:-}" ]] || PROBE_DOMAIN="${legacy_domain_values[1]}"
 fi
fi
if [[ "$SKIP_DOMAIN_SETUP" != "1" ]]; then
  # Read the currently configured profile before asking for upgrade values.
  # Python's sqlite3 module is part of the standard Ubuntu/Debian Python runtime.
  if [[ -f "$DATA_DIR/manager.db" ]] && command -v python3 >/dev/null 2>&1; then
    existing_domains="$(python3 - "$DATA_DIR/manager.db" <<'PY'
import sqlite3, sys
try:
    with sqlite3.connect(f"file:{sys.argv[1]}?mode=ro", uri=True, timeout=3) as db:
        row = db.execute("SELECT hostname, probe_domain FROM domain_profiles ORDER BY created_at LIMIT 1").fetchone()
    if row:
        print(row[0] or "")
        print(row[1] or "")
except (sqlite3.Error, OSError):
    pass
PY
)" || existing_domains=""
    if [[ -n "$existing_domains" ]]; then
      mapfile -t saved_domain_values <<< "$existing_domains"
      [[ -n "$DOMAIN_HOSTNAME" || -z "${saved_domain_values[0]:-}" ]] || DOMAIN_HOSTNAME="${saved_domain_values[0]}"
      [[ -n "$PROBE_DOMAIN" || -z "${saved_domain_values[1]:-}" ]] || PROBE_DOMAIN="${saved_domain_values[1]}"
    fi
  fi
  if [[ -t 0 ]]; then
    printf '\nНастройка доменов (оба имени должны указывать на IP этого сервера).\n'
    printf 'Стрелки влево/вправо перемещают курсор; Home/End — начало/конец строки.\n'
    if [[ -n "$DOMAIN_HOSTNAME" ]]; then
      read -e -r -i "$DOMAIN_HOSTNAME" -p "Домен подключения уже задан: $DOMAIN_HOSTNAME. Enter — оставить, или введите новый: " DOMAIN_HOSTNAME
    else
      read -e -r -p "Домен подключения: " DOMAIN_HOSTNAME
    fi
    if [[ -n "$PROBE_DOMAIN" ]]; then
      read -e -r -i "$PROBE_DOMAIN" -p "Probe-домен уже задан: $PROBE_DOMAIN. Enter — оставить, или введите новый: " PROBE_DOMAIN
    else
      read -e -r -p "Домен панели / probe (вторая DNS-запись): " PROBE_DOMAIN
    fi

  else
    [[ -n "$DOMAIN_HOSTNAME" && -n "$PROBE_DOMAIN" ]] || die "Для неинтерактивной установки задайте NAIVEPROXY_DOMAIN и NAIVEPROXY_PROBE_DOMAIN"
  fi
  DOMAIN_HOSTNAME="${DOMAIN_HOSTNAME,,}"
  PROBE_DOMAIN="${PROBE_DOMAIN,,}"
  DOMAIN_RE='^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$'
  [[ "$DOMAIN_HOSTNAME" =~ $DOMAIN_RE ]] || die "Некорректный домен подключения: $DOMAIN_HOSTNAME"
  [[ "$PROBE_DOMAIN" =~ $DOMAIN_RE ]] || die "Некорректный probe-домен: $PROBE_DOMAIN"
  [[ "$DOMAIN_HOSTNAME" != "$PROBE_DOMAIN" ]] || die "Домен подключения и probe-домен должны различаться"
  if [[ -z "$EXPECTED_SERVER_IPS" ]]; then
    if ! command -v curl >/dev/null 2>&1; then
      command -v apt-get >/dev/null 2>&1 || die "Для автоопределения IP требуется curl и apt-get"
      log "Установка curl для автоматического определения публичных IP"
      apt-get update -y
      apt-get install -y ca-certificates curl
    fi
    log "Автоматическое определение публичных IPv4/IPv6 адресов сервера"
    EXPECTED_SERVER_IPS="$(bash "$SCRIPT_DIR/scripts/detect-server-ips.sh")"
  else
    log "Используются IP сервера из NAIVEPROXY_SERVER_IPS"
  fi
  log "Ранняя проверка DNS A/AAAA для всех доменов до установки пакетов и настройки сервисов"
  bash "$SCRIPT_DIR/scripts/domain-precheck.sh" "$DOMAIN_HOSTNAME" "$PROBE_DOMAIN" "$EXPECTED_SERVER_IPS"
  log "Домены и все полученные DNS-записи проверены."
fi

[[ -r /etc/os-release ]] || die "Не удалось определить ОС"
OS_ID=""
OS_PRETTY_NAME=""
while IFS='=' read -r key value; do
 case "$key" in
  ID) OS_ID="$value" ;;
  PRETTY_NAME) OS_PRETTY_NAME="$value" ;;
 esac
done < /etc/os-release
case "$OS_ID" in ubuntu|debian) ;; *) die "Поддерживаются Ubuntu и Debian; обнаружено: ${OS_PRETTY_NAME:-unknown}";; esac
command -v apt-get >/dev/null 2>&1 || die "Требуется apt-get"
command -v systemctl >/dev/null 2>&1 || die "Требуется systemd/systemctl"
[[ -d /run/systemd/system ]] || die "systemd не запущен как системный менеджер служб"

case "$(uname -m)" in
 x86_64|amd64) GO_ARCH=amd64 ;;
 aarch64|arm64) GO_ARCH=arm64 ;;
 *) die "Неподдерживаемая архитектура: $(uname -m)" ;;
esac

log "Установка системных зависимостей"
export DEBIAN_FRONTEND=noninteractive
run_with_progress "Обновление списка системных пакетов" apt-get update -y
PACKAGES=(ca-certificates curl git build-essential pkg-config libsqlite3-dev openssl iproute2 util-linux passwd)
if [[ "$SKIP_FAIL2BAN" != "1" ]]; then PACKAGES+=(fail2ban); fi
run_with_progress "Установка системных зависимостей" apt-get install -y "${PACKAGES[@]}"
if [[ -z "$PANEL_BASE_PATH" ]]; then PANEL_BASE_PATH="/p-$(openssl rand -hex 24)"; fi
[[ "$PANEL_BASE_PATH" =~ ^/p-[a-f0-9]{48}$ ]] || die "Некорректный NAIVEPROXY_PANEL_BASE_PATH; ожидается /p- и 48 hex-символов"
apt-get clean
rm -rf /var/lib/apt/lists/*
BUILD_DIR="$(mktemp -d /var/tmp/naiveproxy-build.XXXXXX)"

if ! command -v go >/dev/null 2>&1 || ! go version 2>/dev/null | grep -Fq "go${GO_VERSION} "; then
 log "Установка Go ${GO_VERSION}"
 mkdir -p "$BUILD_DIR"
chmod 0700 "$BUILD_DIR"
printf "Build directory: %s\n" "$BUILD_DIR" >&2
df -h /var/tmp >&2 || true
if ! run_with_progress "Загрузка Go ${GO_VERSION} (может занять несколько минут)" curl -fL --retry 3 --retry-all-errors --connect-timeout 20 --show-error "https://go.dev/dl/go${GO_VERSION}.linux-${GO_ARCH}.tar.gz" -o "$BUILD_DIR/go.tar.gz"; then
  df -h "$BUILD_DIR" >&2 || true
  die "Не удалось скачать архив Go ${GO_VERSION}"
 fi
 [[ -s "$BUILD_DIR/go.tar.gz" ]] || die "Архив Go пустой"
 rm -rf /usr/local/go
 tar -C /usr/local -xzf "$BUILD_DIR/go.tar.gz"
fi
export PATH="/usr/local/go/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"
command -v useradd >/dev/null 2>&1 || die "Не найдена команда useradd (проверьте пакет passwd)"
go version | grep -Fq "go${GO_VERSION} " || die "Требуется строго Go ${GO_VERSION}"
go version

NODE_INSTALLED=0
if command -v node >/dev/null 2>&1; then
 NODE_INSTALLED="$(node -p 'Number(process.versions.node.split(".")[0])')"
fi
if [[ "$NODE_INSTALLED" -lt "$NODE_MAJOR" ]]; then
 log "Установка Node.js ${NODE_MAJOR}"
 run_with_progress "Загрузка настройки репозитория Node.js" curl -fsSL https://deb.nodesource.com/setup_22.x -o "$BUILD_DIR/nodesource.sh"
 run_with_progress "Подключение репозитория Node.js" bash "$BUILD_DIR/nodesource.sh"
 run_with_progress "Установка Node.js ${NODE_MAJOR}" apt-get install -y nodejs
fi
node --version
npm --version

if [[ "${NAIVEPROXY_FORCE_REMOTE_SOURCE:-0}" != "1" && -f "$SCRIPT_DIR/go.mod" && -d "$SCRIPT_DIR/cmd/npmgr" && -d "$SCRIPT_DIR/frontend" ]]; then
  log "Используется локальный checkout: $SCRIPT_DIR"
  mkdir -p "$BUILD_DIR/source"
  tar -C "$SCRIPT_DIR" --exclude=.git --exclude=node_modules --exclude=dist -cf - . | tar -C "$BUILD_DIR/source" -xf -
else
  log "Загрузка исходников ${REPO_URL} (${BRANCH})"
  git clone --depth 1 --branch "$BRANCH" "$REPO_URL" "$BUILD_DIR/source"
fi
cd "$BUILD_DIR/source"


log "Проверка и подготовка Go-зависимостей"
run_with_progress "Загрузка и проверка Go-зависимостей" go mod tidy

log "Сборка backend"
mkdir -p "$BUILD_DIR/output"
run_with_progress "Компиляция backend (Go)" env CGO_ENABLED=1 go build -trimpath -ldflags='-s -w' -o "$BUILD_DIR/output/npmgr" ./cmd/npmgr

log "Подготовка Caddy с локальным forwardproxy и учётом трафика"
bash "$SCRIPT_DIR/scripts/build-caddy.sh" "$BUILD_DIR/source" "$BUILD_DIR/output/caddy"

log "Сборка web UI"
cd "$BUILD_DIR/source/frontend"
run_with_progress "Установка зависимостей веб-панели" npm install --no-audit --no-fund
run_with_progress "Проверка TypeScript веб-панели" npm run typecheck
run_with_progress "Сборка веб-панели" env VITE_BASE_PATH="$PANEL_BASE_PATH/" npm run build

log "Подготовка системного пользователя"
if ! id naiveproxy >/dev/null 2>&1; then
 useradd --system --home-dir "$DATA_DIR" --shell /usr/sbin/nologin naiveproxy
fi

log "Создание транзакционного снимка перед изменением установленной версии"
install -d -o root -g root -m 0700 /var/backups/naiveproxy
TRANSACTION_DIR="$(mktemp -d /var/backups/naiveproxy/install.XXXXXX)"
bash "$SCRIPT_DIR/scripts/install-transaction.sh" begin "$TRANSACTION_DIR"

log "Подготовка каталогов приложения"
install -d -o root -g root -m 0755 "$INSTALL_ROOT" "$BIN_DIR"
install -d -o naiveproxy -g naiveproxy -m 0700 "$DATA_DIR" "$DATA_DIR/certificates" "$DATA_DIR/traffic" "$DATA_DIR/caddy-home" "$DATA_DIR/caddy-data" "$DATA_DIR/caddy-config"
install -d -o root -g naiveproxy -m 0750 "$DATA_DIR/sites/site-one" "$DATA_DIR/sites/site-two"
install -d -o root -g naiveproxy -m 0750 "$WEB_DIR"
install -d -o root -g naiveproxy -m 0750 "$CONFIG_DIR"

install -o root -g root -m 0755 "$BUILD_DIR/output/npmgr" "$BIN_DIR/npmgr"
install -o root -g root -m 0755 "$BUILD_DIR/output/caddy" "$BIN_DIR/caddy"
install -o root -g root -m 0755 "$BUILD_DIR/source/scripts/diagnose-protocols.sh" "$BIN_DIR/diagnose-protocols"
install -d -o root -g root -m 0755 "$INSTALL_ROOT/scripts"
cp -a "$BUILD_DIR/source/scripts/." "$INSTALL_ROOT/scripts/"
install -o root -g root -m 0755 "$BUILD_DIR/source/install.sh" "$INSTALL_ROOT/install.sh"
ln -sfn "$INSTALL_ROOT/scripts/manage.sh" /usr/local/bin/get-naiveproxy
ln -sfn "$BIN_DIR/caddy" /usr/local/bin/caddy
find "$WEB_DIR" -mindepth 1 -maxdepth 1 -exec rm -rf -- {} +
cp -a "$BUILD_DIR/source/panel/web/dist/." "$WEB_DIR/"
chown -R root:naiveproxy "$WEB_DIR"
find "$WEB_DIR" -type d -exec chmod 0750 {} +
find "$WEB_DIR" -type f -exec chmod 0640 {} +
cp -a "$BUILD_DIR/source/sites/site-one/." "$DATA_DIR/sites/site-one/"
cp -a "$BUILD_DIR/source/sites/site-two/." "$DATA_DIR/sites/site-two/"
chown -R naiveproxy:naiveproxy "$DATA_DIR"
chown -R root:naiveproxy "$DATA_DIR/sites"
find "$DATA_DIR/sites" -type d -exec chmod 0750 {} +
find "$DATA_DIR/sites" -type f -exec chmod 0640 {} +
chmod 0700 "$DATA_DIR"

if [[ -L "$CONFIG_DIR/backup.key" ]]; then
 die "Файл backup.key не должен быть символической ссылкой"
fi
if [[ ! -s "$CONFIG_DIR/backup.key" ]]; then
 BACKUP_KEY_TMP="$(mktemp "$CONFIG_DIR/.backup.key.XXXXXX")"
 printf '%s\n' "$(openssl rand -hex 32)" > "$BACKUP_KEY_TMP"
 chown root:naiveproxy "$BACKUP_KEY_TMP"
 chmod 0640 "$BACKUP_KEY_TMP"
 mv -f "$BACKUP_KEY_TMP" "$CONFIG_DIR/backup.key"
fi
BACKUP_KEY="$(tr -d '\r\n' < "$CONFIG_DIR/backup.key")"
[[ "$BACKUP_KEY" =~ ^[a-f0-9]{64}$ ]] || die "В backup.key должен находиться 64-символьный hex-ключ"
chown root:naiveproxy "$CONFIG_DIR/backup.key"
chmod 0640 "$CONFIG_DIR/backup.key"

if [[ -L "$CONFIG_DIR/manager.env" ]]; then
 die "Файл manager.env не должен быть символической ссылкой"
fi
if [[ ! -s "$CONFIG_DIR/manager.env" ]]; then
 TOKEN="$(openssl rand -hex 32)"
 printf 'NAIVEPROXY_ADMIN_TOKEN=%s\n' "$TOKEN" > "$CONFIG_DIR/manager.env"
else
 chmod 0600 "$CONFIG_DIR/manager.env"
 chown root:root "$CONFIG_DIR/manager.env"
fi
chmod 0600 "$CONFIG_DIR/manager.env"
chown root:root "$CONFIG_DIR/manager.env"
TOKEN="$(sed -n 's/^NAIVEPROXY_ADMIN_TOKEN=//p' "$CONFIG_DIR/manager.env" | head -n1)"
[[ "$TOKEN" =~ ^[a-f0-9]{64}$ ]] || die "В manager.env отсутствует корректный 64-символьный hex-токен"
ENV_TMP="$(mktemp "$CONFIG_DIR/.manager.env.XXXXXX")"
awk -v value="$PANEL_BASE_PATH" '
 /^NAIVEPROXY_PANEL_DOMAIN=/ { next }
 /^NAIVEPROXY_PANEL_BASE_PATH=/ { next }
 { print }
 END { printf "NAIVEPROXY_PANEL_BASE_PATH=%s\n", value }
' "$CONFIG_DIR/manager.env" > "$ENV_TMP"
chown root:root "$ENV_TMP"
chmod 0600 "$ENV_TMP"
mv -f "$ENV_TMP" "$CONFIG_DIR/manager.env"
PANEL_ENV_TMP="$(mktemp "$CONFIG_DIR/.panel.env.XXXXXX")"
printf 'NAIVEPROXY_PANEL_BASE_PATH=%s\n' "$PANEL_BASE_PATH" > "$PANEL_ENV_TMP"
chown root:root "$PANEL_ENV_TMP"
chmod 0600 "$PANEL_ENV_TMP"
mv -f "$PANEL_ENV_TMP" "$CONFIG_DIR/panel.env"


log "Установка systemd и Fail2ban конфигураций"
install -o root -g root -m 0644 "$BUILD_DIR/source/systemd/naiveproxy-caddy.service" /etc/systemd/system/naiveproxy-caddy.service
install -o root -g root -m 0644 "$BUILD_DIR/source/systemd/naiveproxy-manager.service" /etc/systemd/system/naiveproxy-manager.service
if [[ "$SKIP_FAIL2BAN" != "1" ]]; then
 install -d -m 0755 /etc/fail2ban/filter.d /etc/fail2ban/jail.d
 install -o root -g root -m 0644 "$BUILD_DIR/source/fail2ban/filter.d/naiveproxy-auth.conf" /etc/fail2ban/filter.d/naiveproxy-auth.conf
 install -o root -g root -m 0644 "$BUILD_DIR/source/fail2ban/filter.d/naiveproxy-admin.conf" /etc/fail2ban/filter.d/naiveproxy-admin.conf
 install -o root -g root -m 0644 "$BUILD_DIR/source/fail2ban/jail.d/naiveproxy.local" /etc/fail2ban/jail.d/naiveproxy.local
fi

log "Проверка портов после остановки служб транзакцией"
for port in 80 443 8787 2019; do
 if ss -H -ltn "sport = :$port" | grep -q .; then die "TCP порт $port уже занят. Остановите конфликтующий сервис и повторите установку."; fi
done
if ss -H -lun "sport = :443" | grep -q .; then die "UDP порт 443 уже занят. Он нужен для HTTP/3/QUIC."; fi

log "Инициализация базы и первичного Caddyfile"
runuser -u naiveproxy -- "$BIN_DIR/npmgr" -db "$DATA_DIR/manager.db" init-db
if [[ -e "$CONFIG_DIR/settings.json" || -e "$CONFIG_DIR/users.tsv" ]]; then
 [[ -f "$CONFIG_DIR/settings.json" && -f "$CONFIG_DIR/users.tsv" ]] || die "Для миграции нужны оба файла settings.json и users.tsv."
 import_state="$(python3 - "$DATA_DIR/manager.db" <<'PY'
import sqlite3,sys
with sqlite3.connect(sys.argv[1]) as db:
 users=db.execute("SELECT COUNT(*) FROM users").fetchone()[0]
 settings=db.execute("SELECT COUNT(*) FROM legacy_runtime_settings").fetchone()[0]
print("complete" if settings and users else "empty" if not users else "occupied")
PY
)"
 if [[ "$import_state" == "empty" ]]; then
  log "Атомарный перенос старых настроек и учетных записей в SQLite"
  runuser -u naiveproxy -- "$BIN_DIR/npmgr" -db "$DATA_DIR/manager.db" import-legacy-settings -settings "$CONFIG_DIR/settings.json" -users "$CONFIG_DIR/users.tsv"
 elif [[ "$import_state" == "occupied" ]]; then
  log "В базе уже есть учетные записи; переношу только настройки, не перезаписывая пользователей"
  runuser -u naiveproxy -- "$BIN_DIR/npmgr" -db "$DATA_DIR/manager.db" import-legacy-settings -settings "$CONFIG_DIR/settings.json" -users "$CONFIG_DIR/users.tsv"
 fi
fi
if [[ "$SKIP_DOMAIN_SETUP" != "1" ]]; then
 runuser -u naiveproxy -- "$BIN_DIR/npmgr" -db "$DATA_DIR/manager.db" domain-add -hostname "$DOMAIN_HOSTNAME" -probe-domain "$PROBE_DOMAIN" -expected-ips "$EXPECTED_SERVER_IPS"
fi
runuser -u naiveproxy -- env PATH="$PATH" NAIVEPROXY_PANEL_BASE_PATH="$PANEL_BASE_PATH" "$BIN_DIR/npmgr" -db "$DATA_DIR/manager.db" caddy-config

systemctl daemon-reload

log "Настройка firewall для NaiveProxy"
MANAGE_FIREWALL=1
OPEN_HTTP=1
if [[ -f "$CONFIG_DIR/settings.json" ]]; then
 read -r MANAGE_FIREWALL OPEN_HTTP < <(python3 - "$CONFIG_DIR/settings.json" <<'PY'
import json,sys
try:
 f=json.load(open(sys.argv[1],encoding="utf-8")).get("firewall",{})
 print("1" if f.get("manage_ufw",True) else "0", "1" if f.get("open_http_port",True) else "0")
except (OSError,ValueError,TypeError): print("1 1")
PY
 )
fi
NAIVEPROXY_MANAGE_FIREWALL="$MANAGE_FIREWALL" NAIVEPROXY_OPEN_HTTP_PORT="$OPEN_HTTP" bash "$SCRIPT_DIR/scripts/configure-firewall.sh"

if [[ "$SKIP_FAIL2BAN" != "1" ]]; then
 log "Запуск Fail2ban"
 systemctl enable --now fail2ban.service
 fail2ban_ready=0
 for _ in $(seq 1 15); do
  if timeout 3s fail2ban-client ping >/dev/null 2>&1; then fail2ban_ready=1; break; fi
  sleep 1
 done
 [[ "$fail2ban_ready" -eq 1 ]] || die "Fail2ban не запустился; проверьте journalctl -u fail2ban"
 log "Применение конфигурации Fail2ban"
 if ! timeout 15s fail2ban-client reload; then
  log "Reload не завершился; перезапуск Fail2ban"
  timeout 45s systemctl restart fail2ban.service || die "Не удалось перезапустить Fail2ban"
 fi
fi

log "Запуск Caddy и менеджера NaiveProxy"
systemctl enable --now naiveproxy-caddy.service
systemctl enable --now naiveproxy-manager.service
log "Ожидание готовности сервисов и проверка локального API"

if [[ "${NAIVEPROXY_TEST_FAIL_AFTER_DEPLOY:-0}" == "1" ]]; then
 die "Тестовый отказ после развёртывания: проверка автоматического отката"
fi
for _ in $(seq 1 30); do
 if systemctl is-active --quiet naiveproxy-caddy.service &&
    systemctl is-active --quiet naiveproxy-manager.service &&
    curl -fsS http://127.0.0.1:8787/api/health >/dev/null; then
  break
 fi
 sleep 1
done
systemctl is-active --quiet naiveproxy-caddy.service || die "Caddy не перешёл в active"
systemctl is-active --quiet naiveproxy-manager.service || die "Manager не перешёл в active"
systemctl disable --now naiveproxy-panel.service naiveproxy-manager-bridge.service >/dev/null 2>&1 || true
rm -f /etc/systemd/system/naiveproxy-panel.service /etc/systemd/system/naiveproxy-manager-bridge.service
rm -f "$BIN_DIR/naiveproxy-panel" "$BIN_DIR/naiveproxy-manager-bridge"
systemctl daemon-reload
curl -fsS http://127.0.0.1:8787/api/health >/dev/null || die "Manager health-check не пройден"

bash "$SCRIPT_DIR/scripts/install-transaction.sh" commit "$TRANSACTION_DIR"
TRANSACTION_DIR=""

TOKEN="$(sed -n 's/^NAIVEPROXY_ADMIN_TOKEN=//p' "$CONFIG_DIR/manager.env" | head -n1)"
log "Установка завершена"
if [[ "$SKIP_DOMAIN_SETUP" != "1" ]]; then
  printf '\nВеб-панель: https://%s%s/\n' "$PROBE_DOMAIN" "$PANEL_BASE_PATH"
  printf 'Панель опубликована через Caddy с автоматическим TLS; API остаётся привязанным к 127.0.0.1:8787.\n'
else
  printf '\nПанель управления доступна локально: http://127.0.0.1:8787\n'
  printf 'Для доступа создайте SSH-туннель: ssh -L 8787:127.0.0.1:8787 USER@SERVER\n'
fi
printf '\nАдминистративный токен (сохраните его):\n%s\n' "$TOKEN"
printf '\nКлюч шифрования резервных копий: %s/backup.key\nСкопируйте этот файл отдельно в защищённое место; он не входит в резервные копии.\n' "$CONFIG_DIR"
if [[ "$SKIP_DOMAIN_SETUP" == "1" ]]; then
 printf '\nДоменный профиль не создавался (тестовый режим). Добавьте его через панель.\n'
else
 printf '\nДомен подключения и probe проверены по DNS A/AAAA. Панель опубликована на домене панели (probe) по случайному BasePath; создайте пользователя через веб-панель.\n'
fi
printf 'Порты TCP 80/443 и UDP 443 должны быть доступны извне. Установщик не меняет правила firewall.\n'
printf '\nЛоги: journalctl -u naiveproxy-caddy -u naiveproxy-manager -f\n'
