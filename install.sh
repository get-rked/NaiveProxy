#!/usr/bin/env bash
set -Eeuo pipefail

REPO_URL="${NAIVEPROXY_REPO_URL:-https://github.com/get-rked/NaiveProxy.git}"
BRANCH="${NAIVEPROXY_BRANCH:-develop/core-user-manager}"
INSTALL_ROOT="/opt/naiveproxy"
DATA_DIR="$INSTALL_ROOT/data"
BIN_DIR="$INSTALL_ROOT/bin"
WEB_DIR="$INSTALL_ROOT/web"
CONFIG_DIR="/etc/naiveproxy"
GO_VERSION="${NAIVEPROXY_GO_VERSION:-1.26.11}"
XCADDY_VERSION="${NAIVEPROXY_XCADDY_VERSION:-v0.4.7}"
CADDY_VERSION="${NAIVEPROXY_CADDY_VERSION:-v2.11.9}"
NODE_MAJOR=22
SKIP_FAIL2BAN="${NAIVEPROXY_SKIP_FAIL2BAN:-0}"
SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd -P)"
BUILD_DIR=""
cleanup(){ [[ -z "$BUILD_DIR" ]] || rm -rf "$BUILD_DIR"; }
trap cleanup EXIT

log(){ printf '\n[NaiveProxy] %s\n' "$*"; }
die(){ printf '\n[ОШИБКА] %s\n' "$*" >&2; exit 1; }
need_root(){ [[ "${EUID}" -eq 0 ]] || die "Запустите установщик от root: sudo bash install.sh"; }

need_root

SKIP_DOMAIN_SETUP="${NAIVEPROXY_SKIP_DOMAIN_SETUP:-0}"
DOMAIN_HOSTNAME="${NAIVEPROXY_DOMAIN:-}"
PROBE_DOMAIN="${NAIVEPROXY_PROBE_DOMAIN:-}"
EXPECTED_SERVER_IPS="${NAIVEPROXY_SERVER_IPS:-}"
if [[ "$SKIP_DOMAIN_SETUP" != "1" ]]; then
  if [[ -t 0 ]]; then
    printf '\nНастройка доменов (оба имени должны указывать на IP этого сервера).\n'
    [[ -n "$DOMAIN_HOSTNAME" ]] || read -r -p "Домен подключения: " DOMAIN_HOSTNAME
    [[ -n "$PROBE_DOMAIN" ]] || read -r -p "Отдельный probe-домен: " PROBE_DOMAIN
    [[ -n "$EXPECTED_SERVER_IPS" ]] || read -r -p "Публичные IPv4/IPv6 адреса сервера (через пробел или запятую): " EXPECTED_SERVER_IPS
  else
    [[ -n "$DOMAIN_HOSTNAME" && -n "$PROBE_DOMAIN" && -n "$EXPECTED_SERVER_IPS" ]] || die "Для неинтерактивной установки задайте NAIVEPROXY_DOMAIN, NAIVEPROXY_PROBE_DOMAIN и NAIVEPROXY_SERVER_IPS"
  fi
  DOMAIN_HOSTNAME="${DOMAIN_HOSTNAME,,}"
  PROBE_DOMAIN="${PROBE_DOMAIN,,}"
  DOMAIN_RE='^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$'
  [[ "$DOMAIN_HOSTNAME" =~ $DOMAIN_RE ]] || die "Некорректный домен подключения: $DOMAIN_HOSTNAME"
  [[ "$PROBE_DOMAIN" =~ $DOMAIN_RE ]] || die "Некорректный probe-домен: $PROBE_DOMAIN"
  [[ "$DOMAIN_HOSTNAME" != "$PROBE_DOMAIN" ]] || die "Домен подключения и probe-домен должны различаться"
  log "Домены приняты: $DOMAIN_HOSTNAME (подключение), $PROBE_DOMAIN (probe). DNS A/AAAA будут проверены до настройки Caddy и сертификатов."
fi

[[ -r /etc/os-release ]] || die "Не удалось определить ОС"
OS_ID=""
OS_PRETTY_NAME=""
while IFS='=' read -r key value; do
 value="${value%\\"}"
 value="${value#\\"}"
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
apt-get update -y
PACKAGES=(ca-certificates curl git build-essential pkg-config libsqlite3-dev openssl iproute2 util-linux passwd)
if [[ "$SKIP_FAIL2BAN" != "1" ]]; then PACKAGES+=(fail2ban); fi
apt-get install -y "${PACKAGES[@]}"
apt-get clean
rm -rf /var/lib/apt/lists/*
BUILD_DIR="$(mktemp -d /var/tmp/naiveproxy-build.XXXXXX)"

if ! command -v go >/dev/null 2>&1 || ! go version 2>/dev/null | grep -Fq "go${GO_VERSION} "; then
 log "Установка Go ${GO_VERSION}"
 mkdir -p "$BUILD_DIR"
chmod 0700 "$BUILD_DIR"
printf "Build directory: %s\n" "$BUILD_DIR" >&2
df -h /var/tmp >&2 || true
if ! curl -fL --retry 3 --retry-all-errors --connect-timeout 20 --show-error "https://go.dev/dl/go${GO_VERSION}.linux-${GO_ARCH}.tar.gz" -o "$BUILD_DIR/go.tar.gz"; then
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
 curl -fsSL https://deb.nodesource.com/setup_22.x -o "$BUILD_DIR/nodesource.sh"
 bash "$BUILD_DIR/nodesource.sh"
 apt-get install -y nodejs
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

log "Предварительная проверка доступности Telegram"
bash scripts/telegram-precheck.sh

log "Проверка и подготовка Go-зависимостей"
go mod tidy

log "Сборка backend"
mkdir -p "$BUILD_DIR/output"
CGO_ENABLED=1 go build -trimpath -ldflags='-s -w' -o "$BUILD_DIR/output/npmgr" ./cmd/npmgr

log "Сборка Caddy с локальным forwardproxy и учётом трафика"
go run github.com/caddyserver/xcaddy/cmd/xcaddy@"${XCADDY_VERSION}" build "${CADDY_VERSION}" --with github.com/caddyserver/forwardproxy=./third_party/forwardproxy --output "$BUILD_DIR/output/caddy"

log "Сборка web UI"
cd "$BUILD_DIR/source/frontend"
npm install --no-audit --no-fund
npm run typecheck
npm run build

log "Подготовка системного пользователя и каталогов"
if ! id naiveproxy >/dev/null 2>&1; then
 useradd --system --home-dir "$DATA_DIR" --shell /usr/sbin/nologin naiveproxy
fi
install -d -o root -g root -m 0755 "$INSTALL_ROOT" "$BIN_DIR"
install -d -o naiveproxy -g naiveproxy -m 0700 "$DATA_DIR" "$DATA_DIR/certificates" "$DATA_DIR/traffic" "$DATA_DIR/caddy-home" "$DATA_DIR/caddy-data" "$DATA_DIR/caddy-config"
install -d -o root -g naiveproxy -m 0750 "$WEB_DIR"
install -d -o root -g root -m 0750 "$CONFIG_DIR"

install -o root -g root -m 0755 "$BUILD_DIR/output/npmgr" "$BIN_DIR/npmgr"
install -o root -g root -m 0755 "$BUILD_DIR/output/caddy" "$BIN_DIR/caddy"
ln -sfn "$BIN_DIR/caddy" /usr/local/bin/caddy
find "$WEB_DIR" -mindepth 1 -maxdepth 1 -exec rm -rf -- {} +
cp -a "$BUILD_DIR/source/frontend/dist/." "$WEB_DIR/"
chown -R root:naiveproxy "$WEB_DIR"
find "$WEB_DIR" -type d -exec chmod 0750 {} +
find "$WEB_DIR" -type f -exec chmod 0640 {} +
chown -R naiveproxy:naiveproxy "$DATA_DIR"
chmod 0700 "$DATA_DIR"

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


log "Установка systemd и Fail2ban конфигураций"
install -o root -g root -m 0644 "$BUILD_DIR/source/systemd/naiveproxy-caddy.service" /etc/systemd/system/naiveproxy-caddy.service
install -o root -g root -m 0644 "$BUILD_DIR/source/systemd/naiveproxy-manager.service" /etc/systemd/system/naiveproxy-manager.service
if [[ "$SKIP_FAIL2BAN" != "1" ]]; then
 install -d -m 0755 /etc/fail2ban/filter.d /etc/fail2ban/jail.d
 install -o root -g root -m 0644 "$BUILD_DIR/source/fail2ban/filter.d/naiveproxy-auth.conf" /etc/fail2ban/filter.d/naiveproxy-auth.conf
 install -o root -g root -m 0644 "$BUILD_DIR/source/fail2ban/filter.d/naiveproxy-admin.conf" /etc/fail2ban/filter.d/naiveproxy-admin.conf
 install -o root -g root -m 0644 "$BUILD_DIR/source/fail2ban/jail.d/naiveproxy.local" /etc/fail2ban/jail.d/naiveproxy.local
fi

log "Проверка портов и остановка предыдущей версии"
systemctl stop naiveproxy-manager.service 2>/dev/null || true
systemctl stop naiveproxy-caddy.service 2>/dev/null || true
for port in 80 443 8787 2019; do
 if ss -H -ltn "sport = :$port" | grep -q .; then die "TCP порт $port уже занят. Остановите конфликтующий сервис и повторите установку."; fi
done
if ss -H -lun "sport = :443" | grep -q .; then die "UDP порт 443 уже занят. Он нужен для HTTP/3/QUIC."; fi

log "Инициализация базы и первичного Caddyfile"
runuser -u naiveproxy -- "$BIN_DIR/npmgr" -db "$DATA_DIR/manager.db" init-db
if [[ "$SKIP_DOMAIN_SETUP" != "1" ]]; then
 runuser -u naiveproxy -- "$BIN_DIR/npmgr" -db "$DATA_DIR/manager.db" domain-add -hostname "$DOMAIN_HOSTNAME" -probe-domain "$PROBE_DOMAIN" -expected-ips "$EXPECTED_SERVER_IPS"
fi
runuser -u naiveproxy -- env PATH="$PATH" "$BIN_DIR/npmgr" -db "$DATA_DIR/manager.db" caddy-config

systemctl daemon-reload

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

systemctl enable --now naiveproxy-caddy.service
systemctl enable --now naiveproxy-manager.service

TOKEN="$(sed -n 's/^NAIVEPROXY_ADMIN_TOKEN=//p' "$CONFIG_DIR/manager.env" | head -n1)"
log "Установка завершена"
printf '\nПанель управления доступна локально на сервере: http://127.0.0.1:8787\n'
printf 'Для доступа с компьютера создайте SSH-туннель:\n  ssh -L 8787:127.0.0.1:8787 USER@SERVER\n'
printf 'Затем откройте http://127.0.0.1:8787 в браузере.\n'
printf '\nАдминистративный токен (сохраните его):\n%s\n' "$TOKEN"
if [[ "$SKIP_DOMAIN_SETUP" == "1" ]]; then
 printf '\nДоменный профиль не создавался (тестовый режим). Добавьте его через панель.\n'
else
 printf '\nДоменный профиль и DNS A/AAAA проверены и сохранены. Создайте пользователя через панель.\n'
fi
printf 'Порты TCP 80/443 и UDP 443 должны быть доступны извне. Установщик не меняет правила firewall.\n'
printf '\nЛоги: journalctl -u naiveproxy-caddy -u naiveproxy-manager -f\n'

  [[ "$DOMAIN_HOSTNAME" =~ $DOMAIN_RE ]] || die "Некорректный домен подключения: $DOMAIN_HOSTNAME"
  [[ "$PROBE_DOMAIN" =~ $DOMAIN_RE ]] || die "Некорректный probe-домен: $PROBE_DOMAIN"
  [[ "$DOMAIN_HOSTNAME" != "$PROBE_DOMAIN" ]] || die "Домен подключения и probe-домен должны различаться"
  log "Домены приняты: $DOMAIN_HOSTNAME (подключение), $PROBE_DOMAIN (probe). DNS A/AAAA будут проверены до настройки Caddy и сертификатов."
fi

[[ -r /etc/os-release ]] || die "Не удалось определить ОС"
OS_ID=""
OS_PRETTY_NAME=""
while IFS='=' read -r key value; do
 value="${value%\"}"
 value="${value#\"}"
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
apt-get update -y
PACKAGES=(ca-certificates curl git build-essential pkg-config libsqlite3-dev openssl iproute2 util-linux passwd)
if [[ "$SKIP_FAIL2BAN" != "1" ]]; then PACKAGES+=(fail2ban); fi
apt-get install -y "${PACKAGES[@]}"
apt-get clean
rm -rf /var/lib/apt/lists/*
BUILD_DIR="$(mktemp -d /var/tmp/naiveproxy-build.XXXXXX)"

if ! command -v go >/dev/null 2>&1 || ! go version 2>/dev/null | grep -Fq "go${GO_VERSION} "; then
 log "Установка Go ${GO_VERSION}"
 mkdir -p "$BUILD_DIR"
chmod 0700 "$BUILD_DIR"
printf "Build directory: %s\n" "$BUILD_DIR" >&2
df -h /var/tmp >&2 || true
if ! curl -fL --retry 3 --retry-all-errors --connect-timeout 20 --show-error "https://go.dev/dl/go${GO_VERSION}.linux-${GO_ARCH}.tar.gz" -o "$BUILD_DIR/go.tar.gz"; then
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
 curl -fsSL https://deb.nodesource.com/setup_22.x -o "$BUILD_DIR/nodesource.sh"
 bash "$BUILD_DIR/nodesource.sh"
 apt-get install -y nodejs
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

log "Предварительная проверка доступности Telegram"
bash scripts/telegram-precheck.sh

log "Проверка и подготовка Go-зависимостей"
go mod tidy

log "Сборка backend"
mkdir -p "$BUILD_DIR/output"
CGO_ENABLED=1 go build -trimpath -ldflags='-s -w' -o "$BUILD_DIR/output/npmgr" ./cmd/npmgr

log "Сборка Caddy с локальным forwardproxy и учётом трафика"
go run github.com/caddyserver/xcaddy/cmd/xcaddy@"${XCADDY_VERSION}" build "${CADDY_VERSION}" --with github.com/caddyserver/forwardproxy=./third_party/forwardproxy --output "$BUILD_DIR/output/caddy"

log "Сборка web UI"
cd "$BUILD_DIR/source/frontend"
npm install --no-audit --no-fund
npm run typecheck
npm run build

log "Подготовка системного пользователя и каталогов"
if ! id naiveproxy >/dev/null 2>&1; then
 useradd --system --home-dir "$DATA_DIR" --shell /usr/sbin/nologin naiveproxy
fi
install -d -o root -g root -m 0755 "$INSTALL_ROOT" "$BIN_DIR"
install -d -o naiveproxy -g naiveproxy -m 0700 "$DATA_DIR" "$DATA_DIR/certificates" "$DATA_DIR/traffic" "$DATA_DIR/caddy-home" "$DATA_DIR/caddy-data" "$DATA_DIR/caddy-config"
install -d -o root -g naiveproxy -m 0750 "$WEB_DIR"
install -d -o root -g root -m 0750 "$CONFIG_DIR"

install -o root -g root -m 0755 "$BUILD_DIR/output/npmgr" "$BIN_DIR/npmgr"
install -o root -g root -m 0755 "$BUILD_DIR/output/caddy" "$BIN_DIR/caddy"
ln -sfn "$BIN_DIR/caddy" /usr/local/bin/caddy
find "$WEB_DIR" -mindepth 1 -maxdepth 1 -exec rm -rf -- {} +
cp -a "$BUILD_DIR/source/frontend/dist/." "$WEB_DIR/"
chown -R root:naiveproxy "$WEB_DIR"
find "$WEB_DIR" -type d -exec chmod 0750 {} +
find "$WEB_DIR" -type f -exec chmod 0640 {} +
chown -R naiveproxy:naiveproxy "$DATA_DIR"
chmod 0700 "$DATA_DIR"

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


log "Установка systemd и Fail2ban конфигураций"
install -o root -g root -m 0644 "$BUILD_DIR/source/systemd/naiveproxy-caddy.service" /etc/systemd/system/naiveproxy-caddy.service
install -o root -g root -m 0644 "$BUILD_DIR/source/systemd/naiveproxy-manager.service" /etc/systemd/system/naiveproxy-manager.service
if [[ "$SKIP_FAIL2BAN" != "1" ]]; then
 install -d -m 0755 /etc/fail2ban/filter.d /etc/fail2ban/jail.d
 install -o root -g root -m 0644 "$BUILD_DIR/source/fail2ban/filter.d/naiveproxy-auth.conf" /etc/fail2ban/filter.d/naiveproxy-auth.conf
 install -o root -g root -m 0644 "$BUILD_DIR/source/fail2ban/filter.d/naiveproxy-admin.conf" /etc/fail2ban/filter.d/naiveproxy-admin.conf
 install -o root -g root -m 0644 "$BUILD_DIR/source/fail2ban/jail.d/naiveproxy.local" /etc/fail2ban/jail.d/naiveproxy.local
fi

log "Проверка портов и остановка предыдущей версии"
systemctl stop naiveproxy-manager.service 2>/dev/null || true
systemctl stop naiveproxy-caddy.service 2>/dev/null || true
for port in 80 443 8787 2019; do
 if ss -H -ltn "sport = :$port" | grep -q .; then die "TCP порт $port уже занят. Остановите конфликтующий сервис и повторите установку."; fi
done
if ss -H -lun "sport = :443" | grep -q .; then die "UDP порт 443 уже занят. Он нужен для HTTP/3/QUIC."; fi

log "Инициализация базы и первичного Caddyfile"
runuser -u naiveproxy -- "$BIN_DIR/npmgr" -db "$DATA_DIR/manager.db" init-db
if [[ "$SKIP_DOMAIN_SETUP" != "1" ]]; then
 runuser -u naiveproxy -- "$BIN_DIR/npmgr" -db "$DATA_DIR/manager.db" domain-add -hostname "$DOMAIN_HOSTNAME" -probe-domain "$PROBE_DOMAIN" -expected-ips "$EXPECTED_SERVER_IPS"
fi
runuser -u naiveproxy -- env PATH="$PATH" "$BIN_DIR/npmgr" -db "$DATA_DIR/manager.db" caddy-config

systemctl daemon-reload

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

systemctl enable --now naiveproxy-caddy.service
systemctl enable --now naiveproxy-manager.service

TOKEN="$(sed -n 's/^NAIVEPROXY_ADMIN_TOKEN=//p' "$CONFIG_DIR/manager.env" | head -n1)"
log "Установка завершена"
printf '\nПанель управления доступна локально на сервере: http://127.0.0.1:8787\n'
printf 'Для доступа с компьютера создайте SSH-туннель:\n  ssh -L 8787:127.0.0.1:8787 USER@SERVER\n'
printf 'Затем откройте http://127.0.0.1:8787 в браузере.\n'
printf '\nАдминистративный токен (сохраните его):\n%s\n' "$TOKEN"
if [[ "$SKIP_DOMAIN_SETUP" == "1" ]]; then
 printf '\nДоменный профиль не создавался (тестовый режим). Добавьте его через панель.\n'
else
 printf '\nДоменный профиль и DNS A/AAAA проверены и сохранены. Создайте пользователя через панель.\n'
fi
printf 'Порты TCP 80/443 и UDP 443 должны быть доступны извне. Установщик не меняет правила firewall.\n'
printf '\nЛоги: journalctl -u naiveproxy-caddy -u naiveproxy-manager -f\n'
