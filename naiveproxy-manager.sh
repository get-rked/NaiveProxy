#!/usr/bin/env bash
set -Eeuo pipefail
IFS=$'\n\t'
umask 077
ORIGINAL_PATH=$PATH
if [[ "${NAIVEPROXY_MANAGER_TEST_MODE:-0}" == '1' || "${NAIVEPROXY_MANAGER_SOURCE_ONLY:-0}" == '1' ]]; then
  PATH="/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin:${ORIGINAL_PATH}"
else
  PATH='/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin'
fi
export PATH

SCRIPT_PATH=$(readlink -f -- "${BASH_SOURCE[0]}")
SCRIPT_DIR=$(dirname -- "$SCRIPT_PATH")

readonly APP_NAME='NaiveProxy Manager'
readonly APP_ID='naiveproxy-manager'
readonly MANAGER_PID=$BASHPID
readonly APP_VERSION='1.0.0'

# Forwardproxy source is maintained in this repository; the commit below identifies its upstream origin.
readonly FORWARDPROXY_UPSTREAM_COMMIT='d62c80d3dd2c706b6b87579844d2397bddd18317'
readonly FORWARDPROXY_DIR='vendor/forwardproxy'
# Immutable repository snapshot containing the adapted, build-tested vendored module.
readonly FORWARDPROXY_SOURCE_REF='bc62a03e1c153a23df98c398902aeeb2b1d5f957'
readonly NAIVE_CLIENT_RELEASE='v150.0.7871.63-1'

# Default secure build: current patched Caddy with the pinned naïve plugin commit.
readonly CADDY_CORE_VERSION='v2.11.4'
readonly GO_VERSION='1.26.5'
readonly GO_AMD64_SHA256='5c2c3b16caefa1d968a94c1daca04a7ca301a496d9b086e17ad77bb81393f053'
readonly GO_ARM64_SHA256='fe4789e92b1f33358680864bbe8704289e7bb5fc207d80623c308935bd696d49'
readonly XCADDY_VERSION='0.4.5'
readonly XCADDY_AMD64_SHA256='2f96dde11b8ecbb7d652c20e05fddbfd2f58c622b464104309eae512406193cf'
readonly XCADDY_ARM64_SHA256='6ecb9665a2d654697fe79c379bff5d90a9e8aa9165d4b63f8cb21614c5e5e323'

readonly SERVICE_NAME='naiveproxy-caddy.service'
readonly SERVICE_USER='naiveproxy'
readonly SERVICE_GROUP='naiveproxy'
readonly PANEL_SERVICE_NAME='naiveproxy-panel.service'
readonly BRIDGE_SERVICE_NAME='naiveproxy-manager-bridge.service'
readonly PANEL_USER='naiveproxy-panel'
readonly PANEL_GROUP='naiveproxy-panel'
readonly PANEL_PORT='8787'
# Explicit special-purpose deny policy. Keep in sync with vendored acl.go;
# includes translation/tunnel prefixes because this VPS requires IPv4.
readonly -a HARDENED_ACL_CIDRS=(
  '0.0.0.0/8'
  '10.0.0.0/8'
  '100.64.0.0/10'
  '127.0.0.0/8'
  '169.254.0.0/16'
  '172.16.0.0/12'
  '192.0.0.0/24'
  '192.0.2.0/24'
  '192.88.99.0/24'
  '192.168.0.0/16'
  '198.18.0.0/15'
  '198.51.100.0/24'
  '203.0.113.0/24'
  '224.0.0.0/4'
  '240.0.0.0/4'
  '255.255.255.255/32'
  '168.63.129.16/32'
  '::/96'
  '::1/128'
  '64:ff9b::/96'
  '64:ff9b:1::/48'
  '100::/64'
  '100:0:0:1::/64'
  '2001::/32'
  '2001:2::/48'
  '2001:10::/28'
  '2001:db8::/32'
  '2002::/16'
  '3fff::/20'
  '5f00::/16'
  'fc00::/7'
  'fe80::/10'
  'fec0::/10'
  'ff00::/8'
)
# Immutable panel source snapshot; advance this ref when publishing panel changes.
# Track the active development branch so panel updates do not require manually advancing a pinned commit.
readonly PANEL_SOURCE_REF='refs/heads/feature/panel-architecture-migration'
readonly UPDATE_SOURCE_SCHEMA=1

INSTALL_ROOT="${NAIVEPROXY_MANAGER_INSTALL_ROOT:-/opt/NaiveProxy}"
CONFIG_DIR="${NAIVEPROXY_MANAGER_CONFIG_DIR:-${INSTALL_ROOT}/config}"
STATE_DIR="${NAIVEPROXY_MANAGER_STATE_DIR:-${INSTALL_ROOT}/data}"
BACKUP_ROOT="${NAIVEPROXY_MANAGER_BACKUP_ROOT:-${INSTALL_ROOT}/backups}"
WEB_ROOT="${NAIVEPROXY_MANAGER_WEB_ROOT:-${INSTALL_ROOT}/www}"
LOG_DIR="${NAIVEPROXY_MANAGER_LOG_DIR:-${INSTALL_ROOT}/logs}"
OUTPUT_DIR="${NAIVEPROXY_MANAGER_OUTPUT_DIR:-${INSTALL_ROOT}/clients}"
CADDY_BIN="${NAIVEPROXY_MANAGER_CADDY_BIN:-${INSTALL_ROOT}/bin/caddy}"
SELF_INSTALL_PATH="${NAIVEPROXY_MANAGER_SELF_PATH:-${INSTALL_ROOT}/bin/naiveproxy-manager}"
MANAGEMENT_COMMAND_PATH="${NAIVEPROXY_MANAGER_MANAGEMENT_PATH:-/usr/local/bin/naiveproxy-manager}"
LEGACY_MANAGEMENT_COMMAND_PATH="${NAIVEPROXY_MANAGER_LEGACY_MANAGEMENT_PATH:-/usr/local/bin/get-naiveproxy}"
ADMIN_RECOVERY_KEY="${CONFIG_DIR}/admin-recovery.pem"
ADMIN_RECOVERY_PUBLIC_KEY="${CONFIG_DIR}/admin-recovery.pub.pem"
ADMIN_RECOVERY_STAGE=""
CLI_DOMAIN_CHANGE=0
CLI_AUDIT_ACTION=''
SERVICE_FILE="${NAIVEPROXY_MANAGER_SERVICE_FILE:-/etc/systemd/system/${SERVICE_NAME}}"
PANEL_STATE_DIR="${NAIVEPROXY_MANAGER_PANEL_STATE_DIR:-${INSTALL_ROOT}/panel-data}"
PANEL_AUTH_DIR="${PANEL_STATE_DIR}/auth"
HISTORY_DIR="${INSTALL_ROOT}/history"
AUDIT_DIR="${INSTALL_ROOT}/audit"
PANEL_BIN="${NAIVEPROXY_MANAGER_PANEL_BIN:-${INSTALL_ROOT}/bin/naiveproxy-panel}"
BRIDGE_BIN="${NAIVEPROXY_MANAGER_BRIDGE_BIN:-${INSTALL_ROOT}/bin/naiveproxy-manager-bridge}"
BRIDGE_SERVICE_FILE="${NAIVEPROXY_MANAGER_BRIDGE_SERVICE_FILE:-/etc/systemd/system/${BRIDGE_SERVICE_NAME}}"
BRIDGE_SOCKET_DIR="/run/naiveproxy-manager-panel"
BRIDGE_SOCKET_PATH="${BRIDGE_SOCKET_DIR}/panel.sock"
PANEL_SERVICE_FILE="${NAIVEPROXY_MANAGER_PANEL_SERVICE_FILE:-/etc/systemd/system/${PANEL_SERVICE_NAME}}"
PANEL_AUTH_FILE="${PANEL_AUTH_DIR}/panel-auth.json"
LOCK_FILE="${NAIVEPROXY_MANAGER_LOCK_FILE:-/run/lock/naiveproxy-manager.lock}"
RUNTIME_DIR="${NAIVEPROXY_MANAGER_RUNTIME_DIR:-/run/naiveproxy-manager}"
BUILD_ROOT="${NAIVEPROXY_MANAGER_BUILD_ROOT:-${INSTALL_ROOT}/.build}"

SETTINGS_FILE="${CONFIG_DIR}/settings.json"
USERS_FILE="${CONFIG_DIR}/users.tsv"
PANEL_STATUS_FILE="${PANEL_STATE_DIR}/panel-status.json"
USER_POLICY_FILE="${CONFIG_DIR}/users-policy.json"
CADDY_CONFIG="${CONFIG_DIR}/Caddyfile"
MANIFEST_FILE="${CONFIG_DIR}/manifest.json"
MANAGED_CERT="${CONFIG_DIR}/tls/fullchain.pem"
MANAGED_KEY="${CONFIG_DIR}/tls/privkey.pem"
TRANSACTION_FILE="${STATE_DIR}/transaction.json"
CADDY_DATA_DIR="${STATE_DIR}/caddy"
USER_USAGE_FILE="${CADDY_DATA_DIR}/user-usage.json"

PREPARED_PANEL_CANDIDATE=''
PREPARED_PANEL_COMMIT=''
PANEL_PREPARATION_STATE='pending'
PREPARED_BRIDGE_CANDIDATE=''
PANEL_AUTH_CANDIDATE=''
PANEL_BASEPATH=''
PANEL_CREDENTIALS_FILE=''
PREPARED_PLAN_FILE=''
PREPARED_USERS_FILE=''
PREPARED_CADDY_FILE=''
PANEL_DECOY_DOMAIN=''
PANEL_DECOY_STAGE_FILE=''
DECOY_ERROR_STAGE=0

SOURCE_ONLY="${NAIVEPROXY_MANAGER_SOURCE_ONLY:-0}"
TEST_MODE="${NAIVEPROXY_MANAGER_TEST_MODE:-0}"
FAILPOINT="${NAIVEPROXY_MANAGER_FAILPOINT:-}"

DOMAIN=''
PROTECTED_SERVER_IPS=''
LISTEN_PORT='443'
TLS_MODE='acme'
ACME_EMAIL=''
SOURCE_CERT_PATH=''
SOURCE_KEY_PATH=''
HTTP3_ENABLED='true'
AUTO_HTTPS_REDIRECTS='true'
DECOY_MODE='static'
DECOY_UPSTREAM=''
DECOY_REDIRECT=''
DECOY_TITLE='Welcome'
PROBE_MODE='fallthrough'
PROBE_SECRET=''
PAC_ENABLED='false'
PAC_PATH=''
HIDE_IP='true'
HIDE_VIA='true'
TARGET_PORTS_MODE='web'
TARGET_PORTS='80 443'
ACL_MODE='hardened'
ACL_PRESET='maximum'
ACL_CUSTOM=''
UPSTREAM_URL=''
DIAL_TIMEOUT='30s'
MAX_IDLE_CONNS='256'
MAX_IDLE_CONNS_PER_HOST='8'
MANAGE_UFW='true'
OPEN_HTTP_PORT='true'
INSTALL_MODE='quick'
SERVER_BUILD_MODE='source_patched'

declare -a USERNAMES=()
declare -a PASSWORDS=()
declare -a FIREWALL_RULES_ADDED=()
declare -a FIREWALL_RULES_REMOVED=()

TRANSACTION_ARMED=0
TRANSACTION_COMMITTED=0
TRANSACTION_SCOPE='full'
ROLLBACK_IN_PROGRESS=0
CURRENT_BACKUP=''
SERVICE_WAS_ACTIVE=0
SERVICE_WAS_ENABLED=0
PANEL_SERVICE_WAS_ACTIVE=0
PANEL_SERVICE_WAS_ENABLED=0
BRIDGE_SERVICE_WAS_ACTIVE=0
BRIDGE_SERVICE_WAS_ENABLED=0
BUILD_SWAP_FILE=''
PREPARED_CANDIDATE=''
LOCK_ACQUIRED=0
RUNTIME_CLAIMED=0
BUILD_CLAIMED=0

if [[ -t 2 && -z "${NO_COLOR:-}" ]]; then
  readonly C_RESET=$'\033[0m'
  readonly C_BLUE=$'\033[1;34m'
  readonly C_GREEN=$'\033[1;32m'
  readonly C_YELLOW=$'\033[1;33m'
  readonly C_RED=$'\033[1;31m'
else
  readonly C_RESET=''
  readonly C_BLUE=''
  readonly C_GREEN=''
  readonly C_YELLOW=''
  readonly C_RED=''
fi

info() {
  printf '%s[INFO]%s %s\n' "$C_BLUE" "$C_RESET" "$*" >&2
}

success() {
  printf '%s[OK]%s %s\n' "$C_GREEN" "$C_RESET" "$*" >&2
}

warn() {
  printf '%s[WARN]%s %s\n' "$C_YELLOW" "$C_RESET" "$*" >&2
}

error() {
  printf '%s[ERROR]%s %s\n' "$C_RED" "$C_RESET" "$*" >&2
}

die() {
  error "$*"
  return 1
}

have() {
  command -v "$1" >/dev/null 2>&1
}

# Caddy CLI checks can run from a systemd bridge or a minimal environment
# without HOME. Use the same managed paths as the actual Caddy service.
# Scope the variables to Caddy only; do not change Go/npm or root's HOME.
caddy_cli() {
  env "HOME=${CADDY_DATA_DIR}" "XDG_DATA_HOME=${CADDY_DATA_DIR}" \
    "XDG_CONFIG_HOME=${CADDY_DATA_DIR}" "$@"
}

caddy_has_forwardproxy() {
  local binary=$1
  local modules
  modules=$(caddy_cli "$binary" list-modules --versions 2>/dev/null) || return 1
  grep -Fq 'http.handlers.forward_proxy' <<<"$modules"
}

# Module presence alone is insufficient: older forwardproxy builds do not
# understand the policy and accounting directives required by managed users.
caddy_has_user_accounting() {
  local binary=$1
  local config
  [[ -x "$binary" ]] || return 1
  ensure_runtime_dir || return 1
  config=$(mktemp "${RUNTIME_DIR}/caddy-accounting-check.XXXXXX") || return 1
  chmod 0600 "$config"
  cat >"$config" <<'CADDY'
:443 {
    route {
        forward_proxy {
            policy_file "/tmp/naiveproxy-policy-check.json"
            usage_file "/tmp/naiveproxy-usage-check.json"
        }
    }
}
CADDY
  if caddy_cli "$binary" adapt --config "$config" --adapter caddyfile >/dev/null 2>&1; then
    rm -f -- "$config"
    return 0
  fi
  rm -f -- "$config"
  return 1
}

find_python() {
  if have python3; then
    printf '%s' 'python3'
  elif have python; then
    printf '%s' 'python'
  else
    return 1
  fi
}

is_test_mode() {
  [[ "$TEST_MODE" == '1' ]]
}

require_root() {
  if (( EUID != 0 )); then
    die 'Запустите программу с правами root или через sudo.'
  fi
}

require_tty() {
  [[ -r /dev/tty && -w /dev/tty ]] || die 'Для интерактивного режима нужен доступный TTY.'
}

is_safe_absolute_path() {
  local value=$1
  [[ "$value" == /* ]] || return 1
  # Bash variables cannot contain NUL; explicitly reject the representable line separators.
  [[ "$value" != *$'\n'* && "$value" != *$'\r'* ]] || return 1
  [[ "$value" != '/' && "$value" != '/etc' && "$value" != '/var' && "$value" != '/usr' ]] || return 1
}

assert_sensitive_file_security() {
  local path=$1
  local label=$2
  [[ -f "$path" && ! -L "$path" ]] || die "Не найден безопасный ${label}: ${path}"
  [[ "$TEST_MODE" == '1' || "$SOURCE_ONLY" == '1' || "$EUID" -ne 0 ]] && return 0

  local uid mode group
  uid=$(stat -c '%u' -- "$path")
  mode=$(stat -c '%a' -- "$path")
  group=$(stat -c '%G' -- "$path")
  [[ "$uid" == '0' ]] || die "${label} должен принадлежать root."
  case "$mode" in
    600) ;;
    640)
      [[ "$group" == 'root' || "$group" == "$SERVICE_GROUP" || "$group" == "$PANEL_GROUP" ]] ||
        die "${label} с правами 0640 принадлежит недопустимой группе."
      ;;
    *) die "${label} должен иметь права 0600 или контролируемые 0640." ;;
  esac
}

assert_runtime_paths() {
  local path
  for path in \
    "$INSTALL_ROOT" "$CONFIG_DIR" "$STATE_DIR" "$BACKUP_ROOT" "$WEB_ROOT" "$LOG_DIR" \
    "$OUTPUT_DIR" "$CADDY_BIN" "$SELF_INSTALL_PATH" "$MANAGEMENT_COMMAND_PATH" "$SERVICE_FILE" \
    "$LOCK_FILE" "$RUNTIME_DIR" "$BUILD_ROOT" "$PANEL_STATE_DIR" "$PANEL_BIN" \
    "$PANEL_SERVICE_FILE" "$PANEL_STATUS_FILE" "$HISTORY_DIR" "$AUDIT_DIR"; do
    is_safe_absolute_path "$path" || die "Небезопасный служебный путь: ${path}"
  done
  # Runtime/build cleanup must never descend into the backup storage.
  local backup_path temp_path
  backup_path=$(realpath -m -- "$BACKUP_ROOT")
  for path in "$RUNTIME_DIR" "$BUILD_ROOT"; do
    temp_path=$(realpath -m -- "$path")
    [[ "$backup_path" != "$temp_path" && "$backup_path" != "$temp_path/"* ]] || die "Резервные копии находятся во временном каталоге: $path"
  done
}

acquire_lock() {
  if is_test_mode; then
    LOCK_ACQUIRED=1
    return 0
  fi
  have flock || die 'Не найдена команда flock.'
  install -d -m 0755 -- "$(dirname "$LOCK_FILE")"
  exec 9>"$LOCK_FILE"
  flock -n 9 || die 'Другой экземпляр менеджера уже выполняется.'
  LOCK_ACQUIRED=1
}

menu() {
  local title=$1
  shift
  local -a options=("$@")
  local answer index

  printf '\n%s\n' "$title" >&2
  for index in "${!options[@]}"; do
    printf '  %d) %s\n' "$((index + 1))" "${options[$index]}" >&2
  done

  while true; do
    printf '> ' >&2
    IFS= read -r answer </dev/tty || die 'Ввод завершён пользователем.'
    if [[ "$answer" =~ ^[0-9]+$ ]] &&
       (( 10#$answer >= 1 && 10#$answer <= ${#options[@]} )); then
      printf '%s' "$((10#$answer))"
      return 0
    fi
    warn "Введите число от 1 до ${#options[@]}."
  done
}

prompt_value() {
  local label=$1
  local default_value=${2:-}
  local answer
  if [[ -n "$default_value" ]]; then
    printf '%s [%s]: ' "$label" "$default_value" >&2
  else
    printf '%s: ' "$label" >&2
  fi
  IFS= read -r answer </dev/tty || die 'Ввод прерван.'
  [[ -n "$answer" ]] || answer=$default_value
  printf '%s' "$answer"
}

prompt_secret() {
  local label=$1
  local first second
  while true; do
    printf '%s: ' "$label" >&2
    IFS= read -rs first </dev/tty || die 'Ввод прерван.'
    printf '\nПовторите значение: ' >&2
    IFS= read -rs second </dev/tty || die 'Ввод прерван.'
    printf '\n' >&2
    [[ "$first" == "$second" ]] || {
      warn 'Значения не совпадают.'
      continue
    }
    [[ -n "$first" ]] || {
      warn 'Пустое значение запрещено.'
      continue
    }
    printf '%s' "$first"
    return 0
  done
}

confirm() {
  local label=$1
  local default_answer=${2:-no}
  local suffix answer
  if [[ "$default_answer" == 'yes' ]]; then
    suffix='[Y/n]'
  else
    suffix='[y/N]'
  fi
  printf '%s %s: ' "$label" "$suffix" >&2
  IFS= read -r answer </dev/tty || die 'Ввод прерван.'
  answer=${answer,,}
  [[ -n "$answer" ]] || answer=$default_answer
  [[ "$answer" == 'y' || "$answer" == 'yes' || "$answer" == 'д' || "$answer" == 'да' ]]
}

is_valid_domain() {
  local value=${1,,}
  (( ${#value} >= 4 && ${#value} <= 253 )) || return 1
  [[ "$value" == *.* ]] || return 1
  [[ "$value" =~ ^[a-z0-9]([a-z0-9.-]*[a-z0-9])?$ ]] || return 1
  [[ "$value" != *..* ]] || return 1
  local label
  local old_ifs=$IFS
  IFS='.'
  read -r -a labels <<<"$value"
  IFS=$old_ifs
  for label in "${labels[@]}"; do
    (( ${#label} >= 1 && ${#label} <= 63 )) || return 1
    [[ "$label" =~ ^[a-z0-9]([a-z0-9-]*[a-z0-9])?$ ]] || return 1
  done
}

is_valid_email_or_empty() {
  local value=$1
  [[ -z "$value" ]] && return 0
  [[ "$value" =~ ^[^[:space:]@]+@[^[:space:]@]+\.[^[:space:]@]+$ ]]
}

is_valid_port() {
  local value=$1
  [[ "$value" =~ ^[0-9]+$ ]] || return 1
  (( 10#$value >= 1 && 10#$value <= 65535 ))
}

is_valid_count() {
  local value=$1
  [[ "$value" =~ ^[0-9]+$ ]] || return 1
  (( 10#$value >= 1 && 10#$value <= 500 ))
}

is_valid_positive_int() {
  local value=$1
  [[ "$value" =~ ^[0-9]+$ ]] || return 1
  (( 10#$value >= 1 && 10#$value <= 1000000 ))
}

is_valid_duration() {
  [[ "$1" =~ ^[1-9][0-9]*(ms|s|m|h)$ ]]
}

is_valid_username() {
  local value=$1
  (( ${#value} >= 1 && ${#value} <= 64 )) || return 1
  [[ "$value" =~ ^[A-Za-z0-9._-]+$ ]]
}

is_valid_password() {
  local value=$1
  (( ${#value} >= 12 && ${#value} <= 128 )) || return 1
  [[ "$value" =~ ^[A-Za-z0-9._~!$()*+,=@%/-]+$ ]]
}

is_valid_url_token() {
  local value=$1
  (( ${#value} >= 8 && ${#value} <= 2048 )) || return 1
  [[ "$value" != *[[:space:]]* && "$value" != *\"* && "$value" != *\\* ]]
}

is_valid_upstream_url() {
  local value=$1
  is_valid_url_token "$value" || return 1
  [[ "$value" =~ ^https:// || "$value" =~ ^http://127\.0\.0\.1: || "$value" =~ ^socks5://127\.0\.0\.1: ]]
}

is_valid_decoy_url() {
  local value=$1
  is_valid_url_token "$value" || return 1
  [[ "$value" != *'@'* ]] || return 1
  [[ "$value" =~ ^https:// ]]
}

is_valid_acl_token() {
  [[ "$1" =~ ^[A-Za-z0-9.*:/_-]+$ ]]
}

normalize_space_list() {
  local value=$1
  local item
  local -a result=()
  value=${value//,/ }
  local old_ifs=$IFS
  IFS=' '
  read -r -a raw_items <<<"$value"
  IFS=$old_ifs
  for item in "${raw_items[@]}"; do
    [[ -n "$item" ]] || continue
    result+=("$item")
  done
  (
    IFS=' '
    printf '%s' "${result[*]}"
  )
}

validate_port_list() {
  local value
  value=$(normalize_space_list "$1")
  [[ -n "$value" ]] || return 1
  local item
  local old_ifs=$IFS
  IFS=' '
  read -r -a items <<<"$value"
  IFS=$old_ifs
  for item in "${items[@]}"; do
    is_valid_port "$item" || return 1
  done
}

validate_acl_list() {
  local value
  value=$(normalize_space_list "$1")
  [[ -n "$value" ]] || return 1
  local item
  local old_ifs=$IFS
  IFS=' '
  read -r -a items <<<"$value"
  IFS=$old_ifs
  for item in "${items[@]}"; do
    is_valid_acl_token "$item" || return 1
  done
}

generate_password() {
  local value
  while true; do
    value=$(openssl rand -base64 36 | tr -dc 'A-Za-z0-9_-' | head -c 32)
    (( ${#value} == 32 )) && {
      printf '%s' "$value"
      return 0
    }
  done
}

generate_secret_label() {
  openssl rand -hex 12
}

username_exists() {
  local needle=$1
  local item
  for item in "${USERNAMES[@]}"; do
    [[ "$item" == "$needle" ]] && return 0
  done
  return 1
}

validate_user_arrays() {
  (( ${#USERNAMES[@]} <= 500 )) || return 1
  (( ${#USERNAMES[@]} == ${#PASSWORDS[@]} )) || return 1
  local index other
  for index in "${!USERNAMES[@]}"; do
    is_valid_username "${USERNAMES[$index]}" || return 1
    is_valid_password "${PASSWORDS[$index]}" || return 1
    for other in "${!USERNAMES[@]}"; do
      (( other <= index )) && continue
      [[ "${USERNAMES[$index]}" != "${USERNAMES[$other]}" ]] || return 1
    done
  done
}

create_generated_users() {
  local count=$1
  local prefix=${2:-user}
  is_valid_count "$count" || die 'Количество пользователей должно быть от 1 до 500.'
  is_valid_username "$prefix" || die 'Недопустимый префикс имени.'
  USERNAMES=()
  PASSWORDS=()
  local width=3 index username
  (( count >= 1000 )) && width=4
  for ((index = 1; index <= count; index++)); do
    printf -v username '%s-%0*d' "$prefix" "$width" "$index"
    is_valid_username "$username" || die "Сгенерировано недопустимое имя: ${username}"
    USERNAMES+=("$username")
    PASSWORDS+=("$(generate_password)")
  done
}

valid_acl_preset() {
  case "$1" in basic|balanced|maximum) return 0 ;; *) return 1 ;; esac
}

acl_preset_ranges() {
  local preset=$1 range
  valid_acl_preset "$preset" || return 1
  for range in "${HARDENED_ACL_CIDRS[@]}"; do
    case "$range" in
      192.0.2.0/24|198.51.100.0/24|203.0.113.0/24|2001:db8::/32|3fff::/20)
        [[ "$preset" != basic ]] || continue ;;
      100::/64|100:0:0:1::/64|2001:10::/28)
        [[ "$preset" == maximum ]] || continue ;;
    esac
    printf '%s\n' "$range"
  done
}

validate_settings() {
  valid_acl_preset "$ACL_PRESET" || { error 'Некорректный пресет ACL.'; return 1; }
  is_valid_domain "$DOMAIN" || die 'Некорректный домен.'
  DOMAIN=${DOMAIN,,}
  is_valid_port "$LISTEN_PORT" || die 'Некорректный порт сервера.'
  [[ "$LISTEN_PORT" == '443' ]] ||
    die 'Naïve forwardproxy должен слушать TCP/443: нестандартный серверный порт не поддерживается upstream-контрактом.'
  [[ "$TLS_MODE" == 'acme' || "$TLS_MODE" == 'existing' ]] || die 'Некорректный режим TLS.'
  is_valid_email_or_empty "$ACME_EMAIL" || die 'Некорректный email ACME.'
  [[ "$HTTP3_ENABLED" == 'true' || "$HTTP3_ENABLED" == 'false' ]] || die 'Некорректный режим HTTP/3.'
  [[ "$AUTO_HTTPS_REDIRECTS" == 'true' || "$AUTO_HTTPS_REDIRECTS" == 'false' ]] || die 'Некорректный режим HTTPS redirect.'
  [[ "$DECOY_MODE" == 'static' || "$DECOY_MODE" == 'reverse_proxy' ||
     "$DECOY_MODE" == 'redirect' || "$DECOY_MODE" == 'respond' ]] || die 'Некорректный режим сайта.'
  if [[ "$DECOY_MODE" == 'reverse_proxy' ]]; then
    is_valid_decoy_url "$DECOY_UPSTREAM" || die 'Некорректный HTTPS URL сайта-прокладки.'
  fi
  if [[ "$DECOY_MODE" == 'redirect' ]]; then
    is_valid_decoy_url "$DECOY_REDIRECT" || die 'Некорректный HTTPS URL перенаправления.'
  fi
  (( ${#DECOY_TITLE} >= 1 && ${#DECOY_TITLE} <= 80 )) || die 'Заголовок сайта должен содержать 1–80 символов.'
  [[ "$DECOY_TITLE" != *$'\n'* && "$DECOY_TITLE" != *$'\r'* ]] || die 'Недопустимый заголовок сайта.'
  [[ "$PROBE_MODE" == 'secret_domain' ]] || die 'Для этой сборки требуется отдельный probe-домен.'
  is_valid_domain "$PROBE_SECRET" || die 'Некорректный домен probe.'
  [[ "${DOMAIN,,}" != "${PROBE_SECRET,,}" ]] || die 'Домен прокси и домен probe должны различаться.'
  [[ "$PAC_ENABLED" == 'true' || "$PAC_ENABLED" == 'false' ]] || die 'Некорректный режим PAC.'
  if [[ "$PAC_ENABLED" == 'true' ]]; then
    [[ "$PAC_PATH" =~ ^/[A-Za-z0-9._/-]{8,128}\.pac$ && "$PAC_PATH" != *..* ]] ||
      die 'Некорректный секретный PAC path.'
  fi
  [[ "$HIDE_IP" == 'true' || "$HIDE_IP" == 'false' ]] || die 'Некорректный hide_ip.'
  [[ "$HIDE_VIA" == 'true' || "$HIDE_VIA" == 'false' ]] || die 'Некорректный hide_via.'
  [[ "$TARGET_PORTS_MODE" == 'web' || "$TARGET_PORTS_MODE" == 'common' ||
     "$TARGET_PORTS_MODE" == 'custom' || "$TARGET_PORTS_MODE" == 'unrestricted' ]] ||
    die 'Некорректный режим портов назначения.'
  if [[ "$TARGET_PORTS_MODE" != 'unrestricted' ]]; then
    validate_port_list "$TARGET_PORTS" || die 'Некорректный список портов назначения.'
    TARGET_PORTS=$(normalize_space_list "$TARGET_PORTS")
  fi
  [[ "$ACL_MODE" == 'plugin_default' || "$ACL_MODE" == 'hardened' ||
     "$ACL_MODE" == 'custom_deny' || "$ACL_MODE" == 'allowlist' ]] ||
    die 'Некорректный режим ACL.'
  if [[ "$ACL_MODE" == 'custom_deny' || "$ACL_MODE" == 'allowlist' ]]; then
    validate_acl_list "$ACL_CUSTOM" || die 'Некорректный список ACL.'
    ACL_CUSTOM=$(normalize_space_list "$ACL_CUSTOM")
  fi
  if [[ -n "$UPSTREAM_URL" ]]; then
    die 'Upstream hop отключён в упрощённой сборке: он не позволяет гарантировать обязательный hardened ACL.'
  fi
  is_valid_duration "$DIAL_TIMEOUT" || die 'Некорректный dial timeout.'
  is_valid_positive_int "$MAX_IDLE_CONNS" || die 'Некорректный max_idle_conns.'
  is_valid_positive_int "$MAX_IDLE_CONNS_PER_HOST" || die 'Некорректный max_idle_conns_per_host.'
  [[ "$MANAGE_UFW" == 'true' || "$MANAGE_UFW" == 'false' ]] || die 'Некорректный режим UFW.'
  [[ "$OPEN_HTTP_PORT" == 'true' || "$OPEN_HTTP_PORT" == 'false' ]] || die 'Некорректный режим TCP/80.'
  [[ "$SERVER_BUILD_MODE" == 'source_patched' ]] ||
    die 'Некорректный режим сборки Caddy.'
  if [[ "$TLS_MODE" == 'existing' ]]; then
    is_safe_absolute_path "$SOURCE_CERT_PATH" || die 'Некорректный путь сертификата.'
    is_safe_absolute_path "$SOURCE_KEY_PATH" || die 'Некорректный путь ключа.'
  fi
}

maybe_fail() {
  local point=$1
  [[ -z "$FAILPOINT" || "$FAILPOINT" != "$point" ]] || die "Активирован тестовый failpoint: ${point}"
}

print_banner() {
  printf '\n%s %s\n' "$APP_NAME" "$APP_VERSION" >&2
  printf '%s\n' 'Установка и сопровождение NaiveProxy на Ubuntu Server.' >&2
  printf '%s\n\n' 'Важно: используемый модуль forwardproxy имеет экспериментальный статус.' >&2
}

write_plan_json() {
  local target=$1
  local python_bin
  python_bin=$(find_python) || die 'Для сериализации настроек нужен Python 3.'

  printf '%s\0' \
    "$DOMAIN" "$LISTEN_PORT" "$TLS_MODE" "$ACME_EMAIL" \
    "$HTTP3_ENABLED" "$AUTO_HTTPS_REDIRECTS" \
    "$DECOY_MODE" "$DECOY_UPSTREAM" "$DECOY_REDIRECT" "$DECOY_TITLE" \
    "$PROBE_MODE" "$PROBE_SECRET" "$PAC_ENABLED" "$PAC_PATH" \
    "$HIDE_IP" "$HIDE_VIA" "$TARGET_PORTS_MODE" "$TARGET_PORTS" \
    "$ACL_MODE" "$ACL_CUSTOM" "$UPSTREAM_URL" "$DIAL_TIMEOUT" \
    "$MAX_IDLE_CONNS" "$MAX_IDLE_CONNS_PER_HOST" \
    "$MANAGE_UFW" "$OPEN_HTTP_PORT" "$INSTALL_MODE" "$SERVER_BUILD_MODE" "$PROTECTED_SERVER_IPS" "$ACL_PRESET" |
    "$python_bin" -c '
import ipaddress
import json
import sys

raw = sys.stdin.buffer.read().split(b"\0")
if raw and raw[-1] == b"":
    raw.pop()
values = [item.decode("utf-8") for item in raw]
keys = [
    "domain", "listen_port", "tls_mode", "acme_email",
    "http3_enabled", "auto_https_redirects",
    "decoy_mode", "decoy_upstream", "decoy_redirect", "decoy_title",
    "probe_mode", "probe_secret", "pac_enabled", "pac_path",
    "hide_ip", "hide_via", "target_ports_mode", "target_ports",
    "acl_mode", "acl_custom", "upstream_url", "dial_timeout",
    "max_idle_conns", "max_idle_conns_per_host",
    "manage_ufw", "open_http_port", "install_mode",
    "server_build_mode", "protected_server_ips", "acl_preset",
]
if len(values) != len(keys):
    raise SystemExit(f"expected {len(keys)} values, got {len(values)}")
v = dict(zip(keys, values))
as_bool = lambda name: v[name] == "true"
document = {
    "schema_version": 1,
    "manager_version": "'"$APP_VERSION"'",
    "server": {
        "domain": v["domain"],
        "listen_port": int(v["listen_port"]),
        "http3": as_bool("http3_enabled"),
        "auto_https_redirects": as_bool("auto_https_redirects"),
        "protected_addresses": [str(ipaddress.ip_address(item)) for item in v["protected_server_ips"].split()],
    },
    "tls": {
        "mode": v["tls_mode"],
        "acme_email": v["acme_email"],
        "certificate": "'"$MANAGED_CERT"'" if v["tls_mode"] == "existing" else "",
        "private_key": "'"$MANAGED_KEY"'" if v["tls_mode"] == "existing" else "",
    },
    "decoy": {
        "mode": v["decoy_mode"],
        "upstream": v["decoy_upstream"],
        "redirect": v["decoy_redirect"],
        "title": v["decoy_title"],
        "root": "'"$WEB_ROOT"'",
    },
    "privacy": {
        "probe_mode": v["probe_mode"],
        "probe_secret": v["probe_secret"],
        "hide_ip": as_bool("hide_ip"),
        "hide_via": as_bool("hide_via"),
        "exclude_activity_error_log": True,
    },
    "pac": {
        "enabled": as_bool("pac_enabled"),
        "path": v["pac_path"],
    },
    "egress": {
        "target_ports_mode": v["target_ports_mode"],
        "target_ports": [int(item) for item in v["target_ports"].split()] if v["target_ports"] else [],
        "acl_mode": v["acl_mode"],
        "acl_preset": v["acl_preset"],
        "acl_custom": v["acl_custom"].split() if v["acl_custom"] else [],
        "upstream": v["upstream_url"],
        "dial_timeout": v["dial_timeout"],
        "max_idle_conns": int(v["max_idle_conns"]),
        "max_idle_conns_per_host": int(v["max_idle_conns_per_host"]),
    },
    "firewall": {
        "manage_ufw": as_bool("manage_ufw"),
        "open_http_port": as_bool("open_http_port"),
    },
    "install_mode": v["install_mode"],
    "server_build_mode": v["server_build_mode"],
    "upstream_versions": {
        "caddy_core": "'"$CADDY_CORE_VERSION"'",
        "server_release": "'"$CADDY_CORE_VERSION"'",
        "vendored_forwardproxy_upstream_commit": "'"$FORWARDPROXY_UPSTREAM_COMMIT"'",
        "recommended_client_release": "'"$NAIVE_CLIENT_RELEASE"'",
    },
}
json.dump(document, sys.stdout, ensure_ascii=False, indent=2, sort_keys=True)
sys.stdout.write("\n")
' >"$target"
  chmod 0600 "$target"
}

load_settings() {
  local source=${1:-$SETTINGS_FILE}
  assert_sensitive_file_security "$source" 'settings.json'
  local python_bin
  python_bin=$(find_python) || die 'Для чтения настроек нужен Python 3.'
  local -a values=()
  mapfile -d '' -t values < <(
    "$python_bin" -c '
import ipaddress
import json
import sys

with open(sys.argv[1], "r", encoding="utf-8") as fh:
    d = json.load(fh)
if d.get("schema_version") != 1:
    raise SystemExit("unsupported settings schema")

def boolean(path, value):
    if type(value) is not bool:
        raise SystemExit(f"{path} must be a JSON boolean")
    return "true" if value else "false"

protected = d["server"].get("protected_addresses", [])
if type(protected) is not list or len(protected) > 2 or any(type(v) is not str or "%" in v for v in protected):
    raise SystemExit("invalid protected server addresses")
protected = [str(ipaddress.ip_address(v)) for v in protected]
fields = [
    d["server"]["domain"],
    str(d["server"]["listen_port"]),
    d["tls"]["mode"],
    d["tls"].get("acme_email", ""),
    d["tls"].get("certificate", ""),
    d["tls"].get("private_key", ""),
    boolean("server.http3", d["server"]["http3"]),
    boolean("server.auto_https_redirects", d["server"]["auto_https_redirects"]),
    d["decoy"]["mode"],
    d["decoy"].get("upstream", ""),
    d["decoy"].get("redirect", ""),
    d["decoy"].get("title", "Welcome"),
    d["privacy"]["probe_mode"],
    d["privacy"].get("probe_secret", ""),
    boolean("pac.enabled", d["pac"]["enabled"]),
    d["pac"].get("path", ""),
    boolean("privacy.hide_ip", d["privacy"]["hide_ip"]),
    boolean("privacy.hide_via", d["privacy"]["hide_via"]),
    d["egress"]["target_ports_mode"],
    " ".join(str(v) for v in d["egress"].get("target_ports", [])),
    d["egress"]["acl_mode"],
    " ".join(d["egress"].get("acl_custom", [])),
    d["egress"].get("upstream", ""),
    d["egress"]["dial_timeout"],
    str(d["egress"]["max_idle_conns"]),
    str(d["egress"]["max_idle_conns_per_host"]),
    boolean("firewall.manage_ufw", d["firewall"]["manage_ufw"]),
    boolean("firewall.open_http_port", d["firewall"]["open_http_port"]),
    d.get("install_mode", "guided"),
    d.get("server_build_mode", "source_patched"),
    " ".join(protected),
    d["egress"].get("acl_preset", "maximum"),
]
for field in fields:
    sys.stdout.buffer.write(str(field).encode("utf-8") + b"\0")
' "$source"
  )
  (( ${#values[@]} == 32 )) || { error 'settings.json имеет неполный контракт.'; return 1; }
  DOMAIN=${values[0]}
  LISTEN_PORT=${values[1]}
  TLS_MODE=${values[2]}
  ACME_EMAIL=${values[3]}
  SOURCE_CERT_PATH=${values[4]}
  SOURCE_KEY_PATH=${values[5]}
  HTTP3_ENABLED=${values[6]}
  AUTO_HTTPS_REDIRECTS=${values[7]}
  DECOY_MODE=${values[8]}
  DECOY_UPSTREAM=${values[9]}
  DECOY_REDIRECT=${values[10]}
  DECOY_TITLE=${values[11]}
  PROBE_MODE=${values[12]}
  PROBE_SECRET=${values[13]}
  PAC_ENABLED=${values[14]}
  PAC_PATH=${values[15]}
  HIDE_IP=${values[16]}
  HIDE_VIA=${values[17]}
  TARGET_PORTS_MODE=${values[18]}
  TARGET_PORTS=${values[19]}
  ACL_MODE=${values[20]}
  ACL_CUSTOM=${values[21]}
  UPSTREAM_URL=${values[22]}
  DIAL_TIMEOUT=${values[23]}
  MAX_IDLE_CONNS=${values[24]}
  MAX_IDLE_CONNS_PER_HOST=${values[25]}
  MANAGE_UFW=${values[26]}
  OPEN_HTTP_PORT=${values[27]}
  INSTALL_MODE=${values[28]}
  SERVER_BUILD_MODE=${values[29]}
  PROTECTED_SERVER_IPS=${values[30]}
  ACL_PRESET=${values[31]}
  # Migrate legacy manifests: builds now always use the repository-local module.
  if [[ "$SERVER_BUILD_MODE" == 'upstream_prebuilt' ]]; then
    SERVER_BUILD_MODE='source_patched'
  fi
  if [[ "$TLS_MODE" == 'existing' ]]; then
    [[ -n "$SOURCE_CERT_PATH" && -n "$SOURCE_KEY_PATH" ]] ||
      die 'Для existing TLS settings.json должен содержать certificate и private_key.'
  else
    SOURCE_CERT_PATH=''
    SOURCE_KEY_PATH=''
  fi
  validate_settings
}

write_users_file() {
  local target=$1
  validate_user_arrays || die 'Невалидный набор пользователей.'
  : >"$target"
  chmod 0600 "$target"
  local index
  for index in "${!USERNAMES[@]}"; do
    printf '%s\t%s\n' "${USERNAMES[$index]}" "${PASSWORDS[$index]}" >>"$target"
  done
}

load_users() {
  local source=${1:-$USERS_FILE}
  assert_sensitive_file_security "$source" 'users.tsv'
  USERNAMES=()
  PASSWORDS=()
  local username password extra
  while IFS=$'\t' read -r username password extra; do
    username=${username%$'\r'}
    password=${password%$'\r'}
    extra=${extra%$'\r'}
    [[ -n "$username" ]] || continue
    [[ -z "${extra:-}" ]] || die 'users.tsv содержит лишние поля.'
    USERNAMES+=("$username")
    PASSWORDS+=("$password")
  done <"$source"
  validate_user_arrays || die 'users.tsv не прошёл валидацию.'
}

render_caddyfile() {
  local plan_file=$1
  local users_file=$2
  local panel_basepath=${3:-}
  local python_bin preset ranges
  local -a selected_ranges
  python_bin=$(find_python) || return 1
  preset=$("$python_bin" -c 'import json,sys; print(json.load(open(sys.argv[1]))["egress"].get("acl_preset","maximum"))' "$plan_file") || return 1
  ranges=$(acl_preset_ranges "$preset") || { error 'Некорректный пресет ACL.'; return 1; }
  mapfile -t selected_ranges <<<"$ranges"
  "$python_bin" - "$plan_file" "$users_file" "$panel_basepath" "$USER_POLICY_FILE" "$USER_USAGE_FILE" "$CONFIG_DIR/decoys" "$PANEL_DECOY_DOMAIN" "$PANEL_DECOY_STAGE_FILE" "$preset" "${selected_ranges[@]}" <<'PY'
import ipaddress
import json
import re
import sys

plan_path, users_path, panel_basepath, policy_path, usage_path, decoys_path, staged_domain, staged_html = sys.argv[1:9]
acl_preset = sys.argv[9]
hardened_denies = sys.argv[10:]
if not hardened_denies:
    raise SystemExit("missing mandatory hardened ACL")
if panel_basepath and not re.fullmatch(r"[A-Za-z0-9_-]{32,64}", panel_basepath):
    raise SystemExit("invalid panel base path")
with open(plan_path, "r", encoding="utf-8") as fh:
    plan = json.load(fh)

users = []
with open(users_path, "r", encoding="utf-8") as fh:
    for raw in fh:
        raw = raw.rstrip("\r\n")
        if not raw:
            continue
        username, password = raw.split("\t")
        users.append((username, password))

def q(value):
    return json.dumps(str(value), ensure_ascii=False)

server = plan["server"]
tls = plan["tls"]
decoy = plan["decoy"]
privacy = plan["privacy"]
pac = plan["pac"]
egress = plan["egress"]

protocols = "h1 h2 h3" if server["http3"] else "h1 h2"
lines = [
    "{",
    "    order forward_proxy first",
    "    admin off",
    "    servers {",
    f"        protocols {protocols}",
    "    }",
]
if not server["auto_https_redirects"]:
    lines.append("    auto_https disable_redirects")
if privacy.get("exclude_activity_error_log", True):
    lines.extend([
        "    log {",
        "        exclude http.log.error",
        "        exclude http.handlers.forward_proxy",
        "    }",
    ])
lines.extend([
    "}",
    "",
    f":443, {', '.join([server['domain']] + ([privacy['probe_secret']] if privacy.get('probe_secret') else []))} {{",
    "    encode zstd gzip",
])
if tls["mode"] == "existing":
    lines.append(f"    tls {q(tls['certificate'])} {q(tls['private_key'])}")
elif tls.get("acme_email"):
    lines.append(f"    tls {q(tls['acme_email'])}")

lines.extend([
    "",
    "    route {",
])
if panel_basepath:
    prefix = "/" + panel_basepath
    lines.extend([
        f"        handle {q(prefix)} {{",
        f"            redir {q(prefix + '/')} 308",
        "        }",
        f"        handle_path {q(prefix + '/*')} {{",
        "            reverse_proxy 127.0.0.1:8787 {",
        "                header_up X-Real-IP {remote_host}",
        "            }",
        "        }",
        "",
    ])
# Per-DNS-record HTML decoys are served from isolated read-only directories.
from pathlib import Path
decoy_root = Path(decoys_path)
allowed_decoy_domains = {server['domain'], privacy.get('probe_secret', '')}
decoy_dirs = {}
if decoy_root.is_dir() and not decoy_root.is_symlink():
    for directory in decoy_root.iterdir():
        if not re.fullmatch(r"[a-z0-9](?:[a-z0-9.-]{0,251}[a-z0-9])?", directory.name) or directory.is_symlink() or not directory.is_dir():
            raise SystemExit("invalid decoy site directory")
        if directory.name in allowed_decoy_domains:
            decoy_dirs[directory.name] = directory
if staged_domain and staged_html:
    if staged_domain not in allowed_decoy_domains:
        raise SystemExit("staged decoy domain is not configured")
    if not re.fullmatch(r"[a-z0-9](?:[a-z0-9.-]{0,251}[a-z0-9])?", staged_domain):
        raise SystemExit("invalid staged decoy domain")
    decoy_dirs[staged_domain] = decoy_root / staged_domain
# The decoy shares the panel's hostname; isolate it with an opaque origin.
def decoy_security_headers():
    return [
        "            header {",
        "                >Content-Security-Policy " + q("sandbox; default-src 'none'; script-src 'none'; connect-src 'none'; style-src 'unsafe-inline' https:; img-src * data: blob:; font-src data: https:; media-src data: https:; object-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"),
        '                >X-Content-Type-Options "nosniff"',
        '                >Referrer-Policy "no-referrer"',
        '                >X-Frame-Options "DENY"',
        '                >Cache-Control "no-store"',
        "            }",
    ]

for index, (domain, directory) in enumerate(sorted(decoy_dirs.items())):
    page = directory / "index.html"
    if directory.exists() and (directory.is_symlink() or not directory.is_dir()):
        raise SystemExit("invalid decoy site directory")
    if page.exists() and (page.is_symlink() or not page.is_file()):
        raise SystemExit("invalid decoy HTML file")
    if page.exists() and page.stat().st_size > 2 * 1024 * 1024:
        raise SystemExit("decoy HTML exceeds size limit")
    if not page.exists() and not (staged_domain == domain and staged_html):
        continue
    lines.extend([
        f"        @decoy_site_{index} {{",
        f"            host {domain}",
        "            not method CONNECT",
        "        }",
        f"        handle @decoy_site_{index} {{",
        f"            root * {q(str(directory))}",
    ] + decoy_security_headers() + [
        "            file_server",
        "        }",
    ])


if users:
    lines.append("        forward_proxy {")
    lines.append(f"            policy_file {q(policy_path)}")
    lines.append(f"            usage_file {q(usage_path)}")
    for username, password in users:
        lines.append(f"            basic_auth {q(username)} {q(password)}")
    if privacy["hide_ip"]:
        lines.append("            hide_ip")
    if privacy["hide_via"]:
        lines.append("            hide_via")
    lines.append(f"            probe_resistance {q(privacy['probe_secret'])}")
    if pac["enabled"]:
        lines.append(f"            serve_pac {q(pac['path'])}")

    if egress.get("upstream"):
        raise SystemExit("upstream incompatible with mandatory hardened ACL")
    else:
        protected = [server["domain"]] + ([privacy["probe_secret"]] if privacy.get("probe_secret") else [])
        addresses = server.get("protected_addresses", [])
        if type(addresses) is not list or len(addresses) > 2 or any(type(v) is not str or "%" in v for v in addresses):
            raise SystemExit("invalid protected server addresses")
        protected += [str(ipaddress.ip_address(value)) for value in addresses]
        if egress.get("acl_preset", "maximum") != acl_preset:
            raise SystemExit("ACL preset changed while rendering")
        lines.append("            hardened_acl " + " ".join(q(host) for host in protected))
        lines.append("            acl_preset " + acl_preset)
        if egress["target_ports_mode"] != "unrestricted":
            ports = " ".join(str(item) for item in egress["target_ports"])
            lines.append(f"            ports {ports}")
        acl_mode = egress["acl_mode"]
        lines.append("            acl {")
        lines.append("                deny " + " ".join(hardened_denies))
        lines.append("                deny " + " ".join(q(host) for host in protected))
        custom = egress.get("acl_custom", [])
        if acl_mode == "custom_deny" and custom:
            lines.append("                deny " + " ".join(custom))
            lines.append("                allow all")
        elif acl_mode == "allowlist" and custom:
            lines.append("                allow " + " ".join(custom))
            lines.append("                deny all")
        else:
            lines.append("                allow all")
        lines.append("            }")
    lines.extend([
        f"            dial_timeout {egress['dial_timeout']}",
        f"            max_idle_conns {egress['max_idle_conns']}",
        f"            max_idle_conns_per_host {egress['max_idle_conns_per_host']}",
        "        }",
        "",
    ])


mode = decoy["mode"]
if mode == "static":
    lines.extend([line[4:] for line in decoy_security_headers()])
    lines.extend([
        f"        root * {q(decoy['root'])}",
        "        file_server",
    ])
elif mode == "reverse_proxy":
    lines.extend([line[4:] for line in decoy_security_headers()])
    lines.append(f"        reverse_proxy {q(decoy['upstream'])}")
elif mode == "redirect":
    lines.append(f"        redir {q(decoy['redirect'])} 302")
else:
    lines.append('        respond "Not Found" 404')

lines.extend([
    "    }",
    "}",
    "",
])
print("\n".join(lines))
PY
}

stage_client_bundle() {
  local plan_file=$1
  local users_file=$2
  local target_dir=$3
  local python_bin
  python_bin=$(find_python) || die 'Для генерации клиентских файлов нужен Python 3.'
  [[ -d "$target_dir" && ! -L "$target_dir" ]] || die 'Небезопасный staging-каталог клиентов.'

  "$python_bin" - "$plan_file" "$users_file" "$target_dir" <<'PY'
import base64
import hashlib
import json
import os
import pathlib
import shutil
import subprocess
import sys
import urllib.parse

plan_path, users_path, target_value = sys.argv[1:4]
target = pathlib.Path(target_value)
with open(plan_path, "r", encoding="utf-8") as fh:
    plan = json.load(fh)

users = []
with open(users_path, "r", encoding="utf-8") as fh:
    for raw in fh:
        raw = raw.rstrip("\r\n")
        if raw:
            users.append(tuple(raw.split("\t")))

server = plan["server"]
domain = server["domain"]
port = int(server["listen_port"])
http3 = bool(server["http3"])
suffix = "" if port == 443 else f":{port}"

def write_secret(path, content):
    flags = os.O_WRONLY | os.O_CREAT | os.O_EXCL
    if hasattr(os, "O_NOFOLLOW"):
        flags |= os.O_NOFOLLOW
    fd = os.open(path, flags, 0o600)
    with os.fdopen(fd, "w", encoding="utf-8", newline="\n") as fh:
        fh.write(content)

def proxy_url(scheme, username, password):
    user = urllib.parse.quote(username, safe="")
    secret = urllib.parse.quote(password, safe="")
    return f"{scheme}://{user}:{secret}@{domain}{suffix}"

def write_qr(path, value):
    qrencode = shutil.which("qrencode")
    if not qrencode:
        raise SystemExit("qrencode is required to generate client QR codes")
    subprocess.run(
        [qrencode, "-t", "PNG", "-o", str(path), value],
        check=True,
        stdout=subprocess.DEVNULL,
        stderr=subprocess.PIPE,
    )
    os.chmod(path, 0o600)

def shadowrocket_url(username, password):
    payload = f"{username}:{password}@{domain}:{port}".encode("utf-8")
    encoded = base64.b64encode(payload).decode("ascii")
    label = urllib.parse.quote(username, safe="")
    return f"http2://{encoded}?padding=1&uot=2&tfo=1#{label}"

def native_share_url(username, password):
    user = urllib.parse.quote(username, safe="")
    secret = urllib.parse.quote(password, safe="")
    label = urllib.parse.quote(username, safe="")
    return f"naive+https://{user}:{secret}@{domain}:{port}#{label}"

summary = [
    "NaiveProxy Server Manager",
    f"Server: {domain}:{port}",
    f"Recommended native client: {plan['upstream_versions']['recommended_client_release']}",
    "Keep this file private.",
    "",
]

for index, (username, password) in enumerate(users, 1):
    h2_url = proxy_url("https", username, password)
    shadowrocket = shadowrocket_url(username, password)
    native_share = native_share_url(username, password)
    base_name = f"{index:03d}-{username}"
    write_secret(target / f"naive-{base_name}.uri", native_share + "\n")
    write_secret(target / f"shadowrocket-{base_name}.uri", shadowrocket + "\n")
    write_qr(target / f"naive-{base_name}.png", native_share)
    write_qr(target / f"shadowrocket-{base_name}.png", shadowrocket)
    native_h2 = {
        "listen": "socks://127.0.0.1:1080",
        "proxy": h2_url,
    }
    write_secret(
        target / f"native-{base_name}-h2.json",
        json.dumps(native_h2, ensure_ascii=False, indent=2) + "\n",
    )
    sing_h2 = {
        "outbounds": [{
            "type": "naive",
            "tag": "naive-h2",
            "server": domain,
            "server_port": port,
            "username": username,
            "password": password,
            "insecure_concurrency": 0,
            "extra_headers": {"User-Agent": "sing-box"},
            "quic": False,
            "tls": {"enabled": True, "server_name": domain},
        }]
    }
    write_secret(
        target / f"sing-box-{base_name}-h2.json",
        json.dumps(sing_h2, ensure_ascii=False, indent=2) + "\n",
    )
    summary.extend([
        f"[{index:03d}] {username}",
        f"Password: {password}",
        f"HTTPS/H2: {h2_url}",
        f"Naive share: {native_share}",
        f"Shadowrocket: {shadowrocket}",
        f"Naive QR: naive-{base_name}.png",
        f"Shadowrocket QR: shadowrocket-{base_name}.png",
    ])
    if http3:
        h3_url = proxy_url("quic", username, password)
        native_h3 = {
            "listen": "socks://127.0.0.1:1080",
            "proxy": h3_url,
        }
        write_secret(
            target / f"native-{base_name}-h3.json",
            json.dumps(native_h3, ensure_ascii=False, indent=2) + "\n",
        )
        sing_h3 = {
            "outbounds": [{
                "type": "naive",
                "tag": "naive-h3",
                "server": domain,
                "server_port": port,
                "username": username,
                "password": password,
                "insecure_concurrency": 0,
                "extra_headers": {"User-Agent": "sing-box"},
                "quic": True,
                "quic_congestion_control": "bbr",
                "tls": {"enabled": True, "server_name": domain},
            }]
        }
        write_secret(
            target / f"sing-box-{base_name}-h3.json",
            json.dumps(sing_h3, ensure_ascii=False, indent=2) + "\n",
        )
        summary.append(f"QUIC/H3: {h3_url}")
    summary.append("")

if plan["pac"]["enabled"]:
    summary.append(f"PAC: https://{domain}{suffix}{plan['pac']['path']}")
    summary.append("")

if not users:
    summary.extend(["No client accounts are configured.", "The proxy handler is disabled until the first user is added."])
write_secret(target / "clients.txt", "\n".join(summary))

report = {
    "schema_version": 1,
    "manager_version": plan["manager_version"],
    "server": server,
    "tls_mode": plan["tls"]["mode"],
    "decoy_mode": plan["decoy"]["mode"],
    "privacy": {
        "probe_mode": plan["privacy"]["probe_mode"],
        "hide_ip": plan["privacy"]["hide_ip"],
        "hide_via": plan["privacy"]["hide_via"],
    },
    "egress": {
        "target_ports_mode": plan["egress"]["target_ports_mode"],
        "acl_mode": plan["egress"]["acl_mode"],
        "upstream_configured": bool(plan["egress"]["upstream"]),
    },
    "user_count": len(users),
    "upstream_versions": plan["upstream_versions"],
}
write_secret(
    target / "install-report.json",
    json.dumps(report, ensure_ascii=False, indent=2, sort_keys=True) + "\n",
)

checksum_lines = []
for path in sorted(target.iterdir()):
    if path.name == "checksums.sha256" or not path.is_file():
        continue
    digest = hashlib.sha256(path.read_bytes()).hexdigest()
    checksum_lines.append(f"{digest}  {path.name}")
write_secret(target / "checksums.sha256", "\n".join(checksum_lines) + "\n")
PY
  find "$target_dir" -type f -exec chmod 0600 {} +
  chmod 0700 "$target_dir"
}

render_static_site() {
  local target_dir=$1
  local title=$2
  local python_bin
  python_bin=$(find_python) || die 'Для генерации сайта нужен Python 3.'
  [[ -d "$target_dir" && ! -L "$target_dir" ]] || die 'Небезопасный каталог сайта.'
  printf '%s\0' "$title" |
    "$python_bin" -c '
import html
import pathlib
import sys

title = sys.stdin.buffer.read().rstrip(b"\0").decode("utf-8")
target = pathlib.Path(sys.argv[1])
safe = html.escape(title)
page = f"""<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width,initial-scale=1">
  <title>{safe}</title>
  <link rel="stylesheet" href="/assets/site.css">
</head>
<body>
  <main>
    <p class="eyebrow">SERVICE STATUS</p>
    <h1>{safe}</h1>
    <p class="lead">The requested service is online. This page is intentionally minimal.</p>
    <a class="button" href="/about.html">Learn more</a>
  </main>
  <script src="/assets/site.js"></script>
</body>
</html>
"""
about = f"""<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>About — {safe}</title><link rel="stylesheet" href="/assets/site.css"></head>
<body><main><p class="eyebrow">ABOUT</p><h1>{safe}</h1>
<p class="lead">A small independent web service.</p><a class="button" href="/">Home</a></main>
<script src="/assets/site.js"></script></body></html>
"""
css = """html{color-scheme:light dark}*{box-sizing:border-box}body{margin:0;min-height:100vh;display:grid;place-items:center;
font-family:Inter,ui-sans-serif,system-ui,sans-serif;background:#0b1020;color:#e8ecff}
main{width:min(760px,calc(100% - 40px));padding:56px;border:1px solid #25304f;border-radius:24px;
background:linear-gradient(145deg,#151d35,#0d1326);box-shadow:0 32px 80px #0008}
.eyebrow{color:#7dd3fc;font-size:.78rem;font-weight:800;letter-spacing:.18em}.lead{max-width:560px;color:#b8c2df;
font-size:1.12rem;line-height:1.7}h1{font-size:clamp(2.4rem,8vw,5.8rem);line-height:.95;margin:.25em 0}
.button{display:inline-block;margin-top:20px;padding:12px 18px;border-radius:999px;background:#7dd3fc;color:#07101d;
font-weight:800;text-decoration:none}@media(max-width:600px){main{padding:32px 24px}}"""
js = """document.documentElement.dataset.ready="true";"""
assets = target / "assets"
assets.mkdir(mode=0o755, exist_ok=True)
assets.chmod(0o755)
for path, content in [
    (target / "index.html", page),
    (target / "about.html", about),
    (assets / "site.css", css),
    (assets / "site.js", js),
]:
    path.write_text(content, encoding="utf-8", newline="\n")
    path.chmod(0o644)
' "$target_dir"
}

check_supported_platform() {
  [[ -r /etc/os-release ]] || die 'Не найден /etc/os-release.'
  # shellcheck disable=SC1091
  source /etc/os-release
  [[ "${ID:-}" == 'ubuntu' ]] || die 'Поддерживается только Ubuntu Server.'
  [[ "${VERSION_ID:-}" == '22.04' || "${VERSION_ID:-}" == '24.04' ]] ||
    die "Поддерживаются Ubuntu 22.04 и 24.04; обнаружена ${VERSION_ID:-unknown}."
  [[ "$(uname -s)" == 'Linux' ]] || die 'Поддерживается только Linux.'
  case "$(uname -m)" in
    x86_64 | aarch64 | arm64) ;;
    *) die "Архитектура $(uname -m) пока не поддерживается." ;;
  esac
  have systemctl || die 'Не найден systemd.'
}

install_dependencies() {
  info 'Устанавливаю проверенные системные зависимости.'
  export DEBIAN_FRONTEND=noninteractive
  apt-get -o DPkg::Lock::Timeout=300 update
  apt-get -o DPkg::Lock::Timeout=300 install -y --no-install-recommends \
    ca-certificates curl dnsutils git iproute2 nftables openssl python3 qrencode tar xz-utils util-linux
  maybe_fail 'dependencies'
}

ensure_runtime_dir() {
  if (( RUNTIME_CLAIMED == 1 )); then
    if [[ -d "$RUNTIME_DIR" && ! -L "$RUNTIME_DIR" &&
          -f "${RUNTIME_DIR}/.owner" && ! -L "${RUNTIME_DIR}/.owner" ]] &&
       grep -Fxq "$APP_ID" "${RUNTIME_DIR}/.owner"; then
      return 0
    fi
    # A subshell or external cleanup may have removed the directory while
    # leaving this shell's inherited claim flag set. Revalidate and recreate.
    RUNTIME_CLAIMED=0
  fi
  (( LOCK_ACQUIRED == 1 )) || die 'Runtime dir нельзя захватывать без глобальной блокировки.'
  [[ ! -L "$RUNTIME_DIR" ]] || die 'Runtime dir является symlink.'
  if [[ -d "$RUNTIME_DIR" ]]; then
    if [[ -f "${RUNTIME_DIR}/.owner" && ! -L "${RUNTIME_DIR}/.owner" ]]; then
      grep -Fxq "$APP_ID" "${RUNTIME_DIR}/.owner" ||
        die 'Каталог временных данных занят другим приложением.'
    else
      # systemd creates RuntimeDirectory before starting the bridge. Adopt
      # that directory only when it is owned by this process, not writable
      # by group/others, and completely empty; never claim unknown contents.
      local runtime_owner runtime_mode runtime_entry
      runtime_owner=$(stat -c '%u' -- "$RUNTIME_DIR") ||
        die 'Не удалось проверить владельца runtime dir.'
      runtime_mode=$(stat -c '%a' -- "$RUNTIME_DIR") ||
        die 'Не удалось проверить права runtime dir.'
      [[ "$runtime_owner" == "$(id -u)" ]] ||
        die 'Runtime dir без ownership marker принадлежит другому пользователю.'
      (( (8#$runtime_mode & 8#022) == 0 )) ||
        die 'Runtime dir без ownership marker доступен для записи другим пользователям.'
      runtime_entry=$(find "$RUNTIME_DIR" -mindepth 1 -maxdepth 1 -print -quit) ||
        die 'Не удалось проверить содержимое runtime dir.'
      [[ -z "$runtime_entry" ]] ||
        die 'Runtime dir без ownership marker содержит неизвестные файлы.'
      (set -o noclobber; printf '%s\n' "$APP_ID" >"${RUNTIME_DIR}/.owner") ||
        die 'Не удалось безопасно создать ownership marker runtime dir.'
      chmod 0600 "${RUNTIME_DIR}/.owner"
    fi
  else
    if [[ "$TEST_MODE" == '1' ]]; then
      # Unit tests run unprivileged; production runtime directories remain
      # root-owned and are created with the stricter ownership below.
      install -d -m 0700 -- "$RUNTIME_DIR"
    else
      install -d -m 0700 -o root -g root -- "$RUNTIME_DIR"
    fi
    (set -o noclobber; printf '%s\n' "$APP_ID" >"${RUNTIME_DIR}/.owner") ||
      die 'Не удалось создать ownership marker runtime dir.'
    chmod 0600 "${RUNTIME_DIR}/.owner"
  fi
  find "$RUNTIME_DIR" -mindepth 1 -maxdepth 1 ! -name '.owner' -exec rm -rf -- {} +
  RUNTIME_CLAIMED=1
}

cleanup_runtime_dir() {
  (( RUNTIME_CLAIMED == 1 )) || return 0
  [[ -d "$RUNTIME_DIR" && ! -L "$RUNTIME_DIR" ]] || return 0
  [[ -f "${RUNTIME_DIR}/.owner" && ! -L "${RUNTIME_DIR}/.owner" ]] ||
    { error 'Runtime ownership marker повреждён; cleanup остановлен.'; return 1; }
  grep -Fxq "$APP_ID" "${RUNTIME_DIR}/.owner" ||
    { error 'Runtime dir больше не принадлежит установщику; cleanup остановлен.'; return 1; }
  find "$RUNTIME_DIR" -mindepth 1 -maxdepth 1 ! -name '.owner' \
    -exec rm -rf -- {} + || return 1
  RUNTIME_CLAIMED=0
}

cleanup_build_area() {
  (( BUILD_CLAIMED == 1 )) || return 0
  if [[ -n "$BUILD_SWAP_FILE" ]]; then
    if [[ "$BUILD_SWAP_FILE" == "${BUILD_ROOT}/"* ]]; then
      if swap_file_is_active "$BUILD_SWAP_FILE"; then
        if ! swapoff "$BUILD_SWAP_FILE" >/dev/null 2>&1; then
          die "Не удалось отключить временный swap ${BUILD_SWAP_FILE}."
          return 1
        fi
      fi
      rm -f -- "$BUILD_SWAP_FILE" || return 1
    fi
    BUILD_SWAP_FILE=''
  fi
  [[ -d "$BUILD_ROOT" && ! -L "$BUILD_ROOT" ]] || return 0
  [[ -f "${BUILD_ROOT}/.owner" && ! -L "${BUILD_ROOT}/.owner" ]] ||
    { error 'Build ownership marker повреждён; cleanup остановлен.'; return 1; }
  grep -Fxq "$APP_ID" "${BUILD_ROOT}/.owner" ||
    { error 'Build root больше не принадлежит установщику; cleanup остановлен.'; return 1; }
  rm -rf --one-file-system -- "$BUILD_ROOT" || return 1
  BUILD_CLAIMED=0
}

ensure_build_root() {
  (( BUILD_CLAIMED == 0 )) || return 0
  (( LOCK_ACQUIRED == 1 )) || die 'Build root нельзя захватывать без глобальной блокировки.'
  [[ ! -L "$INSTALL_ROOT" ]] || die 'Каталог установки является symlink.'
  install -d -m 0755 -o root -g root -- "$INSTALL_ROOT"
  [[ ! -L "$BUILD_ROOT" ]] || die 'Build root является symlink.'
  if [[ -d "$BUILD_ROOT" ]]; then
    [[ -f "${BUILD_ROOT}/.owner" && ! -L "${BUILD_ROOT}/.owner" ]] ||
      die 'Существующий build root не имеет ownership marker.'
    grep -Fxq "$APP_ID" "${BUILD_ROOT}/.owner" ||
      die 'Каталог сборки занят другим приложением.'
  else
    install -d -m 0700 -o root -g root -- "$BUILD_ROOT"
    printf '%s\n' "$APP_ID" >"${BUILD_ROOT}/.owner"
    chmod 0600 "${BUILD_ROOT}/.owner"
  fi
  local stale_swap
  while IFS= read -r -d '' stale_swap; do
    if swap_file_is_active "$stale_swap"; then
      swapoff "$stale_swap" >/dev/null 2>&1 ||
        die "Не удалось отключить оставшийся временный swap ${stale_swap}."
    fi
  done < <(find "$BUILD_ROOT" -mindepth 2 -maxdepth 2 -type f \
    -name 'temporary-build.swap' -print0)
  find "$BUILD_ROOT" -mindepth 1 -maxdepth 1 ! -name '.owner' -exec rm -rf -- {} +
  BUILD_CLAIMED=1
}

swap_file_is_active() {
  local path=$1
  local active
  active=$(swapon --show=NAME --noheadings --raw 2>/dev/null) || return 1
  grep -Fxq "$path" <<<"$active"
}

cleanup_all() {
  local original_status=$?
  # EXIT traps may run in command-substitution subshells. Only the owning
  # manager process may remove shared runtime/build directories.
  [[ "${BASHPID:-0}" == "$MANAGER_PID" ]] || return 0
  local failed=0
  local had_errexit=0
  [[ $- == *e* ]] && had_errexit=1
  set +e
  cleanup_runtime_dir || failed=1
  cleanup_build_area || failed=1
  (( had_errexit == 0 )) || set -e
  (( failed == 0 )) || error 'Не все временные ресурсы удалось очистить; проверьте runtime/build dir и swap.'
  if (( failed != 0 && original_status == 0 )); then
    exit 1
  fi
  exit "$original_status"
}

resolve_public_ipv4() {
  local endpoint value
  for endpoint in \
    'https://api4.ipify.org' \
    'https://ipv4.icanhazip.com' \
    'https://ifconfig.co/ip'; do
    value=$(curl -4fsS --max-time 8 "$endpoint" 2>/dev/null | tr -d '\r\n ' || true)
    if [[ "$value" =~ ^([0-9]{1,3}\.){3}[0-9]{1,3}$ ]]; then
      printf '%s' "$value"
      return 0
    fi
  done
  return 1
}

resolve_public_ipv6() {
  local endpoint value
  for endpoint in 'https://api6.ipify.org' 'https://ipv6.icanhazip.com'; do
    value=$(curl -6fsS --max-time 8 "$endpoint" 2>/dev/null | tr -d '\r\n ' || true)
    if [[ "$value" == *:* ]]; then
      printf '%s' "$value"
      return 0
    fi
  done
  return 1
}

validate_dns() {
  local domain public_v4 public_v6='' python_bin record
  public_v4=$(resolve_public_ipv4) || die 'Не удалось определить публичный IPv4 VPS.'
  for domain in "$DOMAIN" "$PROBE_SECRET"; do
    info "Проверяю DNS для домена ${domain}."
    local -a records_v4=()
    mapfile -t records_v4 < <(dig +short A "$domain" | awk '/^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$/')
    (( ${#records_v4[@]} > 0 )) || die "У домена ${domain} нет A-записи."
    for record in "${records_v4[@]}"; do
      [[ "$record" == "$public_v4" ]] || die "A-запись ${domain} содержит посторонний IPv4 ${record}."
    done
    local -a records_v6=()
    mapfile -t records_v6 < <(dig +short AAAA "$domain" | awk '/:/')
    if (( ${#records_v6[@]} > 0 )); then
      if [[ -z "$public_v6" ]]; then
        public_v6=$(resolve_public_ipv6) || die "У ${domain} есть AAAA-запись, но VPS не имеет рабочего публичного IPv6."
      fi
      python_bin=$(find_python) || die 'Для проверки IPv6 нужен Python 3.'
      if ! "$python_bin" - "$public_v6" "${records_v6[@]}" <<'PY'
import ipaddress
import sys
public = ipaddress.ip_address(sys.argv[1])
records = [ipaddress.ip_address(item) for item in sys.argv[2:]]
raise SystemExit(0 if records and all(item == public for item in records) else 1)
PY
      then
        die "Не все AAAA-записи ${domain} совпадают с публичным IPv6 VPS."
      fi
    fi
  done
  # Keep the verified NAT/public addresses in the managed settings, not
  # merely in volatile DNS. Future Caddy restarts retain the deny policy.
  PROTECTED_SERVER_IPS="$public_v4"
  if [[ -n "$public_v6" ]]; then PROTECTED_SERVER_IPS+=" $public_v6"; fi
  success 'Обе DNS-записи ведут на текущий VPS.'
}
service_is_active() {
  systemctl is-active --quiet "$SERVICE_NAME"
}

service_is_enabled() {
  systemctl is-enabled --quiet "$SERVICE_NAME" 2>/dev/null
}

socket_lines() {
  local protocol=$1
  local port=$2
  if [[ "$protocol" == 'tcp' ]]; then
    ss -H -ltnp | awk -v suffix=":${port}" '$4 ~ suffix"$" {print}'
  else
    ss -H -lunp | awk -v suffix=":${port}" '$4 ~ suffix"$" {print}'
  fi
}

check_port_conflicts() {
  service_is_active && {
    info 'Управляемый сервис уже активен; его listener будет проверен после reload.'
    return 0
  }
  local occupied
  occupied=$(socket_lines tcp 443 || true)
  [[ -z "$occupied" ]] || die 'TCP/443 уже занят сторонним процессом. Установщик не перезаписывает чужой web stack.'
  if [[ "$HTTP3_ENABLED" == 'true' ]]; then
    occupied=$(socket_lines udp 443 || true)
    [[ -z "$occupied" ]] || die 'UDP/443 уже занят сторонним процессом; HTTP/3 нельзя включить безопасно.'
  fi
  if [[ "$OPEN_HTTP_PORT" == 'true' || "$AUTO_HTTPS_REDIRECTS" == 'true' ]]; then
    occupied=$(socket_lines tcp 80 || true)
    [[ -z "$occupied" ]] || die 'TCP/80 уже занят сторонним процессом; ACME/HTTPS redirect могут конфликтовать.'
  fi
}

check_unmanaged_conflicts() {
  if [[ -e "$MANIFEST_FILE" ]]; then
    [[ -f "$MANIFEST_FILE" && ! -L "$MANIFEST_FILE" ]] ||
      die 'Manifest менеджера имеет небезопасный тип.'
    return 0
  fi

  local path
  for path in "$CONFIG_DIR" "$CADDY_BIN" "$SERVICE_FILE" "$WEB_ROOT"; do
    if [[ -e "$path" || -L "$path" ]]; then
      die "Обнаружен неуправляемый конфликт ${path}. Установщик не будет его перезаписывать."
    fi
  done
}

validate_existing_certificate() {
  [[ -f "$SOURCE_CERT_PATH" && -r "$SOURCE_CERT_PATH" ]] || die 'Сертификат не читается.'
  [[ -f "$SOURCE_KEY_PATH" && -r "$SOURCE_KEY_PATH" ]] || die 'Закрытый ключ не читается.'
  openssl x509 -in "$SOURCE_CERT_PATH" -noout >/dev/null 2>&1 || die 'Некорректный PEM-сертификат.'
  openssl pkey -in "$SOURCE_KEY_PATH" -noout >/dev/null 2>&1 || die 'Некорректный закрытый ключ.'
  openssl x509 -in "$SOURCE_CERT_PATH" -checkend 86400 -noout >/dev/null 2>&1 ||
    die 'Сертификат истёк или истечёт менее чем через 24 часа.'
  openssl x509 -in "$SOURCE_CERT_PATH" -checkhost "$DOMAIN" -noout >/dev/null 2>&1 ||
    die "Сертификат не содержит SAN для ${DOMAIN}."
  if [[ -n "$PROBE_SECRET" ]]; then
    openssl x509 -in "$SOURCE_CERT_PATH" -checkhost "$PROBE_SECRET" -noout >/dev/null 2>&1 ||
      die "Сертификат не содержит SAN для ${PROBE_SECRET}."
  fi

  local cert_pub key_pub
  cert_pub=$(mktemp "${RUNTIME_DIR}/cert-pub.XXXXXX")
  key_pub=$(mktemp "${RUNTIME_DIR}/key-pub.XXXXXX")
  openssl x509 -in "$SOURCE_CERT_PATH" -pubkey -noout >"$cert_pub"
  openssl pkey -in "$SOURCE_KEY_PATH" -pubout >"$key_pub"
  cmp -s "$cert_pub" "$key_pub" || die 'Сертификат и закрытый ключ не образуют пару.'
}

verify_download() {
  local path=$1
  local expected=$2
  local actual
  actual=$(sha256sum "$path" | awk '{print $1}')
  [[ "$actual" == "$expected" ]] || die "SHA-256 не совпал для $(basename "$path")."
}

download_file() {
  local url=$1
  local target=$2
  curl -fL --retry 4 --retry-all-errors --connect-timeout 15 \
    --max-time 600 "$url" -o "$target"
}

resolve_forwardproxy_module() {
  local build_dir=$1
  local module_dir="${SCRIPT_DIR}/${FORWARDPROXY_DIR}"
  if [[ -f "${module_dir}/go.mod" && -f "${module_dir}/forwardproxy.go" ]]; then
    FORWARDPROXY_MODULE_DIR=$module_dir
    return 0
  fi

  local archive="${build_dir}/forwardproxy-source.tar.gz"
  local source_root="${build_dir}/forwardproxy-source"
  local source_url="https://codeload.github.com/get-rked/NaiveProxy/tar.gz/${FORWARDPROXY_SOURCE_REF}"
  info "Локальных исходников нет; загружаю закреплённый исходный модуль forwardproxy."
  install -d -m 0700 -- "$source_root"
  download_file "$source_url" "$archive"
  tar -xzf "$archive" -C "$source_root"
  rm -f -- "$archive"

  local manifest_path
  manifest_path=$(find "$source_root" -type f -path "*/${FORWARDPROXY_DIR}/go.mod" -print -quit)
  [[ -n "$manifest_path" ]] ||
    die "В закреплённом архиве не найден ${FORWARDPROXY_DIR}/go.mod."
  module_dir=${manifest_path%/go.mod}
  [[ -f "${module_dir}/forwardproxy.go" ]] ||
    die "В загруженном модуле отсутствует forwardproxy.go."
  FORWARDPROXY_MODULE_DIR=$module_dir
  info "Исходный модуль forwardproxy подготовлен из закреплённого снимка репозитория."
}

prepare_source_built_caddy() {
  local build_dir=$1
  local arch go_arch go_sha xcaddy_sha
  arch=$(uname -m)
  case "$arch" in
    x86_64)
      go_arch='amd64'
      go_sha=$GO_AMD64_SHA256
      xcaddy_sha=$XCADDY_AMD64_SHA256
      ;;
    aarch64 | arm64)
      go_arch='arm64'
      go_sha=$GO_ARM64_SHA256
      xcaddy_sha=$XCADDY_ARM64_SHA256
      ;;
    *) die "Source build не поддерживает архитектуру ${arch}." ;;
  esac

  resolve_forwardproxy_module "$build_dir"
  local module_dir=$FORWARDPROXY_MODULE_DIR

  local go_archive="${build_dir}/go.tar.gz"
  local xcaddy_archive="${build_dir}/xcaddy.tar.gz"
  local go_url="https://go.dev/dl/go${GO_VERSION}.linux-${go_arch}.tar.gz"
  local xcaddy_url="https://github.com/caddyserver/xcaddy/releases/download/v${XCADDY_VERSION}/xcaddy_${XCADDY_VERSION}_linux_${go_arch}.tar.gz"

  info "Загружаю закреплённые Go ${GO_VERSION} и xcaddy ${XCADDY_VERSION}."
  download_file "$go_url" "$go_archive"
  verify_download "$go_archive" "$go_sha"
  download_file "$xcaddy_url" "$xcaddy_archive"
  verify_download "$xcaddy_archive" "$xcaddy_sha"

  install -d -m 0700 -- "${build_dir}/toolchain" "${build_dir}/xcaddy"
  tar -xzf "$go_archive" -C "${build_dir}/toolchain"
  tar -xzf "$xcaddy_archive" -C "${build_dir}/xcaddy"
  rm -f -- "$go_archive" "$xcaddy_archive"
  local go_bin="${build_dir}/toolchain/go/bin/go"
  local xcaddy_bin="${build_dir}/xcaddy/xcaddy"
  [[ -x "$go_bin" && -x "$xcaddy_bin" ]] || die 'Не удалось распаковать toolchain.'

  local available_kib swap_kib total_kib free_kib required_free_kib
  available_kib=$(awk '/MemAvailable:/{print $2}' /proc/meminfo)
  swap_kib=$(awk '/SwapTotal:/{print $2}' /proc/meminfo)
  total_kib=$((available_kib + swap_kib))
  free_kib=$(df -Pk "$BUILD_ROOT" | awk 'NR==2{print $4}')
  if (( total_kib < 1572864 )); then
    required_free_kib=5242880
    (( free_kib >= required_free_kib )) ||
      die 'Недостаточно диска для безопасной сборки на малом объёме RAM (нужно около 5 GiB свободно после распаковки toolchain).'
    BUILD_SWAP_FILE="${build_dir}/temporary-build.swap"
    info 'RAM меньше 1.5 GiB: создаю временный swap 2 GiB только на время сборки.'
    fallocate -l 2G "$BUILD_SWAP_FILE"
    chmod 0600 "$BUILD_SWAP_FILE"
    mkswap "$BUILD_SWAP_FILE" >/dev/null
    swapon "$BUILD_SWAP_FILE"
  else
    required_free_kib=3145728
    (( free_kib >= required_free_kib )) ||
      die 'Недостаточно диска для source build (нужно около 3 GiB свободно после распаковки toolchain).'
  fi

  info "Собираю Caddy ${CADDY_CORE_VERSION} с закреплённым naïve forwardproxy."
  install -d -m 0700 -- "${build_dir}/go-tmp"
  # shellcheck disable=SC2030,SC2031
  (
    cd "$build_dir"
    export GOROOT="${build_dir}/toolchain/go"
    export PATH="${GOROOT}/bin:${PATH}"
    export GOTOOLCHAIN=local
    export GOPATH="${build_dir}/gopath"
    export GOCACHE="${build_dir}/gocache"
    export GOTMPDIR="${build_dir}/go-tmp"
    export CGO_ENABLED=0
    export GOMAXPROCS=1
    export GOFLAGS='-p=1'
    "$xcaddy_bin" build "$CADDY_CORE_VERSION" \
      --output "${build_dir}/caddy-candidate" \
      --with "github.com/caddyserver/forwardproxy=${module_dir}" >&2
  )
  if [[ -n "$BUILD_SWAP_FILE" ]]; then
    swapoff "$BUILD_SWAP_FILE"
    rm -f -- "$BUILD_SWAP_FILE"
    BUILD_SWAP_FILE=''
  fi
  PREPARED_CANDIDATE="${build_dir}/caddy-candidate"
  # Preserve only the candidate and Go toolchain needed by the panel.
  rm -rf --one-file-system -- "${build_dir}/gopath" "${build_dir}/gocache" \
    "${build_dir}/go-tmp" "${build_dir}/xcaddy" "${build_dir}/forwardproxy-source"
}


prepare_candidate_binary() {
  update_progress caddy
  ensure_runtime_dir
  ensure_build_root
  PREPARED_CANDIDATE=''
  local build_dir
  build_dir=$(mktemp -d "${BUILD_ROOT}/build.XXXXXX")
  chmod 0700 "$build_dir"
  prepare_source_built_caddy "$build_dir"
  local candidate=$PREPARED_CANDIDATE
  [[ -x "$candidate" ]] || die 'Кандидат Caddy не создан.'
  caddy_cli "$candidate" version >/dev/null
  caddy_has_forwardproxy "$candidate" ||
    die 'Собранный Caddy не содержит http.handlers.forward_proxy.'
  caddy_has_user_accounting "$candidate" ||
    die 'Собранный Caddy не поддерживает policy_file и usage_file; установка остановлена до замены рабочей версии.'
  grep -Fq "${CADDY_CORE_VERSION#v}" <<<"$(caddy_cli "$candidate" version)" ||
    die 'Версия собранного Caddy не совпадает с закреплённой.'
  maybe_fail 'binary_staged'
}

prepare_panel_binary() {
  PANEL_PREPARATION_STATE='pending'
  PREPARED_PANEL_COMMIT=''
  update_progress panel
  ensure_runtime_dir
  ensure_build_root
  PREPARED_PANEL_CANDIDATE=''
  local build_dir arch go_arch go_sha go_archive go_root go_bin
  local node_arch node_sha node_archive node_root node_bin npm_bin
  local source_archive source_root source_dir frontend_dir
  PREPARED_BRIDGE_CANDIDATE=''
  build_dir=$(mktemp -d "${BUILD_ROOT}/panel-build.XXXXXX")
  chmod 0700 "$build_dir"
  arch=$(uname -m)
  case "$arch" in
    x86_64)
      go_arch='amd64'; go_sha=$GO_AMD64_SHA256
      node_arch='x64'; node_sha='69b09dba5c8dcb05c4e4273a4340db1005abeafe3927efda2bc5b249e80437ec'
      ;;
    aarch64 | arm64)
      go_arch='arm64'; go_sha=$GO_ARM64_SHA256
      node_arch='arm64'; node_sha='08bfbf538bad0e8cbb0269f0173cca28d705874a67a22f60b57d99dc99e30050'
      ;;
    *) die "Сборка панели не поддерживает архитектуру ${arch}." ;;
  esac

  if [[ -n "$PREPARED_CANDIDATE" ]]; then
    go_root="$(dirname "$PREPARED_CANDIDATE")/toolchain/go"
  else
    go_root=''
  fi
  if [[ -x "${go_root}/bin/go" ]]; then
    go_bin="${go_root}/bin/go"
  else
    go_archive="${build_dir}/go.tar.gz"
    download_file "https://go.dev/dl/go${GO_VERSION}.linux-${go_arch}.tar.gz" "$go_archive"
    verify_download "$go_archive" "$go_sha"
    install -d -m 0700 -- "${build_dir}/toolchain"
    tar -xzf "$go_archive" -C "${build_dir}/toolchain"
    rm -f -- "$go_archive"
    go_root="${build_dir}/toolchain/go"
    go_bin="${go_root}/bin/go"
  fi
  [[ -x "$go_bin" ]] || die 'Не удалось подготовить Go toolchain для панели.'

  node_archive="${build_dir}/node.tar.xz"
  node_root="${build_dir}/toolchain/node"
  download_file "https://nodejs.org/dist/v22.14.0/node-v22.14.0-linux-${node_arch}.tar.xz" "$node_archive"
  verify_download "$node_archive" "$node_sha"
  install -d -m 0700 -- "$node_root"
  tar -xJf "$node_archive" --strip-components=1 -C "$node_root"
  rm -f -- "$node_archive"
  node_bin="${node_root}/bin/node"
  npm_bin="${node_root}/bin/npm"
  [[ -x "$node_bin" && -x "$npm_bin" ]] || die 'Не удалось подготовить Node.js toolchain для Vite.'

  source_archive="${build_dir}/naiveproxy-source.tar.gz"
  source_root="${build_dir}/source"
  install -d -m 0700 -- "$source_root"
  # Resolve the selected moving branch once; the archive and installed
  # release metadata refer to the exact same immutable commit.
  local release_ref release_json
  release_ref="${NAIVEPROXY_MANAGER_PINNED_RELEASE:-$PANEL_SOURCE_REF}"
  if [[ "$release_ref" =~ ^[a-f0-9]{40}$ ]]; then
    PREPARED_PANEL_COMMIT=$release_ref
  else
    release_json=$(git ls-remote https://github.com/get-rked/NaiveProxy.git "$release_ref")
    PREPARED_PANEL_COMMIT=${release_json%%$'\t'*}
  fi
  [[ "$PREPARED_PANEL_COMMIT" =~ ^[a-f0-9]{40}$ ]] || die 'Не удалось определить коммит панели.'
  download_file "https://codeload.github.com/get-rked/NaiveProxy/tar.gz/${PREPARED_PANEL_COMMIT}" "$source_archive"
  tar -xzf "$source_archive" -C "$source_root"
  rm -f -- "$source_archive"
  source_dir=$(find "$source_root" -mindepth 2 -maxdepth 2 -type d -name panel -print -quit)
  frontend_dir=$(find "$source_root" -mindepth 2 -maxdepth 2 -type d -name frontend -print -quit)
  [[ -n "$source_dir" && -f "${source_dir}/go.mod" ]] ||
    die 'В закреплённом исходном архиве не найдены файлы панели.'
  [[ -n "$frontend_dir" && -f "${frontend_dir}/package.json" ]] ||
    die 'В закреплённом исходном архиве не найдены исходники Vite frontend.'

  # The compound command is an OR-list: Bash suppresses errexit inside it.
  # Each critical step must explicitly exit the subshell on failure.
  info 'Устанавливаю зависимости frontend.'
  (
    cd "$frontend_dir" || { error 'Не удалось открыть исходники frontend.'; exit 1; }
    env PATH="${node_root}/bin:${ORIGINAL_PATH}" npm_config_cache="${build_dir}/npm-cache" "$node_bin" "$npm_bin" install --no-audit --no-fund --no-progress ||
      { error 'Не удалось установить зависимости frontend.'; exit 1; }
    info 'Проверяю frontend: функциональные тесты (npm test).'
    env PATH="${node_root}/bin:${ORIGINAL_PATH}" npm_config_cache="${build_dir}/npm-cache" "$node_bin" "$npm_bin" test ||
      { error 'Тесты frontend не пройдены. Установка новой версии остановлена.'; exit 1; }
    success 'Тесты frontend пройдены.'
    info 'Проверяю TypeScript и собираю интерфейс через Vite.'
    env PATH="${node_root}/bin:${ORIGINAL_PATH}" npm_config_cache="${build_dir}/npm-cache" "$node_bin" "$npm_bin" run build ||
      { error 'Проверка TypeScript или сборка Vite не пройдена.'; exit 1; }
    success 'TypeScript и сборка Vite проверены.'
  ) || { error 'Проверка frontend завершилась ошибкой; новая версия не установлена.'; return 1; }
  [[ -s "${source_dir}/web/dist/index.html" ]] ||
    { error 'Vite не создал panel/web/dist/index.html.'; return 1; }
  find "${source_dir}/web/dist/assets" -maxdepth 1 -type f \( -name '*.js' -o -name '*.css' \) -size +0c | grep -q . ||
    { error 'Vite не создал JS/CSS assets панели.'; return 1; }

  # Vite assets are already embedded in panel/web/dist. Free the JS toolchain
  # and dependencies before Go compilation and the rollback snapshot.
  rm -rf --one-file-system -- "${frontend_dir}/node_modules" "${build_dir}/npm-cache" "$node_root"
  info 'Подготавливаю зависимости backend и manager bridge.'
  install -d -m 0700 -- "${build_dir}/go-tmp"
  local -a go_env=(
    "GOROOT=${go_root}"
    "PATH=${go_root}/bin:${ORIGINAL_PATH}"
    'GOTOOLCHAIN=local'
    "GOPATH=${build_dir}/gopath"
    "GOCACHE=${build_dir}/gocache"
    "GOTMPDIR=${build_dir}/go-tmp"
    'CGO_ENABLED=0'
    'GOMAXPROCS=1'
    'GOFLAGS=-p=1'
  )
  (
    cd "$source_dir" || { error 'Не удалось открыть исходники backend.'; exit 1; }
    env "${go_env[@]}" "$go_bin" mod tidy ||
      { error 'Не удалось подготовить зависимости backend.'; exit 1; }
    info 'Проверяю backend и manager bridge: Go-тесты всех пакетов без кеша результатов.'
    env "${go_env[@]}" "$go_bin" test ./... -count=1 ||
      { error 'Go-тесты не пройдены. Установка новой версии остановлена.'; exit 1; }
    success 'Go-тесты backend и manager bridge пройдены.'
    info 'Собираю бинарные файлы панели и manager bridge.'
    env "${go_env[@]}" "$go_bin" build -trimpath -ldflags '-s -w' -o "${build_dir}/naiveproxy-panel" . ||
      { error 'Не удалось собрать backend панели.'; exit 1; }
    env "${go_env[@]}" "$go_bin" build -trimpath -ldflags '-s -w' -o "${build_dir}/naiveproxy-manager-bridge" ./cmd/manager-bridge ||
      { error 'Не удалось собрать manager bridge.'; exit 1; }
  ) || { error 'Проверка или сборка backend завершилась ошибкой; новая версия не установлена.'; return 1; }
  PREPARED_PANEL_CANDIDATE="${build_dir}/naiveproxy-panel"
  PREPARED_BRIDGE_CANDIDATE="${build_dir}/naiveproxy-manager-bridge"
  [[ -x "$PREPARED_PANEL_CANDIDATE" && -x "$PREPARED_BRIDGE_CANDIDATE" ]] ||
    { error 'Не удалось собрать бинарные файлы панели и bridge.'; return 1; }
  # Only the two tested binaries (and optional Caddy candidate) are needed
  # from here onward. Remove toolchains, source trees and caches now.
  rm -rf --one-file-system -- "$source_root" "${build_dir}/gopath" \
    "${build_dir}/gocache" "${build_dir}/go-tmp" "${build_dir}/toolchain"
  if [[ -n "$PREPARED_CANDIDATE" ]]; then
    rm -rf --one-file-system -- "$(dirname "$PREPARED_CANDIDATE")/toolchain"
  fi
  PANEL_PREPARATION_STATE='tested'
  success 'Предустановочные тесты и сборка панели завершены успешно; временные кеши удалены.'
}
stage_installed_panel_binary() {
  PANEL_PREPARATION_STATE='pending'
  PREPARED_PANEL_COMMIT=''
  [[ -x "$PANEL_BIN" && ! -L "$PANEL_BIN" ]] ||
    die 'Установленная панель отсутствует; выполните обновление менеджера.'
  [[ -x "$BRIDGE_BIN" && ! -L "$BRIDGE_BIN" ]] ||
    die 'Установленный manager bridge отсутствует; выполните обновление менеджера.'
  PREPARED_PANEL_CANDIDATE=$PANEL_BIN
  PREPARED_BRIDGE_CANDIDATE=$BRIDGE_BIN
  PANEL_PREPARATION_STATE='reused'
}

require_prepared_panel() {
  case "$PANEL_PREPARATION_STATE" in
    tested)
      [[ "$PREPARED_PANEL_COMMIT" =~ ^[a-f0-9]{40}$ &&
         -x "$PREPARED_PANEL_CANDIDATE" && ! -L "$PREPARED_PANEL_CANDIDATE" &&
         -x "$PREPARED_BRIDGE_CANDIDATE" && ! -L "$PREPARED_BRIDGE_CANDIDATE" ]] || return 1 ;;
    reused)
      [[ "${1:-}" == reuse &&
         "$PREPARED_PANEL_CANDIDATE" == "$PANEL_BIN" && -x "$PANEL_BIN" && ! -L "$PANEL_BIN" &&
         "$PREPARED_BRIDGE_CANDIDATE" == "$BRIDGE_BIN" && -x "$BRIDGE_BIN" && ! -L "$BRIDGE_BIN" ]] || return 1 ;;
    *) return 1 ;;
  esac
}

# Restore reserved numeric identities from the last successful uninstall so
# existing root-only archives retain their original file ownership.
saved_service_identity() {
  local name=$1 file="$BACKUP_ROOT/service-identities.tsv"
  [[ -e "$file" || -L "$file" ]] || return 0
  assert_sensitive_file_security "$file" 'резерв служебных UID/GID'
  awk -F '\t' -v name="$name" '$1==name { if ($2 !~ /^[1-9][0-9]*$/ || $3 !~ /^[1-9][0-9]*$/ || ++n>1) exit 2; print $2 "\t" $3 }' "$file"
}

ensure_managed_identity() {
  local user=$1 group=$2 home=$3 comment=$4 saved uid='' gid='' actual
  local -a group_args=() user_args=()
  saved=$(saved_service_identity "$user")
  if [[ -n "$saved" ]]; then
    IFS=$'\t' read -r uid gid <<<"$saved"
    [[ "$uid" =~ ^[1-9][0-9]*$ && "$gid" =~ ^[1-9][0-9]*$ ]] || die 'Повреждён резерв служебных UID/GID.'
  fi
  if getent group "$group" >/dev/null; then
    actual=$(getent group "$group" | cut -d: -f3)
    [[ -z "$gid" || "$actual" == "$gid" ]] || die "GID группы $group изменился; восстановление бэкапов небезопасно."
  else
    if [[ -n "$gid" ]]; then
      if getent group "$gid" >/dev/null; then die "Сохранённый GID $gid занят другой группой."; fi
      group_args=(--gid "$gid")
    fi
    groupadd --system "${group_args[@]}" "$group"
  fi
  if id "$user" >/dev/null 2>&1; then
    [[ -z "$uid" || "$(id -u "$user")" == "$uid" ]] || die "UID $user изменился; восстановление бэкапов небезопасно."
  else
    if [[ -n "$uid" ]]; then
      if getent passwd "$uid" >/dev/null; then die "Сохранённый UID $uid занят другим пользователем."; fi
      user_args=(--uid "$uid")
    fi
    useradd --system "${user_args[@]}" --gid "$group" --home-dir "$home" --no-create-home --shell /usr/sbin/nologin --comment "$comment" "$user"
  fi
}

ensure_service_identity() {
  ensure_managed_identity "$SERVICE_USER" "$SERVICE_GROUP" "$CADDY_DATA_DIR" 'NaiveProxy Caddy service'
}

ensure_panel_identity() {
  ensure_managed_identity "$PANEL_USER" "$PANEL_GROUP" "$PANEL_STATE_DIR" 'NaiveProxy management panel'
  usermod --gid "$PANEL_GROUP" --groups '' "$PANEL_USER"
}

remove_managed_service_identities() {
  local user group home comment record name uid gid gecos actual_home shell group_record group_gid members
  local file="$BACKUP_ROOT/service-identities.tsv" temp
  temp=$(mktemp "$BACKUP_ROOT/.service-identities.XXXXXX")
  chmod 0600 "$temp"
  # Preserve earlier reservations if an account is already absent.
  if [[ -f "$file" && ! -L "$file" ]]; then
    assert_sensitive_file_security "$file" 'резерв служебных UID/GID'
    cp -- "$file" "$temp"
  fi
  for user in "$SERVICE_USER" "$PANEL_USER"; do
    if [[ "$user" == "$SERVICE_USER" ]]; then
      group=$SERVICE_GROUP; home=$CADDY_DATA_DIR; comment='NaiveProxy Caddy service'
    else
      group=$PANEL_GROUP; home=$PANEL_STATE_DIR; comment='NaiveProxy management panel'
    fi
    record=$(getent passwd "$user") || continue
    IFS=: read -r name _ uid gid gecos actual_home shell <<<"$record"
    group_record=$(getent group "$group") || continue
    IFS=: read -r _ _ group_gid members <<<"$group_record"
    if [[ "$name" != "$user" || "$gecos" != "$comment" || "$actual_home" != "$home" || "$shell" != '/usr/sbin/nologin' || "$gid" != "$group_gid" || "$uid" == 0 || "$gid" == 0 ]]; then
      warn "Учётная запись $user не подтверждена как созданная менеджером; оставлена."
      continue
    fi
    # Reserve IDs before userdel. No unrelated home, processes or groups are removed.
    if ! awk -F '\t' -v name="$user" '$1!=name' "$temp" >"$temp.next"; then rm -f -- "$temp" "$temp.next"; return 1; fi
    printf '%s\t%s\t%s\n' "$user" "$uid" "$gid" >>"$temp.next"
    mv -fT -- "$temp.next" "$temp"
    install_file_atomically "$temp" "$file" 0600 root root
    if ! userdel "$user"; then warn "Не удалось удалить служебного пользователя $user."; continue; fi
    if group_record=$(getent group "$group"); then
      IFS=: read -r _ _ group_gid members <<<"$group_record"
      if [[ "$group_gid" == "$gid" && -z "$members" ]] && ! getent passwd | awk -F: -v gid="$gid" '$4==gid {found=1} END{exit !found}'; then
        groupdel "$group" || warn "Не удалось удалить служебную группу $group."
      else warn "Группа $group используется другими учётными записями; оставлена."
      fi
    fi
  done
  rm -f -- "$temp"
}

install_layout() {
  install -d -m 0755 -o root -g root -- "$INSTALL_ROOT"
  chown root:root -- "$INSTALL_ROOT"
  chmod 0755 -- "$INSTALL_ROOT"
  install -d -m 0755 -o root -g root -- "$(dirname "$CADDY_BIN")"
  [[ ! -L "$CONFIG_DIR" ]] || die 'Каталог конфигурации является symlink.'
  install -d -m 0711 -o root -g root -- "$CONFIG_DIR"
  chown root:root "$CONFIG_DIR"
  chmod 0711 "$CONFIG_DIR"
  install -d -m 0750 -o root -g "$SERVICE_GROUP" -- "$STATE_DIR"
  install -d -m 0750 -o "$SERVICE_USER" -g "$SERVICE_GROUP" -- "$CADDY_DATA_DIR" "$LOG_DIR"
  [[ ! -L "$USER_POLICY_FILE" ]] || die "User policy file is a symlink."
  if [[ ! -e "$USER_POLICY_FILE" ]]; then
    local policy_tmp
    policy_tmp=$(mktemp "${STATE_DIR}/.user-policy.XXXXXX")
    printf '{"users":{}}\n' >"$policy_tmp"
    install -m 0640 -o root -g "$SERVICE_GROUP" -- "$policy_tmp" "$USER_POLICY_FILE"
    rm -f -- "$policy_tmp"
  fi
  [[ -f "$USER_POLICY_FILE" && ! -L "$USER_POLICY_FILE" ]] || die "User policy file is unsafe."
  chown root:"$SERVICE_GROUP" "$USER_POLICY_FILE"
  chmod 0640 "$USER_POLICY_FILE"
  install -d -m 0700 -o root -g root -- "$BACKUP_ROOT"
  install -d -m 0755 -o root -g root -- "$WEB_ROOT"
  install -d -m 0700 -o root -g root -- "$OUTPUT_DIR"
  [[ ! -L "$PANEL_STATE_DIR" && ! -L "$PANEL_AUTH_DIR" ]] ||
    die 'Каталог состояния или авторизации панели является symlink.'
  if [[ -e "$PANEL_STATE_DIR" && ! -d "$PANEL_STATE_DIR" ]] ||
     [[ -e "$PANEL_AUTH_DIR" && ! -d "$PANEL_AUTH_DIR" ]]; then
    die 'Путь состояния панели занят не каталогом.'
  fi
  # Persistent client-routing.json and subscriptions.json belong to the bridge.
  # Never recreate this directory or seed default routing during an update.
  install -d -m 0750 -o root -g "$PANEL_GROUP" -- "$PANEL_STATE_DIR"
  chown root:"$PANEL_GROUP" "$PANEL_STATE_DIR"
  chmod 0750 "$PANEL_STATE_DIR"
  install -d -m 0700 -o "$PANEL_USER" -g "$PANEL_GROUP" -- "$PANEL_AUTH_DIR"
  chown "$PANEL_USER:$PANEL_GROUP" "$PANEL_AUTH_DIR"
  chmod 0700 "$PANEL_AUTH_DIR"
  [[ ! -L "$HISTORY_DIR" && ( ! -e "$HISTORY_DIR" || -d "$HISTORY_DIR" ) ]] || die 'Небезопасный каталог истории.'
  install -d -m 0700 -o "$PANEL_USER" -g "$PANEL_GROUP" -- "$HISTORY_DIR"
  [[ ! -L "$AUDIT_DIR" && ( ! -e "$AUDIT_DIR" || -d "$AUDIT_DIR" ) ]] || die 'Небезопасный каталог аудита.'
  install -d -m 0700 -o root -g root -- "$AUDIT_DIR"
}

# Filter only connections initiated by the dedicated Caddy UID. The service
# still needs its localhost panel backend and configured DNS resolvers.
# The separate table is atomically replaced and never flushes other tables.
render_egress_firewall() {
  local target=$1 uid python_bin ranges
  local -a selected_ranges
  ranges=$(acl_preset_ranges "$ACL_PRESET") || return 1
  mapfile -t selected_ranges <<<"$ranges"
  uid=$(id -u "$SERVICE_USER") || return 1
  [[ "$uid" =~ ^[0-9]+$ && "$uid" != 0 ]] || return 1
  python_bin=$(find_python) || return 1
  "$python_bin" - "$uid" "$PANEL_PORT" "${selected_ranges[@]}" >"$target" <<'PY' || return 1
import ipaddress
import pathlib
import sys
uid, panel_port = map(int, sys.argv[1:3])
networks = [ipaddress.ip_network(value) for value in sys.argv[3:]]
print("add table inet naiveproxy_egress")
print("delete table inet naiveproxy_egress")
print("table inet naiveproxy_egress {")
print(" chain output {")
print("  type filter hook output priority filter; policy accept;")
print(f"  meta skuid {uid} jump guard")
print(" }")
print(" chain guard {")
print("  ct direction reply return")
print(f"  ip daddr 127.0.0.1 tcp dport {panel_port} return")
# DNS may use a private resolver (including systemd-resolved on loopback).
# Restrict the exception to the configured resolvers and DNS port.
resolvers = set()
for line in pathlib.Path("/etc/resolv.conf").read_text().splitlines():
    fields = line.split()
    if len(fields) >= 2 and fields[0] == "nameserver":
        try:
            address = ipaddress.ip_address(fields[1].split("%", 1)[0])
        except ValueError:
            continue
        if address.version == 6 and address.ipv4_mapped:
            address = address.ipv4_mapped
        resolvers.add(address)
for address in sorted(resolvers, key=lambda a: (a.version, int(a))):
    family = "ip" if address.version == 4 else "ip6"
    for protocol in ("udp", "tcp"):
        print(f"  {family} daddr {address} {protocol} dport 53 return")
# Dynamic local routes protect public addresses actually assigned to this VPS.
print("  fib daddr type local counter reject")
for network in networks:
    family = "ip" if network.version == 4 else "ip6"
    print(f"  {family} daddr {network} counter reject")
print(" }")
print("}")
PY
  chmod 0600 "$target"
}

render_service_unit() {
  local target=$1
  cat <<EOF >"$target" || return 1
[Unit]
Description=NaiveProxy Caddy forward proxy
Documentation=https://github.com/klzgrad/naiveproxy
After=network-online.target naiveproxy-panel.service nftables.service ufw.service
Wants=network-online.target naiveproxy-panel.service

[Service]
Type=notify
User=${SERVICE_USER}
Group=${SERVICE_GROUP}
Environment=HOME=${CADDY_DATA_DIR}
Environment=XDG_DATA_HOME=${CADDY_DATA_DIR}
Environment=XDG_CONFIG_HOME=${CADDY_DATA_DIR}
ExecStartPre=+/usr/sbin/nft -f ${CONFIG_DIR}/egress.nft
ExecStart=${CADDY_BIN} run --environ --config ${CADDY_CONFIG} --adapter caddyfile
ExecStopPost=-+/usr/sbin/nft delete table inet naiveproxy_egress
TimeoutStopSec=90s
KillMode=control-group
LimitNOFILE=1048576
PrivateTmp=true
PrivateDevices=true
ProtectSystem=strict
ProtectHome=true
ReadWritePaths=${STATE_DIR} ${LOG_DIR}
AmbientCapabilities=CAP_NET_BIND_SERVICE
CapabilityBoundingSet=CAP_NET_BIND_SERVICE
NoNewPrivileges=true
ProtectKernelTunables=true
ProtectKernelModules=true
ProtectControlGroups=true
RestrictAddressFamilies=AF_UNIX AF_INET AF_INET6 AF_NETLINK
RestrictNamespaces=true
LockPersonality=true

[Install]
WantedBy=multi-user.target
EOF
  chmod 0644 "$target"
}

validate_service_unit() {
  local unit=$1
  systemd-analyze verify "$unit" >/dev/null
}

render_panel_service_unit() {
  local target=$1
  cat <<EOF >"$target"
[Unit]
Description=NaiveProxy management panel
After=network.target

[Service]
Type=simple
User=${PANEL_USER}
Group=${PANEL_GROUP}
ExecStart=${PANEL_BIN} -listen 127.0.0.1:${PANEL_PORT} -status-file ${PANEL_STATUS_FILE} -auth-file ${PANEL_AUTH_FILE} -admin-recovery-public-key ${ADMIN_RECOVERY_PUBLIC_KEY} -history-file ${HISTORY_DIR}/history.sqlite
Restart=on-failure
RestartSec=3s
TimeoutStopSec=5s
PrivateTmp=true
PrivateDevices=true
ProtectSystem=strict
ProtectHome=true
ReadOnlyPaths=${PANEL_STATUS_FILE}
ReadWritePaths=${PANEL_AUTH_DIR} ${HISTORY_DIR}
NoNewPrivileges=true
ProtectKernelTunables=true
ProtectKernelModules=true
ProtectControlGroups=true
RestrictAddressFamilies=AF_UNIX AF_INET AF_INET6
RestrictNamespaces=true
RestrictSUIDSGID=true
LockPersonality=true
MemoryDenyWriteExecute=true
ProtectProc=invisible
# System metrics require /proc/stat, /proc/meminfo, /proc/uptime and /proc/net.
ProcSubset=all
SystemCallArchitectures=native
SystemCallFilter=@system-service

[Install]
WantedBy=multi-user.target
EOF
  chmod 0644 "$target"
}

render_bridge_service_unit() {
  local target=$1
  cat <<EOF >"$target"
[Unit]
Description=NaiveProxy privileged management bridge
After=network.target
RequiresMountsFor=${PANEL_STATUS_FILE} ${BACKUP_ROOT}

[Service]
Type=simple
User=root
Group=${PANEL_GROUP}
SupplementaryGroups=${SERVICE_GROUP}
ExecStart=${BRIDGE_BIN} -socket ${BRIDGE_SOCKET_PATH} -status-file ${PANEL_STATUS_FILE} -clients-dir ${OUTPUT_DIR} -subscription-file ${PANEL_STATE_DIR}/subscriptions.json -group ${PANEL_GROUP} -panel-user ${PANEL_USER} -audit-dir ${AUDIT_DIR} -audit-legacy-dir ${CONFIG_DIR} -manager-command ${SELF_INSTALL_PATH} -backup-root ${BACKUP_ROOT} -install-root ${INSTALL_ROOT} -lock-file ${LOCK_FILE} -operation-file /run/lock/naiveproxy-manager-bridge-operations.json -policy-file ${USER_POLICY_FILE} -usage-file ${USER_USAGE_FILE}
Restart=on-failure
RestartSec=2s
TimeoutStopSec=90s
KillMode=control-group
RuntimeDirectory=naiveproxy-manager naiveproxy-manager-panel
# Keep manager staging files alive while systemd restarts the bridge during installation.
RuntimeDirectoryPreserve=restart
RuntimeDirectoryMode=0750
UMask=0007
PrivateTmp=true
PrivateDevices=true
ProtectSystem=strict
ProtectHome=true
ReadWritePaths=${INSTALL_ROOT} ${CONFIG_DIR} ${STATE_DIR} ${BACKUP_ROOT} ${OUTPUT_DIR} ${PANEL_STATE_DIR} /run/lock /etc/systemd/system
InaccessiblePaths=/etc/shadow /etc/gshadow /etc/ssh
NoNewPrivileges=true
ProtectKernelTunables=true
ProtectKernelModules=true
ProtectControlGroups=true
RestrictAddressFamilies=AF_UNIX AF_INET AF_INET6 AF_NETLINK
IPAddressDeny=any
IPAddressAllow=localhost
CapabilityBoundingSet=CAP_CHOWN CAP_DAC_READ_SEARCH CAP_DAC_OVERRIDE
RestrictNamespaces=true
RestrictSUIDSGID=true
LockPersonality=true
MemoryDenyWriteExecute=true
ProtectProc=invisible
ProcSubset=pid
SystemCallArchitectures=native
SystemCallFilter=@system-service

[Install]
WantedBy=multi-user.target
EOF
  chmod 0644 "$target"
}

validate_bridge_service_unit() {
  local unit=$1
  systemd-analyze verify "$unit" >/dev/null
}

validate_panel_service_unit() {
  local unit=$1
  systemd-analyze verify "$unit" >/dev/null
}

safe_remove_managed_target() {
  local target=$1
  local allowed=0 item
  for item in \
    "$CONFIG_DIR" "$CADDY_BIN" "$SERVICE_FILE" "$WEB_ROOT" "$OUTPUT_DIR" \
    "$SELF_INSTALL_PATH" "$MANAGEMENT_COMMAND_PATH" "$CADDY_DATA_DIR" "$LOG_DIR" \
    "$PANEL_STATE_DIR" "$PANEL_BIN" "$PANEL_SERVICE_FILE" "$BRIDGE_BIN" "$BRIDGE_SERVICE_FILE" "$STATE_DIR" "$HISTORY_DIR" "$AUDIT_DIR"; do
    [[ "$target" == "$item" ]] && allowed=1
  done
  (( allowed == 1 )) || die "Отмена удаления: путь не принадлежит NaiveProxy: ${target}"
  if [[ -L "$target" || -f "$target" ]]; then
    rm -f -- "$target"
  elif [[ -d "$target" ]]; then
    rm -rf --one-file-system -- "$target"
  fi
}

snapshot_target() {
  local label=$1
  local target=$2
  local payload="${CURRENT_BACKUP}/payload"
  if [[ -e "$target" || -L "$target" ]]; then
    cp -a --reflink=auto -- "$target" "${payload}/${label}"
    printf '%s\n' "$label" >>"${CURRENT_BACKUP}/present.list"
  fi
}

begin_panel_user_transaction() {
  install -d -m 0700 -o root -g root -- "$BACKUP_ROOT"
  CURRENT_BACKUP=$(mktemp -d "${BACKUP_ROOT}/panel-users-transaction-$(date -u +%Y%m%dT%H%M%SZ)-XXXXXX")
  chmod 0700 "$CURRENT_BACKUP"
  install -d -m 0700 -- "${CURRENT_BACKUP}/payload"
  : >"${CURRENT_BACKUP}/present.list"
  service_is_active && SERVICE_WAS_ACTIVE=1 || SERVICE_WAS_ACTIVE=0
  printf 'service_active=%s\n' "$SERVICE_WAS_ACTIVE" >"${CURRENT_BACKUP}/service.state"
  snapshot_target 'panel-settings' "$SETTINGS_FILE"
  snapshot_target 'panel-users' "$USERS_FILE"
  snapshot_target 'panel-user-policy' "$USER_POLICY_FILE"
  snapshot_target 'panel-user-usage' "$USER_USAGE_FILE"
  snapshot_target 'panel-caddyfile' "$CADDY_CONFIG"
  snapshot_target 'panel-status' "$PANEL_STATUS_FILE"
  snapshot_target 'panel-clients' "$OUTPUT_DIR"
  snapshot_target 'panel-manifest' "$MANIFEST_FILE"
  local marker_tmp
  marker_tmp=$(mktemp "${STATE_DIR}/.transaction.XXXXXX")
  printf '{"schema_version":1,"status":"in_progress","scope":"panel_users","backup":%s}\n' \
    "$(printf '%s' "$CURRENT_BACKUP" | "$(find_python)" -c 'import json,sys; print(json.dumps(sys.stdin.read()))')" >"$marker_tmp"
  chown root:"$SERVICE_GROUP" "$marker_tmp"
  chmod 0640 "$marker_tmp"
  mv -fT "$marker_tmp" "$TRANSACTION_FILE"
  TRANSACTION_SCOPE='panel_users'
  TRANSACTION_ARMED=1
  TRANSACTION_COMMITTED=0
  maybe_fail 'backup_created'
}

restore_panel_user_target() {
  local label=$1 target=$2
  case "$label:$target" in
    "panel-settings:$SETTINGS_FILE"|"panel-users:$USERS_FILE"|"panel-user-policy:$USER_POLICY_FILE"|"panel-user-usage:$USER_USAGE_FILE"|"panel-caddyfile:$CADDY_CONFIG"|"panel-status:$PANEL_STATUS_FILE"|"panel-clients:$OUTPUT_DIR"|"panel-manifest:$MANIFEST_FILE"|"decoy-sites:${CONFIG_DIR}/decoys"|"acl-egress:${CONFIG_DIR}/egress.nft") ;;
    *) return 1 ;;
  esac
  rm -rf -- "$target"
  if grep -Fxq "$label" "${CURRENT_BACKUP}/present.list"; then
    cp -a -- "${CURRENT_BACKUP}/payload/${label}" "$target"
  fi
}

rollback_panel_user_transaction() {
  (( TRANSACTION_ARMED == 1 && TRANSACTION_COMMITTED == 0 )) || return 0
  (( ROLLBACK_IN_PROGRESS == 0 )) || return 0
  ROLLBACK_IN_PROGRESS=1
  warn 'Откатываю изменение пользователей из сохранённого snapshot.'
  set +e
  local failed=0
  systemctl stop "$SERVICE_NAME" >/dev/null 2>&1 || true
  service_is_active && failed=1
  restore_panel_user_target 'panel-settings' "$SETTINGS_FILE" || failed=1
  restore_panel_user_target 'panel-users' "$USERS_FILE" || failed=1
  restore_panel_user_target 'panel-user-policy' "$USER_POLICY_FILE" || failed=1
  restore_panel_user_target 'panel-user-usage' "$USER_USAGE_FILE" || failed=1
  restore_panel_user_target 'panel-caddyfile' "$CADDY_CONFIG" || failed=1
  restore_panel_user_target 'panel-status' "$PANEL_STATUS_FILE" || failed=1
  restore_panel_user_target 'panel-clients' "$OUTPUT_DIR" || failed=1
  restore_panel_user_target 'panel-manifest' "$MANIFEST_FILE" || failed=1
  if (( SERVICE_WAS_ACTIVE == 1 )); then
    systemctl restart "$SERVICE_NAME" >/dev/null 2>&1 || failed=1
    service_is_active || failed=1
  else
    service_is_active && failed=1
  fi
  if (( failed == 0 )); then
    rm -f -- "$TRANSACTION_FILE" || failed=1
  fi
  set -e
  ROLLBACK_IN_PROGRESS=0
  if (( failed != 0 )); then
    error "Откат изменения пользователей не завершён; marker сохранён: ${TRANSACTION_FILE}."
    return 1
  fi
  TRANSACTION_ARMED=0
  TRANSACTION_SCOPE='full'
  warn 'Изменение пользователей полностью отменено.'
}

begin_transaction() {
  TRANSACTION_SCOPE='full'
  FIREWALL_RULES_ADDED=()
  FIREWALL_RULES_REMOVED=()
  install -d -m 0700 -o root -g root -- "$BACKUP_ROOT"
  CURRENT_BACKUP=$(mktemp -d "${BACKUP_ROOT}/transaction-$(date -u +%Y%m%dT%H%M%SZ)-XXXXXX")
  chmod 0700 "$CURRENT_BACKUP"
  install -d -m 0700 -- "${CURRENT_BACKUP}/payload"
  : >"${CURRENT_BACKUP}/present.list"

  service_is_active && SERVICE_WAS_ACTIVE=1 || SERVICE_WAS_ACTIVE=0
  service_is_enabled && SERVICE_WAS_ENABLED=1 || SERVICE_WAS_ENABLED=0
  systemctl is-active --quiet "$PANEL_SERVICE_NAME" && PANEL_SERVICE_WAS_ACTIVE=1 || PANEL_SERVICE_WAS_ACTIVE=0
  systemctl is-enabled --quiet "$PANEL_SERVICE_NAME" && PANEL_SERVICE_WAS_ENABLED=1 || PANEL_SERVICE_WAS_ENABLED=0
  systemctl is-active --quiet "$BRIDGE_SERVICE_NAME" && BRIDGE_SERVICE_WAS_ACTIVE=1 || BRIDGE_SERVICE_WAS_ACTIVE=0
  systemctl is-enabled --quiet "$BRIDGE_SERVICE_NAME" && BRIDGE_SERVICE_WAS_ENABLED=1 || BRIDGE_SERVICE_WAS_ENABLED=0
  printf 'service_active=%s\nservice_enabled=%s\npanel_active=%s\npanel_enabled=%s\nbridge_active=%s\nbridge_enabled=%s\n' \
    "$SERVICE_WAS_ACTIVE" "$SERVICE_WAS_ENABLED" "$PANEL_SERVICE_WAS_ACTIVE" "$PANEL_SERVICE_WAS_ENABLED" "$BRIDGE_SERVICE_WAS_ACTIVE" "$BRIDGE_SERVICE_WAS_ENABLED" >"${CURRENT_BACKUP}/service.state"

  snapshot_target 'config' "$CONFIG_DIR"
  snapshot_target 'binary' "$CADDY_BIN"
  snapshot_target 'unit' "$SERVICE_FILE"
  snapshot_target 'web' "$WEB_ROOT"
  snapshot_target 'clients' "$OUTPUT_DIR"
  snapshot_target 'self' "$SELF_INSTALL_PATH"
  snapshot_target 'management-command' "$MANAGEMENT_COMMAND_PATH"
  snapshot_target 'caddy-data' "$CADDY_DATA_DIR"
  snapshot_target 'logs' "$LOG_DIR"
  snapshot_target 'panel-state' "$PANEL_STATE_DIR"
  snapshot_target 'panel-binary' "$PANEL_BIN"
  snapshot_target 'panel-unit' "$PANEL_SERVICE_FILE"
  snapshot_target 'bridge-binary' "$BRIDGE_BIN"
  snapshot_target 'bridge-unit' "$BRIDGE_SERVICE_FILE"

  install -d -m 0750 -o root -g "$SERVICE_GROUP" -- "$STATE_DIR"
  local transaction_tmp
  transaction_tmp=$(mktemp "${STATE_DIR}/.transaction.XXXXXX")
  printf '{"schema_version":1,"status":"in_progress","backup":%s}\n' \
    "$(printf '%s' "$CURRENT_BACKUP" | "$(find_python)" -c 'import json,sys; print(json.dumps(sys.stdin.read()))')" \
    >"$transaction_tmp"
  chown root:"$SERVICE_GROUP" "$transaction_tmp"
  chmod 0640 "$transaction_tmp"
  mv -fT "$transaction_tmp" "$TRANSACTION_FILE"

  # Arm immediately after the complete snapshot, before the first managed mutation.
  TRANSACTION_ARMED=1
  TRANSACTION_COMMITTED=0
  maybe_fail 'backup_created'
}

backup_contains() {
  local label=$1
  grep -Fxq "$label" "${CURRENT_BACKUP}/present.list"
}

restore_target() {
  local label=$1
  local target=$2
  safe_remove_managed_target "$target" || return 1
  if backup_contains "$label"; then
    cp -a -- "${CURRENT_BACKUP}/payload/${label}" "$target" || return 1
  else
    local rc=$?
    (( rc == 1 )) || return "$rc"
  fi
}

rollback_firewall_rules() {
  have ufw || return 0
  local failed=0
  FIREWALL_RULES_ADDED=()
  FIREWALL_RULES_REMOVED=()
  if [[ -n "$CURRENT_BACKUP" && -f "${CURRENT_BACKUP}/firewall.added" ]]; then
    mapfile -t FIREWALL_RULES_ADDED <"${CURRENT_BACKUP}/firewall.added"
  fi
  if [[ -n "$CURRENT_BACKUP" && -f "${CURRENT_BACKUP}/firewall.removed" ]]; then
    mapfile -t FIREWALL_RULES_REMOVED <"${CURRENT_BACKUP}/firewall.removed"
  fi
  local rule
  for rule in "${FIREWALL_RULES_ADDED[@]}"; do
    if ufw_rule_exists "$rule"; then
      ufw --force delete allow "$rule" comment "$APP_ID" >/dev/null 2>&1 || failed=1
    fi
  done
  for rule in "${FIREWALL_RULES_REMOVED[@]}"; do
    if ! ufw_rule_exists "$rule"; then
      ufw allow "$rule" comment "$APP_ID" >/dev/null 2>&1 || failed=1
    fi
  done
  (( failed == 0 ))
}

rollback_transaction() {
  if [[ "${TRANSACTION_SCOPE:-full}" == 'acl' ]]; then
    rollback_acl_transaction
    return $?
  fi
  if [[ "${TRANSACTION_SCOPE:-full}" == 'decoy' ]]; then
    rollback_decoy_transaction
    return $?
  fi
  if [[ "${TRANSACTION_SCOPE:-full}" == 'panel_users' ]]; then
    rollback_panel_user_transaction
    return $?
  fi
  (( TRANSACTION_ARMED == 1 && TRANSACTION_COMMITTED == 0 )) || return 0
  (( ROLLBACK_IN_PROGRESS == 0 )) || return 0
  ROLLBACK_IN_PROGRESS=1
  warn "Возвращаю предыдущее состояние из ${CURRENT_BACKUP}."
  set +e
  local failed=0
  systemctl stop "$SERVICE_NAME" >/dev/null 2>&1 || true
  systemctl stop "$PANEL_SERVICE_NAME" >/dev/null 2>&1 || true
  systemctl stop "$BRIDGE_SERVICE_NAME" >/dev/null 2>&1 || true
  service_is_active && failed=1
  systemctl is-active --quiet "$PANEL_SERVICE_NAME" && failed=1
  systemctl is-active --quiet "$BRIDGE_SERVICE_NAME" && failed=1
  restore_target 'panel-state' "$PANEL_STATE_DIR" || failed=1
  restore_target 'panel-binary' "$PANEL_BIN" || failed=1
  restore_target 'panel-unit' "$PANEL_SERVICE_FILE" || failed=1
  restore_target 'bridge-binary' "$BRIDGE_BIN" || failed=1
  restore_target 'bridge-unit' "$BRIDGE_SERVICE_FILE" || failed=1
  restore_target 'config' "$CONFIG_DIR" || failed=1
  restore_target 'binary' "$CADDY_BIN" || failed=1
  restore_target 'unit' "$SERVICE_FILE" || failed=1
  restore_target 'web' "$WEB_ROOT" || failed=1
  restore_target 'clients' "$OUTPUT_DIR" || failed=1
  restore_target 'self' "$SELF_INSTALL_PATH" || failed=1
  restore_target 'management-command' "$MANAGEMENT_COMMAND_PATH" || failed=1
  restore_target 'caddy-data' "$CADDY_DATA_DIR" || failed=1
  restore_target 'logs' "$LOG_DIR" || failed=1
  rollback_firewall_rules || failed=1
  systemctl daemon-reload >/dev/null 2>&1 || failed=1
  if (( BRIDGE_SERVICE_WAS_ENABLED == 1 )); then
    systemctl enable "$BRIDGE_SERVICE_NAME" >/dev/null 2>&1 || failed=1
  else
    systemctl disable "$BRIDGE_SERVICE_NAME" >/dev/null 2>&1 || true
  fi
  if (( BRIDGE_SERVICE_WAS_ACTIVE == 1 )); then
    systemctl start "$BRIDGE_SERVICE_NAME" >/dev/null 2>&1 || failed=1
    systemctl is-active --quiet "$BRIDGE_SERVICE_NAME" || failed=1
  else
    systemctl is-active --quiet "$BRIDGE_SERVICE_NAME" && failed=1
  fi
  if (( PANEL_SERVICE_WAS_ENABLED == 1 )); then
    systemctl enable "$PANEL_SERVICE_NAME" >/dev/null 2>&1 || failed=1
  else
    systemctl disable "$PANEL_SERVICE_NAME" >/dev/null 2>&1 || true
  fi
  if (( PANEL_SERVICE_WAS_ACTIVE == 1 )); then
    systemctl start "$PANEL_SERVICE_NAME" >/dev/null 2>&1 || failed=1
    systemctl is-active --quiet "$PANEL_SERVICE_NAME" || failed=1
  else
    systemctl is-active --quiet "$PANEL_SERVICE_NAME" && failed=1
  fi
  if (( SERVICE_WAS_ENABLED == 1 )); then
    systemctl enable "$SERVICE_NAME" >/dev/null 2>&1 || failed=1
    service_is_enabled || failed=1
  else
    systemctl disable "$SERVICE_NAME" >/dev/null 2>&1 || true
    service_is_enabled && failed=1
  fi
  if (( SERVICE_WAS_ACTIVE == 1 )); then
    systemctl start "$SERVICE_NAME" >/dev/null 2>&1 || failed=1
    service_is_active || failed=1
  else
    service_is_active && failed=1
  fi
  if (( failed == 0 )); then
    rm -f -- "$TRANSACTION_FILE" || failed=1
  fi
  set -e
  ROLLBACK_IN_PROGRESS=0
  if (( failed != 0 )); then
    error "Откат завершился не полностью. Маркер ${TRANSACTION_FILE} сохранён; требуется повторное восстановление."
    return 1
  fi
  TRANSACTION_ARMED=0
  warn 'Откат управляемых файлов завершён. Системные пакеты и служебная учётная запись оставлены без изменений.'
}

commit_transaction() {
  rm -f -- "$TRANSACTION_FILE"
  printf '%s\n' 'committed' >"${CURRENT_BACKUP}/status"
  TRANSACTION_COMMITTED=1
  TRANSACTION_ARMED=0
}

# Keep the current completed rollback snapshot plus one previous full snapshot.
# Never touch manual archives, incomplete transactions, or other backup types.
prune_completed_update_snapshots() {
  (( LOCK_ACQUIRED == 1 )) || return 1
  [[ ! -e "$TRANSACTION_FILE" && ! -L "$TRANSACTION_FILE" ]] || return 1
  if [[ ! -e "$BACKUP_ROOT" && ! -L "$BACKUP_ROOT" ]]; then return 0; fi
  [[ -d "$BACKUP_ROOT" && ! -L "$BACKUP_ROOT" ]] || return 1
  [[ "$(stat -c '%u:%a' -- "$BACKUP_ROOT")" == "$(id -u):700" ]] || return 1
  local path name kept=0 current=${1:-} keep=2
  if [[ -n "$current" ]]; then keep=1; fi
  local -a snapshots=()
  mapfile -d '' -t snapshots < <(find "$BACKUP_ROOT" -mindepth 1 -maxdepth 1 -type d -name 'transaction-*' -print0 | sort -zr)
  for path in "${snapshots[@]}"; do
    name=${path##*/}
    [[ "$name" =~ ^transaction-[0-9]{8}T[0-9]{6}Z-[A-Za-z0-9]{6}$ ]] || continue
    [[ "$path" != "$current" ]] || continue
    [[ -d "$path" && ! -L "$path" && -f "$path/status" && ! -L "$path/status" &&
       -f "$path/present.list" && ! -L "$path/present.list" &&
       -d "$path/payload" && ! -L "$path/payload" ]] || continue
    [[ "$(stat -c '%u:%a' -- "$path")" == "$(id -u):700" ]] || continue
    [[ "$(cat -- "$path/status")" == committed ]] || continue
    if (( kept < keep )); then
      kept=$((kept+1))
      continue
    fi
    rm -rf --one-file-system -- "$path" || return 1
  done
  return 0
}

handle_error() {
  local exit_code=$1
  local line=$2
  local command=$3
  trap - ERR
  error "Ошибка на строке ${line}; команда: ${command}."
  rollback_transaction || true
  if [[ -n "$CLI_AUDIT_ACTION" ]]; then audit_cli "$CLI_AUDIT_ACTION" error || true; fi
  if (( DECOY_ERROR_STAGE != 0 )); then exit "$DECOY_ERROR_STAGE"; fi
  exit "$exit_code"
}

handle_signal() {
  trap - ERR INT TERM
  error 'Операция остановлена системным сигналом.'
  rollback_transaction || true
  exit 130
}

ufw_is_active() {
  have ufw || return 1
  local status
  status=$(ufw status 2>/dev/null) || return 1
  grep -Fq 'Status: active' <<<"${status%%$'\n'*}"
}

ufw_rule_exists() {
  local rule=$1
  local added
  added=$(ufw show added 2>/dev/null) || return 1
  grep -Fq "ufw allow ${rule} comment '${APP_ID}'" <<<"$added"
}

add_managed_ufw_rule() {
  local rule=$1
  ufw_rule_exists "$rule" && return 0
  FIREWALL_RULES_ADDED+=("$rule")
  [[ -n "$CURRENT_BACKUP" ]] && printf '%s\n' "$rule" >>"${CURRENT_BACKUP}/firewall.added"
  ufw allow "$rule" comment "$APP_ID" >/dev/null
}

remove_managed_ufw_rule() {
  local rule=$1
  ufw_rule_exists "$rule" || return 0
  FIREWALL_RULES_REMOVED+=("$rule")
  [[ -n "$CURRENT_BACKUP" ]] && printf '%s\n' "$rule" >>"${CURRENT_BACKUP}/firewall.removed"
  ufw --force delete allow "$rule" comment "$APP_ID" >/dev/null
}

apply_firewall() {
  [[ "$MANAGE_UFW" == 'true' ]] || {
    info 'Управление UFW отключено; проверьте firewall самостоятельно.'
    return 0
  }
  if ! ufw_is_active; then
    info 'UFW не активен; установщик не включает его автоматически.'
    return 0
  fi

  add_managed_ufw_rule '443/tcp'
  if [[ "$HTTP3_ENABLED" == 'true' ]]; then
    add_managed_ufw_rule '443/udp'
  else
    remove_managed_ufw_rule '443/udp'
  fi
  if [[ "$OPEN_HTTP_PORT" == 'true' ]]; then
    add_managed_ufw_rule '80/tcp'
  else
    remove_managed_ufw_rule '80/tcp'
  fi
  success 'Правила UFW обновлены.'
  maybe_fail 'firewall_changed'
}

install_file_atomically() {
  local source=$1
  local target=$2
  local mode=$3
  local owner=$4
  local group=$5
  local parent temp
  parent=$(dirname "$target") || return 1
  if [[ -e "$parent" || -L "$parent" ]]; then
    [[ -d "$parent" && ! -L "$parent" ]] ||
      { error "Небезопасный родительский каталог для атомарной установки: ${parent}"; return 1; }
  else
    install -d -m 0755 -- "$parent" || return 1
  fi
  temp=$(mktemp "${parent}/.$(basename "$target").new.XXXXXX") || return 1
  if ! install -m "$mode" -o "$owner" -g "$group" -- "$source" "$temp"; then
    rm -f -- "$temp"
    return 1
  fi
  if ! mv -fT -- "$temp" "$target"; then
    rm -f -- "$temp"
    return 1
  fi
}

prepare_tls_assets() {
  if [[ "$TLS_MODE" != 'existing' ]]; then
    return 0
  fi
  validate_existing_certificate
  install -d -m 0750 -o root -g "$SERVICE_GROUP" -- "$(dirname "$MANAGED_CERT")"
  local cert_tmp key_tmp
  cert_tmp=$(mktemp "$(dirname "$MANAGED_CERT")/.fullchain.new.XXXXXX")
  key_tmp=$(mktemp "$(dirname "$MANAGED_KEY")/.privkey.new.XXXXXX")
  install -m 0644 -o root -g "$SERVICE_GROUP" -- "$SOURCE_CERT_PATH" "$cert_tmp"
  install -m 0640 -o root -g "$SERVICE_GROUP" -- "$SOURCE_KEY_PATH" "$key_tmp"
  mv -fT -- "$cert_tmp" "$MANAGED_CERT"
  mv -fT -- "$key_tmp" "$MANAGED_KEY"
}

replace_static_site() {
  if [[ "$DECOY_MODE" != 'static' ]]; then
    safe_remove_managed_target "$WEB_ROOT"
    return 0
  fi
  local parent stage old
  parent=$(dirname "$WEB_ROOT")
  install -d -m 0755 -- "$parent"
  stage=$(mktemp -d "${parent}/.naiveproxy-web.new.XXXXXX")
  chmod 0755 "$stage"
  render_static_site "$stage" "$DECOY_TITLE"
  old="${WEB_ROOT}.old.$$"
  if [[ -e "$WEB_ROOT" || -L "$WEB_ROOT" ]]; then
    [[ ! -e "$old" && ! -L "$old" ]] || die "Временный путь сайта уже существует: ${old}"
    mv -T -- "$WEB_ROOT" "$old"
  fi
  mv -T -- "$stage" "$WEB_ROOT"
  if [[ -e "$old" || -L "$old" ]]; then
    rm -rf --one-file-system -- "$old"
  fi
}

render_panel_status() {
  local plan_file=$1
  local users_file=$2
  local target=$3
  "$(find_python)" - "$plan_file" "$users_file" "$target" <<'PY'
import json
import pathlib
import sys

with open(sys.argv[1], encoding="utf-8") as fh:
    plan = json.load(fh)
with open(sys.argv[2], encoding="utf-8") as fh:
    usernames = []
    for line_number, line in enumerate(fh, 1):
        if not line.strip():
            continue
        fields = line.rstrip("\r\n").split("\t")
        if len(fields) != 2 or not fields[0] or not fields[1]:
            raise SystemExit(f"invalid user record at line {line_number}")
        username, password = fields
        if len(username) > 64 or not username.isascii() or not all(ch.isalnum() or ch in "._-" for ch in username):
            raise SystemExit(f"invalid username at line {line_number}")
        usernames.append(username)
if len(usernames) > 500 or len(set(usernames)) != len(usernames):
    raise SystemExit("user list exceeds limits or contains duplicate names")
server = plan["server"]
protocols = ["http2"]
if bool(server["http3"]):
    protocols.append("http3")
connections = [{
    "id": "primary",
    "name": "Основное подключение",
    "domain": server["domain"],
    "probe_domain": plan.get("privacy", {}).get("probe_secret", ""),
    "port": int(server["listen_port"]),
    "protocols": protocols,
}]
status = {
    "server": {
        "domain": server["domain"],
        "http3": bool(server["http3"]),
        "listen_port": int(server["listen_port"]),
    },
    "connections": connections,
    "users_configured": bool(usernames),
    "user_count": len(usernames),
    "usernames": usernames,
}
target = pathlib.Path(sys.argv[3])
target.write_text(json.dumps(status, ensure_ascii=False, sort_keys=True) + "\n", encoding="utf-8")
target.chmod(0o640)
PY
}

install_candidate_config() {
  local plan_file=$1
  local users_file=$2
  local caddy_file=$3
  local panel_status
  panel_status=$(mktemp "${RUNTIME_DIR}/panel-status.XXXXXX")
  install_file_atomically "$plan_file" "$SETTINGS_FILE" 0600 root root
  install_file_atomically "$users_file" "$USERS_FILE" 0600 root root
  install_file_atomically "$caddy_file" "$CADDY_CONFIG" 0640 root "$SERVICE_GROUP"
  render_panel_status "$plan_file" "$users_file" "$panel_status"
  install_file_atomically "$panel_status" "$PANEL_STATUS_FILE" 0640 root "$PANEL_GROUP"
}


install_candidate_service() {
  local unit_temp firewall_temp
  firewall_temp=$(mktemp "${RUNTIME_DIR}/naiveproxy-egress.XXXXXX") || return 1
  render_egress_firewall "$firewall_temp" || { error 'Не удалось подготовить защиту исходящих подключений.'; return 1; }
  /usr/sbin/nft -c -f "$firewall_temp" || { error 'Ядро не поддерживает обязательный фильтр исходящих подключений.'; return 1; }
  install_file_atomically "$firewall_temp" "${CONFIG_DIR}/egress.nft" 0600 root root || return 1
  unit_temp=$(mktemp "${RUNTIME_DIR}/naiveproxy-candidate.XXXXXX.service") || return 1
  render_service_unit "$unit_temp" || return 1
  validate_service_unit "$unit_temp" || return 1
  install_file_atomically "$unit_temp" "$SERVICE_FILE" 0644 root root || return 1
  systemctl daemon-reload
}

install_candidate_panel() {
  local candidate=$1
  [[ -x "$candidate" ]] || die 'Кандидат панели не создан.'
  install_file_atomically "$candidate" "$PANEL_BIN" 0755 root root
}

install_candidate_bridge() {
  local candidate=$1
  [[ -x "$candidate" ]] || die 'Кандидат manager bridge не создан.'
  install_file_atomically "$candidate" "$BRIDGE_BIN" 0755 root root
}

install_candidate_panel_auth() {
  local candidate=$1
  [[ -f "$candidate" && ! -L "$candidate" ]] || die 'Кандидат авторизации панели отсутствует.'
  install_file_atomically "$candidate" "$PANEL_AUTH_FILE" 0600 "$PANEL_USER" "$PANEL_GROUP"
}

install_candidate_panel_service() {
  local unit_temp
  unit_temp=$(mktemp "${RUNTIME_DIR}/naiveproxy-panel-candidate.XXXXXX.service")
  render_panel_service_unit "$unit_temp"
  validate_panel_service_unit "$unit_temp"
  install_file_atomically "$unit_temp" "$PANEL_SERVICE_FILE" 0644 root root
  systemctl daemon-reload
}

install_candidate_bridge_service() {
  local unit_temp
  unit_temp=$(mktemp "${RUNTIME_DIR}/naiveproxy-bridge-candidate.XXXXXX.service")
  render_bridge_service_unit "$unit_temp"
  validate_bridge_service_unit "$unit_temp"
  install_file_atomically "$unit_temp" "$BRIDGE_SERVICE_FILE" 0644 root root
  systemctl daemon-reload
}

validate_panel_user_candidate() {
  [[ -x "$CADDY_BIN" && -f "$CADDY_CONFIG" && ! -L "$CADDY_CONFIG" ]] ||
    die 'Файлы кандидата конфигурации отсутствуют.'
  # Adapt parses the generated Caddyfile without opening TLS private keys.
  caddy_cli "$CADDY_BIN" adapt --config "$CADDY_CONFIG" --adapter caddyfile >/dev/null 2>&1 ||
    die 'Caddyfile не прошёл синтаксическую проверку.'
}

print_sanitized_caddy_error() {
  local log_file=$1
  local python_bin
  python_bin=$(find_python) || {
    warn 'Не удалось подготовить безопасную диагностику Caddy (Python недоступен).'
    return 0
  }
  "$python_bin" - "$log_file" "$USERS_FILE" "$SETTINGS_FILE" <<'PY'
import base64
import json
import re
import sys

log_path, users_path, settings_path = sys.argv[1:4]
secrets = set()

try:
    with open(users_path, encoding="utf-8") as fh:
        for raw in fh:
            fields = raw.rstrip("\r\n").split("\t")
            if len(fields) >= 2:
                username, password = fields[:2]
                if username:
                    secrets.add(username)
                if password:
                    secrets.add(password)
                    secrets.add(base64.b64encode((username + ":" + password).encode()).decode())
except (OSError, UnicodeError):
    pass

def collect(value, key=""):
    if isinstance(value, dict):
        for child_key, child in value.items():
            collect(child, str(child_key).lower())
    elif isinstance(value, list):
        for child in value:
            collect(child, key)
    elif isinstance(value, str) and any(
        marker in key for marker in ("password", "secret", "token", "private_key", "upstream")
    ):
        if value:
            secrets.add(value)

try:
    with open(settings_path, encoding="utf-8") as fh:
        collect(json.load(fh))
except (OSError, ValueError, UnicodeError):
    pass

try:
    with open(log_path, encoding="utf-8", errors="replace") as fh:
        lines = fh.read().splitlines()
except OSError:
    lines = []

print("[Caddy] Sanitized validation details:")
for line in lines[-12:]:
    if "basic_auth" in line:
        line = re.sub(r"basic_auth\b.*", "basic_auth [REDACTED]", line)
    if "probe_resistance" in line:
        line = re.sub(r"probe_resistance\b.*", "probe_resistance [REDACTED]", line)
    line = re.sub(r"(?<=://)[^/@\s]+:[^/@\s]+@", "[REDACTED]@", line)
    for secret in sorted(secrets, key=len, reverse=True):
        if len(secret) >= 3:
            line = line.replace(secret, "[REDACTED]")
    print(line[:600])
if not lines:
    print("[Caddy] No diagnostic text was returned.")
PY
}

validate_live_candidate() {
  [[ -x "$CADDY_BIN" ]] || die 'Caddy binary не установлен.'
  [[ -x "$PANEL_BIN" && -f "$PANEL_AUTH_FILE" && ! -L "$PANEL_AUTH_FILE" ]] ||
    die 'Панель или файл авторизации не установлен.'
  [[ -x "$BRIDGE_BIN" && ! -L "$BRIDGE_BIN" && -f "$BRIDGE_SERVICE_FILE" ]] ||
    die 'Manager bridge или его systemd unit не установлен.'
  caddy_has_forwardproxy "$CADDY_BIN" ||
    die 'Установленный Caddy потерял forwardproxy module.'
  caddy_has_user_accounting "$CADDY_BIN" ||
    die 'Установленный Caddy не поддерживает policy_file и usage_file. Обновите прокси через установщик.'
  chown root:"$SERVICE_GROUP" "$CADDY_CONFIG"
  chmod 0640 "$CADDY_CONFIG"
  chown root:root "$SETTINGS_FILE" "$USERS_FILE"
  chmod 0600 "$SETTINGS_FILE" "$USERS_FILE"
  chown root:"$PANEL_GROUP" "$PANEL_STATUS_FILE"
  chmod 0640 "$PANEL_STATUS_FILE"
  runuser -u "$PANEL_USER" -- test -r "$PANEL_AUTH_FILE" ||
    die 'Служба панели не может прочитать файл авторизации.'
  runuser -u "$PANEL_USER" -- test -r "$PANEL_STATUS_FILE" ||
    die 'Служба панели не может прочитать безопасные метаданные.'
  if runuser -u "$PANEL_USER" -- test -r "$SETTINGS_FILE" ||
     runuser -u "$PANEL_USER" -- test -r "$USERS_FILE" ||
     runuser -u "$PANEL_USER" -- test -r "$CADDY_CONFIG"; then
    die 'Служба панели получила доступ к закрытым настройкам или proxy credentials.'
  fi

  local validation_log
  validation_log=$(mktemp "${RUNTIME_DIR}/caddy-validation.XXXXXX")
  chmod 0600 "$validation_log"
  if ! runuser -u "$SERVICE_USER" -- env \
    "HOME=${CADDY_DATA_DIR}" \
    "XDG_DATA_HOME=${CADDY_DATA_DIR}" \
    "XDG_CONFIG_HOME=${CADDY_DATA_DIR}" \
    "$CADDY_BIN" adapt --config "$CADDY_CONFIG" --adapter caddyfile \
      --validate >/dev/null 2>"$validation_log"; then
    error 'Caddy adapt/validate отклонил конфигурацию. Ниже — диагностика с удалёнными credentials:'
    print_sanitized_caddy_error "$validation_log"
    rm -f -- "$validation_log"
    return 1
  fi
  : >"$validation_log"
  if ! runuser -u "$SERVICE_USER" -- env \
    "HOME=${CADDY_DATA_DIR}" \
    "XDG_DATA_HOME=${CADDY_DATA_DIR}" \
    "XDG_CONFIG_HOME=${CADDY_DATA_DIR}" \
    "$CADDY_BIN" validate --config "$CADDY_CONFIG" --adapter caddyfile \
      >/dev/null 2>"$validation_log"; then
    error 'Caddy validate отклонил конфигурацию. Ниже — диагностика с удалёнными credentials:'
    print_sanitized_caddy_error "$validation_log"
    rm -f -- "$validation_log"
    return 1
  fi
  rm -f -- "$validation_log"
  maybe_fail 'config_validated'
}

install_self_copy() {
  local source_path=${BASH_SOURCE[0]}
  if [[ -L "$source_path" ]]; then
    source_path=$(readlink -f -- "$source_path") ||
      die 'Не удалось разрешить путь установленной команды.'
  fi
  if [[ -f "$source_path" && ! -L "$source_path" ]]; then
    install_file_atomically "$source_path" "$SELF_INSTALL_PATH" 0755 root root
    install -d -m 0755 -- "$(dirname "$MANAGEMENT_COMMAND_PATH")"
    if [[ -e "$MANAGEMENT_COMMAND_PATH" || -L "$MANAGEMENT_COMMAND_PATH" ]]; then
      [[ -L "$MANAGEMENT_COMMAND_PATH" ]] ||
        die "Путь команды управления уже занят обычным файлом: $MANAGEMENT_COMMAND_PATH"
      [[ "$(readlink -f -- "$MANAGEMENT_COMMAND_PATH" 2>/dev/null || true)" == "$SELF_INSTALL_PATH" ]] ||
        die "Путь команды управления уже занят другой ссылкой: $MANAGEMENT_COMMAND_PATH"
    fi
    ln -sfn -- "$SELF_INSTALL_PATH" "$MANAGEMENT_COMMAND_PATH"
  else
    warn 'Сценарий запущен через stdin, поэтому команда управления не установлена. Сохраните файл и запустите его с диска.'
  fi
}

replace_client_bundle() {
  local plan_file=$1
  local users_file=$2
  local parent stage old
  parent=$(dirname "$OUTPUT_DIR")
  # The export directory is private, but its parent must remain traversable by the service user.
  install -d -m 0755 -o root -g root -- "$parent"
  [[ ! -L "$parent" ]] || die 'Родительский каталог экспорта является symlink.'
  if [[ "$parent" == "$INSTALL_ROOT" ]]; then
    chown root:root -- "$parent"
    chmod 0755 -- "$parent"
  fi
  stage=$(mktemp -d "${parent}/.$(basename "$OUTPUT_DIR").new.XXXXXX")
  chmod 0700 "$stage"
  stage_client_bundle "$plan_file" "$users_file" "$stage"
  old="${OUTPUT_DIR}.old.$$"
  if [[ -e "$OUTPUT_DIR" || -L "$OUTPUT_DIR" ]]; then
    [[ -d "$OUTPUT_DIR" && ! -L "$OUTPUT_DIR" ]] || die 'Текущий каталог клиентов имеет небезопасный тип.'
    [[ ! -e "$old" && ! -L "$old" ]] || die 'Конфликт временного каталога клиентов.'
    mv -T -- "$OUTPUT_DIR" "$old"
  fi
  mv -T -- "$stage" "$OUTPUT_DIR"
  if [[ -e "$old" || -L "$old" ]]; then
    rm -rf --one-file-system -- "$old"
  fi
  chmod 0700 "$OUTPUT_DIR"
  find "$OUTPUT_DIR" -type f -exec chmod 0600 {} +
}

wait_for_service() {
  local _
  for _ in $(seq 1 30); do
    service_is_active && return 0
    sleep 1
  done
  systemctl status "$SERVICE_NAME" --no-pager -l >&2 || true
  journalctl -u "$SERVICE_NAME" -n 80 --no-pager >&2 || true
  die 'Сервис не запустился.'
}

wait_for_panel() {
  local attempt response
  for ((attempt = 1; attempt <= 20; attempt++)); do
    response=$(curl -fsS --connect-timeout 2 --max-time 3 \
      "http://127.0.0.1:${PANEL_PORT}/api/health" 2>/dev/null || true)
    if [[ "$response" == *'"status":"ok"'* ]]; then
      return 0
    fi
    sleep 1
  done
  journalctl -u "$PANEL_SERVICE_NAME" -n 80 --no-pager >&2 || true
  die 'Панель не прошла локальную проверку готовности.'
}

wait_for_panel_public_route() {
  local attempt response url
  url="https://${DOMAIN}:${LISTEN_PORT}/${PANEL_BASEPATH}/api/health"
  for ((attempt = 1; attempt <= 20; attempt++)); do
    response=$(curl -kfsS --connect-timeout 2 --max-time 3 \
      --resolve "${DOMAIN}:${LISTEN_PORT}:127.0.0.1" "$url" 2>/dev/null || true)
    if [[ "$response" == *'"status":"ok"'* ]]; then
      return 0
    fi
    sleep 1
  done
  warn 'Маршрут панели не ответил вовремя. Последняя TLS/HTTP-проверка:'
  curl -kvsS --connect-timeout 3 --max-time 8 \
    --resolve "${DOMAIN}:${LISTEN_PORT}:127.0.0.1" "$url" -o /dev/null >&2 || true
  journalctl -u "$SERVICE_NAME" -n 100 --no-pager >&2 || true
  journalctl -u "$PANEL_SERVICE_NAME" -n 80 --no-pager >&2 || true
  die 'Маршрут панели через Caddy и TLS не прошёл проверку.'
}

report_acme_rate_limit() {
  local recent retry_after
  recent=$(journalctl -u "$SERVICE_NAME" --since '5 minutes ago' -o cat --no-pager 2>/dev/null || true)
  # No ACME rate-limit message is the normal case; return success so set -e does not abort TLS polling.
  [[ "$recent" == *'too many certificates'* ]] || return 0
  retry_after=$(printf '%s\\n' "$recent" |
    grep -Eo 'retry after [0-9]{4}-[0-9]{2}-[0-9]{2} [0-9]{2}:[0-9]{2}:[0-9]{2} UTC' |
    tail -n 1 | sed 's/^retry after //')
  if [[ -n "$retry_after" ]]; then
    die "Let's Encrypt ограничил выпуск сертификата для домена (HTTP 429: превышен лимит сертификатов). Повторите запуск после: $retry_after. Не удаляйте хранилище Caddy и не переключайте staging-сертификат в рабочий режим."
  fi
  die "Let's Encrypt ограничил выпуск сертификата для домена (HTTP 429: превышен лимит сертификатов). Дождитесь снятия ограничения; подробности: journalctl -u naiveproxy-caddy.service."
}

wait_for_decoy_domain_tls() {
  local domain=$1 attempt code
  for ((attempt = 1; attempt <= 90; attempt++)); do
    code=$(curl -sS -o /dev/null -w '%{http_code}' \
      --resolve "${domain}:443:127.0.0.1" \
      --connect-timeout 3 --max-time 8 \
      "https://${domain}/" 2>/dev/null || true)
    if [[ "$code" =~ ^[234][0-9][0-9]$ ]]; then return 0; fi
    sleep 2
  done
  die "TLS/HTML-заглушка для ${domain} не стала доступна за 180 секунд."
}

wait_for_tls_and_decoy() {
  local attempt code
  for ((attempt = 1; attempt <= 90; attempt++)); do
    code=$(curl -sS -o /dev/null -w '%{http_code}' \
      --resolve "${DOMAIN}:443:127.0.0.1" \
      --connect-timeout 3 --max-time 8 \
      "https://${DOMAIN}/" 2>/dev/null || true)
    if [[ "$code" =~ ^[234][0-9][0-9]$ ]]; then
      return 0
    fi
    if (( attempt == 1 || attempt % 5 == 0 )); then
      report_acme_rate_limit
    fi
    sleep 2
  done
  journalctl -u "$SERVICE_NAME" -n 100 --no-pager >&2 || true
  die 'TLS/decoy не вернули HTTP 2xx, 3xx или 4xx за 180 секунд.'
}

verify_h2_alpn() {
  local output
  output=$(mktemp "${RUNTIME_DIR}/openssl-alpn.XXXXXX")
  chmod 0600 "$output"
  timeout 15 openssl s_client \
    -connect '127.0.0.1:443' \
    -servername "$DOMAIN" -alpn h2 \
    </dev/null >"$output" 2>/dev/null || true
  if ! grep -Fq 'ALPN protocol: h2' "$output"; then
    rm -f -- "$output"
    die 'TLS-соединение не согласовало HTTP/2 (ALPN h2).'
  fi
  rm -f -- "$output"
}

verify_proxy_connect() {
  local username=${USERNAMES[0]}
  local password=${PASSWORDS[0]}
  local curl_config
  curl_config=$(mktemp "${RUNTIME_DIR}/curl-proxy.XXXXXX")
  chmod 0600 "$curl_config"
  {
    printf 'proxy = "https://%s:443"\n' "$DOMAIN"
    printf 'proxy-user = "%s:%s"\n' "$username" "$password"
    printf 'resolve = "%s:443:127.0.0.1"\n' "$DOMAIN"
    printf 'url = "https://example.com/"\n'
    printf 'output = "/dev/null"\n'
    printf 'silent\nshow-error\nfail\nconnect-timeout = 8\nmax-time = 30\n'
  } >"$curl_config"
  curl --config "$curl_config"
  rm -f -- "$curl_config"
}

can_run_default_proxy_health_check() {
  if [[ -z "$UPSTREAM_URL" && "$TARGET_PORTS_MODE" != 'unrestricted' ]]; then
    [[ " ${TARGET_PORTS} " == *' 443 '* ]] || return 1
  fi
  [[ "$ACL_MODE" == 'hardened' || "$ACL_MODE" == 'plugin_default' ]] || return 1
}

verify_proxy_connect_if_supported() {
  if (( ${#USERNAMES[@]} == 0 )); then
    info 'CONNECT smoke пропущен: пользователей нет, обработчик прокси отключён.'
    return 0
  fi
  if can_run_default_proxy_health_check; then
    local connect_rc=0
    health_proxy_connect || connect_rc=$?
    case "$connect_rc" in
      0) success 'Проверочное HTTPS-подключение через прокси успешно.' ;;
      125) info 'CONNECT smoke пропущен: нет активного пользователя без лимита.' ;;
      *) die 'Проверочное HTTPS-подключение через прокси не прошло.' ;;
    esac
  else
    warn 'Полный CONNECT smoke пропущен: выбранные ACL/порты не гарантируют доступ к стандартной контрольной цели. TLS, конфигурация, H2 и listeners всё равно проверены.'
  fi
}

verify_listeners() {
  [[ -n "$(socket_lines tcp 443 || true)" ]] || die 'TCP/443 не слушается.'
  if [[ "$HTTP3_ENABLED" == 'true' ]]; then
    [[ -n "$(socket_lines udp 443 || true)" ]] || die 'HTTP/3 выбран, но UDP/443 не слушается.'
  else
    [[ -z "$(socket_lines udp 443 || true)" ]] ||
      die 'HTTP/3 отключён, но UDP/443 всё равно слушается.'
  fi
}

verify_panel_http() {
  local login_code='' status_code
  local panel_url="https://${DOMAIN}/${PANEL_BASEPATH}/login"
  info 'Проверяю доступность панели через публичный HTTPS-маршрут.'
  for _ in $(seq 1 30); do
    login_code=$(curl -k -sS -o /dev/null -w '%{http_code}' \
      --resolve "${DOMAIN}:443:127.0.0.1" \
      --connect-timeout 3 --max-time 8 "$panel_url" 2>/dev/null || true)
    [[ "$login_code" == '200' ]] && break
    sleep 2
  done
  [[ "$login_code" == '200' ]] || die 'Страница входа панели не отвечает через Caddy.'
  status_code=$(curl -k -sS -o /dev/null -w '%{http_code}' \
    --resolve "${DOMAIN}:443:127.0.0.1" \
    --connect-timeout 3 --max-time 8 \
    "https://${DOMAIN}/${PANEL_BASEPATH}/api/status" 2>/dev/null || true)
  [[ "$status_code" == '401' ]] ||
    die 'Защищённый API панели не требует входа или недоступен.'
  success 'Панель доступна, а API корректно требует авторизацию.'
}

run_local_health_checks() {
  info 'Ожидаю готовности TLS и проверяю локальное подключение.'
  wait_for_service
  wait_for_panel
  # The first HTTPS request may trigger ACME issuance. Wait for a usable
  # certificate before probing the panel route, otherwise the short route
  # timeout can fail while Caddy is still obtaining its certificate.
  wait_for_tls_and_decoy
  wait_for_panel_public_route
  verify_h2_alpn
  verify_listeners
  verify_proxy_connect_if_supported
  verify_panel_http
  if (( ${#USERNAMES[@]} == 0 )); then
    success 'TLS, H2, listener и сайт-заглушка работают; прокси отключён до добавления первого пользователя.'
  else
    success 'TLS, H2, listener и авторизованный прокси работают.'
  fi
  maybe_fail 'local_health'
}

write_manifest() {
  local target=$1
  local python_bin
  python_bin=$(find_python) || die 'Для manifest нужен Python 3.'
  "$python_bin" - "$target" "$APP_VERSION" "$CONFIG_DIR" \
    "$CADDY_BIN" "$CADDY_CONFIG" "$SETTINGS_FILE" "$USERS_FILE" "${CONFIG_DIR}/egress.nft" \
    "$SERVICE_FILE" "$SELF_INSTALL_PATH" "$MANAGED_CERT" "$MANAGED_KEY" \
    "$WEB_ROOT" "$OUTPUT_DIR" "$PANEL_BIN" "$PANEL_SERVICE_FILE" "$PANEL_STATUS_FILE" "$PANEL_STATE_DIR" <<'PY'
import hashlib
import json
import os
import pathlib
import sys
from datetime import datetime, timezone

target = pathlib.Path(sys.argv[1])
manager_version = sys.argv[2]
config_root = pathlib.Path(sys.argv[3])
roots = [pathlib.Path(value) for value in sys.argv[4:-1]]
panel_state_dir = pathlib.Path(sys.argv[-1])
resources = {}

def add_resource(path):
    if path.parent == config_root and (path.name in {"audit.lock", "audit-policy.json", "audit.jsonl", "audit.jsonl.1"} or path.name.startswith("audit.jsonl.")):
        return
    if path.is_symlink() or not path.exists():
        return
    stat = path.stat()
    entry = {
        "kind": "directory" if path.is_dir() else "file",
        "mode": oct(stat.st_mode & 0o777),
        "uid": stat.st_uid,
        "gid": stat.st_gid,
    }
    if path.is_file():
        entry["sha256"] = hashlib.sha256(path.read_bytes()).hexdigest()
    resources[str(path)] = entry

add_resource(config_root)
add_resource(panel_state_dir)
for root in roots:
    add_resource(root)
    if root.is_dir() and not root.is_symlink():
        for path in sorted(root.rglob("*")):
            add_resource(path)
document = {
    "schema_version": 1,
    "owner": "naiveproxy-manager",
    "manager_version": manager_version,
    "created_at": datetime.now(timezone.utc).isoformat(),
    "resources": resources,
}
target.write_text(json.dumps(document, indent=2, sort_keys=True) + "\n", encoding="utf-8")
target.chmod(0o640)
PY
}

install_manifest() {
  local temp
  temp=$(mktemp "${RUNTIME_DIR}/manifest.XXXXXX")
  write_manifest "$temp"
  install_file_atomically "$temp" "$MANIFEST_FILE" 0640 root "$SERVICE_GROUP"
}

verify_panel_user_drift() {
  [[ -f "$MANIFEST_FILE" && ! -L "$MANIFEST_FILE" ]] || return 1
  assert_sensitive_file_security "$MANIFEST_FILE" 'manifest.json'
  "$(find_python)" - "$MANIFEST_FILE" "$CONFIG_DIR" "$SETTINGS_FILE" "$USERS_FILE" "$CADDY_CONFIG" "$PANEL_STATE_DIR" "$PANEL_STATUS_FILE" "$OUTPUT_DIR" <<'PY'
import hashlib
import json
import pathlib
import sys

manifest_path = pathlib.Path(sys.argv[1])
with manifest_path.open(encoding="utf-8") as fh:
    resources = json.load(fh).get("resources", {})
for raw in sys.argv[2:]:
    path = pathlib.Path(raw)
    expected = resources.get(str(path))
    if expected is None or path.is_symlink() or not path.exists():
        raise SystemExit(2)
    stat = path.stat()
    kind = "directory" if path.is_dir() else "file"
    if kind != expected.get("kind") or oct(stat.st_mode & 0o777) != expected.get("mode"):
        raise SystemExit(2)
    if stat.st_uid != expected.get("uid") or stat.st_gid != expected.get("gid"):
        raise SystemExit(2)
    if kind == "file" and hashlib.sha256(path.read_bytes()).hexdigest() != expected.get("sha256"):
        raise SystemExit(2)
PY
}

install_panel_user_manifest() {
  local temp
  temp=$(mktemp "${RUNTIME_DIR}/panel-user-manifest.XXXXXX")
  "$(find_python)" - "$MANIFEST_FILE" "$temp" "$SETTINGS_FILE" "$USERS_FILE" "$CADDY_CONFIG" "$PANEL_STATUS_FILE" "$CONFIG_DIR" "$PANEL_STATE_DIR" "$OUTPUT_DIR" <<'PY'
import hashlib
import json
import os
import pathlib
import sys

source, target, *paths = sys.argv[1:]
with open(source, encoding="utf-8") as fh:
    manifest = json.load(fh)
resources = manifest.setdefault("resources", {})
for raw in paths:
    path = pathlib.Path(raw)
    if path.is_symlink() or not path.exists():
        raise SystemExit("managed resource is missing or unsafe")
    stat = path.stat()
    kind = "directory" if path.is_dir() else "file"
    entry = {
        "kind": kind,
        "mode": oct(stat.st_mode & 0o777),
        "uid": stat.st_uid,
        "gid": stat.st_gid,
    }
    if kind == "file":
        entry["sha256"] = hashlib.sha256(path.read_bytes()).hexdigest()
    resources[str(path)] = entry
with open(target, "w", encoding="utf-8") as fh:
    json.dump(manifest, fh, indent=2, sort_keys=True)
    fh.write("\n")
os.chmod(target, 0o640)
PY
  install_file_atomically "$temp" "$MANIFEST_FILE" 0640 root "$SERVICE_GROUP"
}

verify_manifest_drift() {
  [[ -f "$MANIFEST_FILE" && ! -L "$MANIFEST_FILE" ]] || return 0
  local python_bin
  python_bin=$(find_python) || die 'Для проверки drift нужен Python 3.'
  "$python_bin" - "$MANIFEST_FILE" "$CONFIG_DIR" <<'PY'
import hashlib
import json
import os
import pathlib
import sys

with open(sys.argv[1], "r", encoding="utf-8") as fh:
    manifest = json.load(fh)
bad = []
for name, expected in manifest.get("resources", {}).items():
    path = pathlib.Path(name)
    if path.parent == pathlib.Path(sys.argv[2]) and (path.name in {"audit.lock", "audit-policy.json", "audit.jsonl", "audit.jsonl.1"} or path.name.startswith("audit.jsonl.")):
        continue
    expected_kind = expected.get("kind", "file")
    kind_matches = path.is_dir() if expected_kind == "directory" else path.is_file()
    if not kind_matches or path.is_symlink():
        bad.append(name)
        continue
    stat = path.stat()
    metadata_matches = (
        oct(stat.st_mode & 0o777) == expected.get("mode")
        and stat.st_uid == expected.get("uid")
        and stat.st_gid == expected.get("gid")
    )
    content_matches = (
        expected_kind == "directory"
        or hashlib.sha256(path.read_bytes()).hexdigest() == expected.get("sha256")
    )
    if not metadata_matches or not content_matches:
        bad.append(name)
if bad:
    for item in bad:
        print(item)
    raise SystemExit(2)
PY
}

prepare_admin_recovery_keys() {
  ADMIN_RECOVERY_STAGE=$(mktemp -d "${RUNTIME_DIR}/admin-recovery.XXXXXX")
  if [[ -e "$ADMIN_RECOVERY_KEY" || -L "$ADMIN_RECOVERY_KEY" || -e "$ADMIN_RECOVERY_PUBLIC_KEY" || -L "$ADMIN_RECOVERY_PUBLIC_KEY" ]]; then
    assert_sensitive_file_security "$ADMIN_RECOVERY_KEY" 'ключ восстановления администратора'
    [[ -f "$ADMIN_RECOVERY_PUBLIC_KEY" && ! -L "$ADMIN_RECOVERY_PUBLIC_KEY" ]] || die 'Публичный ключ восстановления отсутствует.'
    cp -- "$ADMIN_RECOVERY_KEY" "${ADMIN_RECOVERY_STAGE}/private.pem"
    openssl pkey -in "${ADMIN_RECOVERY_STAGE}/private.pem" -pubout -out "${ADMIN_RECOVERY_STAGE}/public.pem"
    cmp -s "${ADMIN_RECOVERY_STAGE}/public.pem" "$ADMIN_RECOVERY_PUBLIC_KEY" || die 'Ключи восстановления не совпадают.'
  else
    openssl genpkey -algorithm RSA -pkeyopt rsa_keygen_bits:3072 -out "${ADMIN_RECOVERY_STAGE}/private.pem" 2>/dev/null
    openssl pkey -in "${ADMIN_RECOVERY_STAGE}/private.pem" -pubout -out "${ADMIN_RECOVERY_STAGE}/public.pem"
  fi
}
install_admin_recovery_keys() {
  install_file_atomically "${ADMIN_RECOVERY_STAGE}/private.pem" "$ADMIN_RECOVERY_KEY" 0600 root root
  install_file_atomically "${ADMIN_RECOVERY_STAGE}/public.pem" "$ADMIN_RECOVERY_PUBLIC_KEY" 0644 root root
}
read_panel_basepath() {
  PANEL_BASEPATH=$("$(find_python)" -c 'import json,re,sys; v=json.load(open(sys.argv[1]))["base_path"]; assert re.fullmatch(r"[A-Za-z0-9_-]{32,64}",v); print(v)' "$PANEL_AUTH_FILE")
}
show_panel_credentials() {
  load_settings
  read_panel_basepath
  printf 'URL: https://%s/%s/login\n' "$DOMAIN" "$PANEL_BASEPATH"
  "$PANEL_BIN" -auth-file "$PANEL_AUTH_FILE" -admin-recovery-private-key "$ADMIN_RECOVERY_KEY" -show-admin | "$(find_python)" -c 'import json,sys; d=json.load(sys.stdin); print("Логин: "+json.dumps(d["username"],ensure_ascii=False)); print("Пароль: "+json.dumps(d["password"],ensure_ascii=False) if d.get("password") else "Пароль: не сохранён для восстановления. Смените его в панели или сгенерируйте новые данные.")'
}
change_panel_domains_flow() {
  load_settings
  load_users
  local old_domain=$DOMAIN old_probe=$PROBE_SECRET choice
  if [[ "${1:-}" == --yes ]]; then
    [[ -z "$2" ]] || DOMAIN=${2,,}
    [[ -z "$3" ]] || PROBE_SECRET=${3,,}
    validate_settings
  else
  choice=$(menu 'DNS-записи' 'Домен прокси и панели' 'Домен probe resistance' 'Оба домена' 'Назад')
  [[ "$choice" != 4 ]] || return 0
  if [[ "$choice" == 1 || "$choice" == 3 ]]; then prompt_domain "$old_domain"; fi
  if [[ "$choice" == 2 || "$choice" == 3 ]]; then prompt_probe_domain "$old_probe"; fi
  fi
  [[ "$DOMAIN" != "$PROBE_SECRET" ]] || die 'Домены должны различаться.'
  if [[ "$DOMAIN" == "$old_domain" && "$PROBE_SECRET" == "$old_probe" ]]; then info 'Домены не изменились.'; return 0; fi
  if [[ "${1:-}" != --yes ]]; then
    confirm 'Применить новые DNS-имена? Старые адреса подписок могут перестать работать.' 'no' || return 0
  fi
  PREVIOUS_DOMAIN=$old_domain
  validate_dns
  CLI_DOMAIN_CHANGE=1
  apply_panel_connection_state
  success 'DNS-имена обновлены. Используйте новые ссылки подключения.'
}

remove_legacy_management_link() {
  if [[ "$LEGACY_MANAGEMENT_COMMAND_PATH" != "$MANAGEMENT_COMMAND_PATH" && -L "$LEGACY_MANAGEMENT_COMMAND_PATH" && "$(readlink -- "$LEGACY_MANAGEMENT_COMMAND_PATH")" == "$SELF_INSTALL_PATH" ]]; then
    rm -f -- "$LEGACY_MANAGEMENT_COMMAND_PATH"
  fi
}

prepare_panel_auth_candidate() {
  ensure_runtime_dir
  PANEL_CREDENTIALS_FILE=''
  prepare_admin_recovery_keys
  if [[ -f "$PANEL_AUTH_FILE" && ! -L "$PANEL_AUTH_FILE" ]]; then
    PANEL_AUTH_CANDIDATE=$(mktemp "${RUNTIME_DIR}/panel-auth.XXXXXX")
    install -m 0600 -o root -g root -- "$PANEL_AUTH_FILE" "$PANEL_AUTH_CANDIDATE"
  else
    [[ -x "$PREPARED_PANEL_CANDIDATE" ]] || die 'Сначала необходимо собрать бинарный файл панели.'
    # The initializer refuses to overwrite an existing auth file. Create a
    # private staging directory, then pass a path that does not exist yet.
    local auth_stage_dir
    auth_stage_dir=$(mktemp -d "${RUNTIME_DIR}/panel-auth.XXXXXX")
    PANEL_AUTH_CANDIDATE="${auth_stage_dir}/panel-auth.json"
    PANEL_CREDENTIALS_FILE=$(mktemp "${RUNTIME_DIR}/panel-first-login.XXXXXX")
    chmod 0600 "$PANEL_CREDENTIALS_FILE"
    "$PREPARED_PANEL_CANDIDATE" -init-admin -auth-file "$PANEL_AUTH_CANDIDATE" -admin-recovery-public-key "${ADMIN_RECOVERY_STAGE}/public.pem" >"$PANEL_CREDENTIALS_FILE"
  fi
  PANEL_BASEPATH=$("$(find_python)" - "$PANEL_AUTH_CANDIDATE" <<'PY'
import json, re, sys
with open(sys.argv[1], encoding="utf-8") as fh:
    value = json.load(fh).get("base_path", "")
if not re.fullmatch(r"[A-Za-z0-9_-]{32,64}", value):
    raise SystemExit("invalid panel base path in auth file")
print(value)
PY
)
  chmod 0600 "$PANEL_AUTH_CANDIDATE"
}

prepare_plan_artifacts() {
  ensure_runtime_dir
  PREPARED_PLAN_FILE=$(mktemp "${RUNTIME_DIR}/plan.XXXXXX")
  PREPARED_USERS_FILE=$(mktemp "${RUNTIME_DIR}/users.XXXXXX")
  PREPARED_CADDY_FILE=$(mktemp "${RUNTIME_DIR}/Caddyfile.XXXXXX")
  write_plan_json "$PREPARED_PLAN_FILE"
  write_users_file "$PREPARED_USERS_FILE"
  render_caddyfile "$PREPARED_PLAN_FILE" "$PREPARED_USERS_FILE" "$PANEL_BASEPATH" >"$PREPARED_CADDY_FILE"
  chmod 0600 "$PREPARED_PLAN_FILE" "$PREPARED_USERS_FILE" "$PREPARED_CADDY_FILE"
}

apply_installation() {
  local candidate_binary=$1
  local plan_file=$2
  local users_file=$3
  local caddy_file=$4
  # Fail closed before the first managed mutation, independently of errexit.
  require_prepared_panel "${5:-fresh}" || { error 'Установка запрещена: панель не прошла обязательные проверки.'; return 1; }

  update_progress backup
  # Service identities must exist before transaction snapshots and file installation.
  ensure_service_identity
  ensure_panel_identity
  begin_transaction
  update_progress apply
  install_layout
  install_admin_recovery_keys
  prepare_tls_assets
  replace_static_site
  if [[ "$candidate_binary" != "$CADDY_BIN" ]]; then
    install_file_atomically "$candidate_binary" "$CADDY_BIN" 0755 root root
  fi
  install_candidate_panel "$PREPARED_PANEL_CANDIDATE"
  install_candidate_bridge "$PREPARED_BRIDGE_CANDIDATE"
  install_candidate_panel_auth "$PANEL_AUTH_CANDIDATE"
  install_candidate_config "$plan_file" "$users_file" "$caddy_file"
  maybe_fail 'config_committed'
  install_candidate_panel_service
  install_candidate_bridge_service
  install_candidate_service || { error 'Установка защиты Caddy не завершена.'; return 1; }
  validate_live_candidate
  apply_firewall
  install_self_copy

  systemctl enable "$BRIDGE_SERVICE_NAME" >/dev/null
  systemctl restart "$BRIDGE_SERVICE_NAME"
  systemctl is-active --quiet "$BRIDGE_SERVICE_NAME" || die 'Manager bridge не запустился.'
  systemctl enable "$PANEL_SERVICE_NAME" >/dev/null
  systemctl restart "$PANEL_SERVICE_NAME"
  maybe_fail 'panel_started'
  systemctl enable "$SERVICE_NAME" >/dev/null
  systemctl restart "$SERVICE_NAME"
  /usr/sbin/nft list table inet naiveproxy_egress >/dev/null ||
    { error 'Защита исходящих соединений Caddy не активна.'; return 1; }
  maybe_fail 'service_started'
  update_progress health
  run_local_health_checks

  replace_client_bundle "$plan_file" "$users_file"
  maybe_fail 'client_bundle_written'
  update_progress commit
  write_installed_release
  install_manifest
  commit_transaction
  prune_completed_update_snapshots "$CURRENT_BACKUP" || warn 'Не удалось очистить старые автоматические снимки; установка сохранена.'
  remove_legacy_management_link
  if [[ -n "$PANEL_CREDENTIALS_FILE" && -f "$PANEL_CREDENTIALS_FILE" ]]; then
    local panel_login panel_password panel_url python_bin
    python_bin=$(find_python)
    panel_login=$("$python_bin" -c 'import json,sys; print(json.load(open(sys.argv[1], encoding="utf-8"))["username"])' "$PANEL_CREDENTIALS_FILE")
    panel_password=$("$python_bin" -c 'import json,sys; print(json.load(open(sys.argv[1], encoding="utf-8"))["password"])' "$PANEL_CREDENTIALS_FILE")
    panel_url="https://${DOMAIN}/${PANEL_BASEPATH}/login"
    printf '\nДоступ к панели (сохраните эти данные сейчас):\nURL: %s\nЛогин: %s\nПароль: %s\n\n' "$panel_url" "$panel_login" "$panel_password" >&2
  fi
}

prompt_domain() {
  local default_value=${1:-}
  local value
  while true; do
    value=$(prompt_value '1-я DNS-запись для прокси и панели (A/AAAA)' "$default_value")
    value=${value,,}
    if is_valid_domain "$value"; then
      DOMAIN=$value
      return 0
    fi
    warn 'Укажите домен в формате proxy.example.com.'
  done
}

prompt_probe_domain() {
  local default_value=${1:-}
  local value
  while true; do
    value=$(prompt_value '2-я DNS-запись для probe resistance (A/AAAA)' "$default_value")
    value=${value,,}
    if is_valid_domain "$value" && [[ "$value" != "${DOMAIN,,}" ]]; then
      PROBE_SECRET=$value
      PROBE_MODE='secret_domain'
      return 0
    fi
    warn 'Укажите второй домен. Он должен отличаться от адреса прокси.'
  done
}

prompt_acme_email() {
  local default_value=${1:-}
  local value
  while true; do
    value=$(prompt_value 'Email для уведомлений ACME (можно оставить пустым)' "$default_value")
    if is_valid_email_or_empty "$value"; then
      ACME_EMAIL=$value
      return 0
    fi
    warn 'Некорректный email.'
  done
}

prompt_count() {
  local label=$1
  local default_value=${2:-1}
  local value
  while true; do
    value=$(prompt_value "$label" "$default_value")
    if is_valid_count "$value"; then
      printf '%s' "$((10#$value))"
      return 0
    fi
    warn 'Введите число от 1 до 500.'
  done
}

prompt_positive_int() {
  local label=$1
  local default_value=$2
  local value
  while true; do
    value=$(prompt_value "$label" "$default_value")
    if is_valid_positive_int "$value"; then
      printf '%s' "$((10#$value))"
      return 0
    fi
    warn 'Введите положительное целое число.'
  done
}

prompt_duration() {
  local label=$1
  local default_value=$2
  local value
  while true; do
    value=$(prompt_value "$label" "$default_value")
    if is_valid_duration "$value"; then
      printf '%s' "$value"
      return 0
    fi
    warn 'Используйте формат 500ms, 30s, 2m или 1h.'
  done
}

collect_manual_users() {
  local count=$1
  USERNAMES=()
  PASSWORDS=()
  local index username password
  for ((index = 1; index <= count; index++)); do
    while true; do
      username=$(prompt_value "Логин пользователя ${index}")
      is_valid_username "$username" || {
        warn 'Логин: 1–64 символа A-Z, a-z, 0-9, точка, _ или -.'
        continue
      }
      username_exists "$username" && {
        warn 'Такой логин уже добавлен.'
        continue
      }
      break
    done
    while true; do
      password=$(prompt_secret "Пароль пользователя ${username}")
      is_valid_password "$password" || {
        warn 'Пароль: 12–128 URI-safe ASCII символов без пробелов, кавычек и двоеточия.'
        continue
      }
      break
    done
    USERNAMES+=("$username")
    PASSWORDS+=("$password")
  done
}

collect_imported_users() {
  local path
  while true; do
    path=$(prompt_value 'Абсолютный путь к TSV-файлу login<TAB>password')
    if is_safe_absolute_path "$path" && [[ -f "$path" && ! -L "$path" ]]; then
      load_users "$path"
      return 0
    fi
    warn 'Нужен обычный абсолютный файл, не symlink.'
  done
}

collect_users() {
  local allow_keep=${1:-false}
  local choice count prefix
  local -a labels=(
    'Сгенерировать логины и стойкие пароли'
    'Ввести логины и пароли вручную'
    'Импортировать защищённый TSV'
  )
  if [[ "$allow_keep" == 'true' && ${#USERNAMES[@]} -gt 0 ]]; then
    labels+=("Сохранить текущих пользователей (${#USERNAMES[@]})")
  fi
  choice=$(menu 'Пользователи и доступы' "${labels[@]}")
  case "$choice" in
    1)
      count=$(prompt_count 'Количество пользователей' '1')
      while true; do
        prefix=$(prompt_value 'Префикс логинов' 'user')
        is_valid_username "$prefix" && break
        warn 'Недопустимый префикс.'
      done
      create_generated_users 1 user
      ;;
    2)
      count=$(prompt_count 'Количество пользователей' '1')
      collect_manual_users "$count"
      ;;
    3)
      collect_imported_users
      ;;
    4)
      [[ "$allow_keep" == 'true' ]] || die 'Некорректный выбор пользователей.'
      validate_user_arrays || die 'Текущий набор пользователей повреждён.'
      ;;
    *) die 'Некорректный выбор пользователей.' ;;
  esac
}

collect_tls() {
  local choice
  choice=$(menu 'Настройка TLS' \
    'Автоматический публичный сертификат Caddy/ACME' \
    'Существующие fullchain.pem и private key')
  if [[ "$choice" == '1' ]]; then
    TLS_MODE='acme'
    SOURCE_CERT_PATH=''
    SOURCE_KEY_PATH=''
    prompt_acme_email "$ACME_EMAIL"
  else
    TLS_MODE='existing'
    while true; do
      SOURCE_CERT_PATH=$(prompt_value 'Абсолютный путь к fullchain.pem' "$SOURCE_CERT_PATH")
      is_safe_absolute_path "$SOURCE_CERT_PATH" && break
      warn 'Некорректный абсолютный путь.'
    done
    while true; do
      SOURCE_KEY_PATH=$(prompt_value 'Абсолютный путь к private key' "$SOURCE_KEY_PATH")
      is_safe_absolute_path "$SOURCE_KEY_PATH" && break
      warn 'Некорректный абсолютный путь.'
    done
    ACME_EMAIL=''
  fi
}

collect_transport() {
  local choice
  choice=$(menu 'Сетевой протокол' \
    'HTTPS / HTTP/2 (TCP 443)' \
    'HTTPS / HTTP/2 + QUIC / HTTP/3 (TCP и UDP 443)')
  if [[ "$choice" == '1' ]]; then
    HTTP3_ENABLED='false'
  else
    HTTP3_ENABLED='true'
  fi
}

collect_decoy() {
  local choice
  choice=$(menu 'Содержимое основного домена' \
    'Встроенный многофайловый сайт-заглушка' \
    'Reverse proxy на существующий HTTPS-сайт' \
    'Перенаправление на другой HTTPS-сайт' \
    'Нейтральный ответ 404')
  case "$choice" in
    1)
      DECOY_MODE='static'
      DECOY_UPSTREAM=''
      DECOY_REDIRECT=''
      DECOY_TITLE=$(prompt_value 'Заголовок сайта' "${DECOY_TITLE:-Welcome}")
      ;;
    2)
      DECOY_MODE='reverse_proxy'
      while true; do
        DECOY_UPSTREAM=$(prompt_value 'HTTPS URL upstream-сайта' "$DECOY_UPSTREAM")
        is_valid_decoy_url "$DECOY_UPSTREAM" && break
        warn 'Нужен HTTPS URL без пробелов и кавычек.'
      done
      ;;
    3)
      DECOY_MODE='redirect'
      while true; do
        DECOY_REDIRECT=$(prompt_value 'HTTPS URL перенаправления' "$DECOY_REDIRECT")
        is_valid_decoy_url "$DECOY_REDIRECT" && break
        warn 'Нужен HTTPS URL без пробелов и кавычек.'
      done
      ;;
    4)
      DECOY_MODE='respond'
      ;;
  esac
}

collect_target_ports() {
  local choice value
  choice=$(menu 'Доступные порты для исходящих подключений' \
    'Только web: 80 и 443 (рекомендуется)' \
    'Расширенный безопасный набор' \
    'Собственный список' \
    'Без ограничения портов (опаснее)')
  case "$choice" in
    1)
      TARGET_PORTS_MODE='web'
      TARGET_PORTS='80 443'
      ;;
    2)
      TARGET_PORTS_MODE='common'
      TARGET_PORTS='53 80 123 443 465 587 853 993 995 5222 5223 8080 8443'
      ;;
    3)
      TARGET_PORTS_MODE='custom'
      while true; do
        value=$(prompt_value 'Порты через пробел или запятую' "$TARGET_PORTS")
        if validate_port_list "$value"; then
          TARGET_PORTS=$(normalize_space_list "$value")
          break
        fi
        warn 'Некорректный список портов.'
      done
      ;;
    4)
      TARGET_PORTS_MODE='unrestricted'
      TARGET_PORTS=''
      warn 'Без ports-ограничения пользователи смогут обращаться к любому внешнему TCP-порту.'
      ;;
  esac
}

collect_acl() {
  local choice value
  choice=$(menu 'Правила доступа к адресам назначения' \
    'Усиленная блокировка private/link-local/metadata (рекомендуется)' \
    'Усиленная блокировка + собственный deny-list' \
    'Разрешать только собственный allow-list')
  case "$choice" in
    1)
      ACL_MODE='hardened'
      ACL_CUSTOM=''
      ;;
    2)
      ACL_MODE='custom_deny'
      while true; do
        value=$(prompt_value 'CIDR/домены для дополнительной блокировки')
        if validate_acl_list "$value"; then
          ACL_CUSTOM=$(normalize_space_list "$value")
          break
        fi
        warn 'Некорректный ACL.'
      done
      ;;
    3)
      ACL_MODE='allowlist'
      while true; do
        value=$(prompt_value 'Разрешённые CIDR/домены')
        if validate_acl_list "$value"; then
          ACL_CUSTOM=$(normalize_space_list "$value")
          break
        fi
        warn 'Некорректный ACL.'
      done
      ;;
  esac
}

collect_probe_and_pac() {
  local choice
  choice=$(menu 'Защита от обнаружения прокси' \
    'Неверная авторизация незаметно попадает на обычный сайт' \
    'Секретный домен для browser-auth challenge')
  if [[ "$choice" == '1' ]]; then
    PROBE_MODE='fallthrough'
    PROBE_SECRET=''
  else
    PROBE_MODE='secret_domain'
    while true; do
      PROBE_SECRET=$(prompt_secret 'Secret-domain (ввод скрыт)')
      is_valid_domain "$PROBE_SECRET" && break
      warn 'Некорректный secret-domain.'
    done
  fi

  if confirm 'Создать секретный PAC endpoint?' 'no'; then
    PAC_ENABLED='true'
    PAC_PATH="/$(generate_secret_label)/proxy.pac"
  else
    PAC_ENABLED='false'
    PAC_PATH=''
  fi
}

collect_upstream() {
  local choice
  choice=$(menu 'Маршрут внешнего трафика' \
    'Напрямую с этого VPS' \
    'Через следующий HTTPS/SOCKS5 proxy hop')
  if [[ "$choice" == '1' ]]; then
    UPSTREAM_URL=''
  else
    while true; do
      UPSTREAM_URL=$(prompt_secret 'Upstream URL (ввод скрыт; значение сохранится в root-owned config)')
      is_valid_upstream_url "$UPSTREAM_URL" && break
      warn 'Разрешены https://remote или http/socks5 на 127.0.0.1 без пробелов и кавычек.'
    done
    TARGET_PORTS_MODE='unrestricted'
    TARGET_PORTS=''
    ACL_MODE='plugin_default'
    ACL_CUSTOM=''
    warn 'Upstream несовместим с ports/ACL плагина; эти ограничения отключены.'
  fi
}

collect_quick_configuration() {
  local existing=${1:-false}
  INSTALL_MODE='quick'
  SERVER_BUILD_MODE='source_patched'
  prompt_domain "$DOMAIN"
  prompt_probe_domain "$PROBE_SECRET"
  TLS_MODE='acme'
  ACME_EMAIL=''
  if [[ "$existing" == 'true' ]]; then
    validate_user_arrays || die 'Текущий набор пользователей повреждён.'
    info "Сохранено существующих пользователей: ${#USERNAMES[@]}."
  else
    USERNAMES=()
    PASSWORDS=()
    info 'Новая установка будет создана без учётных записей; прокси останется выключенным до добавления первого пользователя.'
  fi
  HTTP3_ENABLED='false'
  AUTO_HTTPS_REDIRECTS='true'
  DECOY_MODE='static'
  DECOY_TITLE='Web Service'
  PROBE_MODE='secret_domain'
  PAC_ENABLED='false'
  HIDE_IP='true'
  HIDE_VIA='true'
  TARGET_PORTS_MODE='web'
  TARGET_PORTS='80 443'
  ACL_MODE='hardened'
  ACL_CUSTOM=''
  UPSTREAM_URL=''
  DIAL_TIMEOUT='30s'
  MAX_IDLE_CONNS='256'
  MAX_IDLE_CONNS_PER_HOST='8'
  MANAGE_UFW='true'
  OPEN_HTTP_PORT='true'
}

collect_guided_configuration() {
  local allow_keep=${1:-false}
  INSTALL_MODE='guided'
  SERVER_BUILD_MODE='source_patched'
  prompt_domain "$DOMAIN"
  collect_tls
  collect_transport
  if [[ "$allow_keep" == 'true' ]]; then
    validate_user_arrays || die 'Текущий набор пользователей повреждён.'
  else
    USERNAMES=()
    PASSWORDS=()
  fi
  collect_decoy
  collect_target_ports
  collect_acl
  collect_probe_and_pac
  HIDE_IP='true'
  HIDE_VIA='true'
  UPSTREAM_URL=''
  DIAL_TIMEOUT='30s'
  MAX_IDLE_CONNS='256'
  MAX_IDLE_CONNS_PER_HOST='8'
  MANAGE_UFW='true'
  OPEN_HTTP_PORT='true'
}

collect_expert_configuration() {
  local allow_keep=${1:-false}
  INSTALL_MODE='expert'
  prompt_domain "$DOMAIN"
  collect_tls
  collect_transport
  if [[ "$allow_keep" == 'true' ]]; then
    validate_user_arrays || die 'Текущий набор пользователей повреждён.'
  else
    USERNAMES=()
    PASSWORDS=()
  fi
  collect_decoy
  collect_probe_and_pac
  collect_upstream
  if [[ -z "$UPSTREAM_URL" ]]; then
    collect_target_ports
    collect_acl
  fi
  confirm 'Скрывать IP пользователя в Forwarded?' 'yes' && HIDE_IP='true' || HIDE_IP='false'
  confirm 'Удалять Via header?' 'yes' && HIDE_VIA='true' || HIDE_VIA='false'
  confirm 'Оставить автоматический HTTP→HTTPS redirect?' 'yes' &&
    AUTO_HTTPS_REDIRECTS='true' || AUTO_HTTPS_REDIRECTS='false'
  confirm 'Открывать TCP/80 в UFW?' 'yes' && OPEN_HTTP_PORT='true' || OPEN_HTTP_PORT='false'
  confirm 'Синхронизировать правила активного UFW?' 'yes' && MANAGE_UFW='true' || MANAGE_UFW='false'
  DIAL_TIMEOUT=$(prompt_duration 'Таймаут подключения к сайту назначения' "$DIAL_TIMEOUT")
  MAX_IDLE_CONNS=$(prompt_positive_int 'Максимум idle-соединений всего' "$MAX_IDLE_CONNS")
  MAX_IDLE_CONNS_PER_HOST=$(prompt_positive_int 'Максимум idle-соединений на host' "$MAX_IDLE_CONNS_PER_HOST")
  SERVER_BUILD_MODE='source_patched'
  info "Используется сборка Caddy ${CADDY_CORE_VERSION} с локальным модулем forwardproxy."
}

usage_file_needs_schema_migration() {
  [[ -f "$USER_USAGE_FILE" && ! -L "$USER_USAGE_FILE" ]] || return 1
  local python_bin
  python_bin=$(find_python) || return 0
  "$python_bin" - "$USER_USAGE_FILE" <<'PY'
import json
import sys

try:
    with open(sys.argv[1], "r", encoding="utf-8") as stream:
        document = json.load(stream)
except Exception:
    # An unreadable or malformed usage file must not be silently accepted
    # by reusing an old binary; force the normal validated rebuild path.
    raise SystemExit(0)

if not isinstance(document, dict) or not isinstance(document.get("users"), dict):
    raise SystemExit(0)

required = {
    "used_bytes",
    "uploaded_bytes",
    "downloaded_bytes",
    "active_sessions",
    "last_seen",
    "last_remote_ip",
    "last_user_agent",
    "active_device_details",
    "last_country_code",
    "last_country",
    "last_region",
    "last_city",
    "last_asn",
    "last_as_organization",
}
for record in document["users"].values():
    if not isinstance(record, dict) or not required.issubset(record):
        raise SystemExit(0)

raise SystemExit(1)
PY
}

stage_installed_binary() {
  [[ -x "$CADDY_BIN" && ! -L "$CADDY_BIN" ]] || return 1
  caddy_has_forwardproxy "$CADDY_BIN" || return 1
  # A legacy usage JSON requires the new startup migration code. Do not reuse
  # the currently installed binary even if it already accepts policy_file
  # and usage_file; rebuild Caddy from the pinned forwardproxy source instead.
  usage_file_needs_schema_migration && return 1
  # Force a source rebuild during install/update when the installed binary
  # predates per-user policy and traffic accounting support.
  caddy_has_user_accounting "$CADDY_BIN" || return 1
  local installed_version
  if [[ -f "${PANEL_STATE_DIR}/release.json" ]]; then
    local installed_forwardproxy
    installed_forwardproxy=$("$(find_python)" -c 'import json,sys; print(json.load(open(sys.argv[1])).get("forwardproxy",""))' "${PANEL_STATE_DIR}/release.json") || return 1
    [[ "$installed_forwardproxy" == "$FORWARDPROXY_SOURCE_REF" ]] || return 1
  else
    # The legacy installation has no verifiable module revision. Rebuild once.
    return 1
  fi
  installed_version=$(caddy_cli "$CADDY_BIN" version 2>/dev/null) || return 1
  grep -Fq "${CADDY_CORE_VERSION}" <<<"$installed_version" || return 1
  # The global installer lock protects this validated live binary. Reuse
  # the path instead of copying it into /run (which can be RAM-backed).
  printf '%s' "$CADDY_BIN"
}

confirm_drift_if_needed() {
  local drift_output
  if ! drift_output=$(verify_manifest_drift 2>&1); then
    warn 'Управляемые файлы изменены вне менеджера:'
    printf '%s\n' "$drift_output" >&2
    confirm 'Принять текущие изменения и продолжить?' 'no' ||
      die 'Операция отменена из-за config drift.'
  fi
}

run_preflight() {
  check_supported_platform
  check_unmanaged_conflicts
  check_port_conflicts
  validate_dns
  if [[ "$TLS_MODE" == 'existing' ]]; then
    validate_existing_certificate
  fi
  success 'Preflight завершён без блокирующих ошибок.'
}

run_install_flow() {
  local existing='false'
  if [[ -f "$SETTINGS_FILE" && -f "$USERS_FILE" ]]; then
    existing='true'
    load_settings
    load_users
    confirm_drift_if_needed
  fi

  collect_quick_configuration "$existing"

  validate_settings
  validate_user_arrays || die 'Невалидный набор пользователей.'
  install_dependencies
  run_preflight

  local candidate_binary
  if [[ "$existing" == 'true' ]]; then
    prune_completed_update_snapshots || warn 'Не удалось очистить старые автоматические снимки перед сборкой.'
    candidate_binary=$(stage_installed_binary || true)
  fi
  if [[ -z "${candidate_binary:-}" ]]; then
    prepare_candidate_binary
    candidate_binary=$PREPARED_CANDIDATE
  fi
  prepare_panel_binary
  require_prepared_panel fresh || { error 'Обновление остановлено: обязательные тесты не пройдены.'; return 1; }
  prepare_panel_auth_candidate

  local -a artifacts=()
  prepare_plan_artifacts
  artifacts=("$PREPARED_PLAN_FILE" "$PREPARED_USERS_FILE" "$PREPARED_CADDY_FILE")
  [[ -s "${artifacts[0]}" && -s "${artifacts[1]}" && -s "${artifacts[2]}" ]] ||
    die 'Не удалось подготовить plan artifacts.'
  apply_installation "$candidate_binary" "${artifacts[0]}" "${artifacts[1]}" "${artifacts[2]}"
}

append_generated_users() {
  local count=$1
  local prefix=$2
  local index=1 added=0 username
  while (( added < count )); do
    printf -v username '%s-%03d' "$prefix" "$index"
    ((++index))
    username_exists "$username" && continue
    is_valid_username "$username" || die "Невалидное сгенерированное имя: ${username}"
    USERNAMES+=("$username")
    PASSWORDS+=("$(generate_password)")
    ((++added))
  done
}

append_manual_users() {
  local count=$1
  local index username password
  for ((index = 1; index <= count; index++)); do
    while true; do
      username=$(prompt_value "Новый логин ${index}")
      is_valid_username "$username" || {
        warn 'Недопустимый логин.'
        continue
      }
      username_exists "$username" && {
        warn 'Такой логин уже существует.'
        continue
      }
      break
    done
    while true; do
      password=$(prompt_secret "Пароль ${username}")
      is_valid_password "$password" && break
      warn 'Пароль не соответствует безопасному формату.'
    done
    USERNAMES+=("$username")
    PASSWORDS+=("$password")
  done
}

apply_state_change() {
  local action_label=$1
  validate_settings
  validate_user_arrays || die 'Невалидный набор пользователей.'
  confirm "${action_label}?" 'no' || die 'Изменения не применены.'
  confirm_drift_if_needed
  check_port_conflicts

  local candidate_binary
  candidate_binary=$(stage_installed_binary) || die 'Установленный Caddy не прошёл проверку.'
  if [[ -x "$PANEL_BIN" && -x "$BRIDGE_BIN" ]]; then stage_installed_panel_binary; else prepare_panel_binary; fi
  require_prepared_panel reuse || { error 'Панель не подготовлена.'; return 1; }
  prepare_panel_auth_candidate
  local -a artifacts=()
  prepare_plan_artifacts
  artifacts=("$PREPARED_PLAN_FILE" "$PREPARED_USERS_FILE" "$PREPARED_CADDY_FILE")
  [[ -s "${artifacts[0]}" && -s "${artifacts[1]}" && -s "${artifacts[2]}" ]] ||
    die 'Не удалось подготовить plan artifacts.'
  apply_installation "$candidate_binary" "${artifacts[0]}" "${artifacts[1]}" "${artifacts[2]}" reuse
}

parse_panel_connection_change_request() {
  local parsed
  # shellcheck disable=SC2016
  parsed=$("$(find_python)" -c '
import json
import re
import sys

def unique_object(pairs):
    result = {}
    for key, value in pairs:
        if key in result:
            raise ValueError("duplicate key")
        result[key] = value
    return result

try:
    request = json.load(sys.stdin, object_pairs_hook=unique_object)
    if type(request) is not dict or set(request) != {"operation", "payload"}:
        raise ValueError("invalid request")
    payload = request["payload"]
    if request["operation"] != "connection.update" or type(payload) is not dict or set(payload) != {"domain", "http3"}:
        raise ValueError("invalid operation")
    domain = payload["domain"]
    http3 = payload["http3"]
    if type(domain) is not str or type(http3) is not bool:
        raise ValueError("invalid types")
    domain = domain.lower()
    if domain.endswith("."):
        domain = domain[:-1]
    labels = domain.split(".")
    if len(domain) < 4 or len(domain) > 253 or len(labels) < 2 or any(
        not label or len(label) > 63 or not re.fullmatch(r"[a-z0-9](?:[a-z0-9-]*[a-z0-9])?", label)
        for label in labels
    ):
        raise ValueError("invalid domain")
    print(domain)
    print("true" if http3 else "false")
except Exception:
    raise SystemExit("invalid panel connection request")
') || die 'Запрос изменения подключения имеет неверный формат.'
  mapfile -t PANEL_CONNECTION_REQUEST_FIELDS <<<"$parsed"
  (( ${#PANEL_CONNECTION_REQUEST_FIELDS[@]} == 2 )) || die 'Запрос изменения подключения неполон.'
}

validate_connection_dns() {
  local previous_domain=$1
  local previous_a current_a previous_aaaa current_aaaa
  previous_a=$(dig +short A "$previous_domain" | awk '/^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$/ {print}' | sort -u)
  current_a=$(dig +short A "$DOMAIN" | awk '/^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$/ {print}' | sort -u)
  [[ -n "$previous_a" && -n "$current_a" && "$previous_a" == "$current_a" ]] ||
    die "A-записи нового домена должны совпадать с адресами действующего домена ${previous_domain}."
  previous_aaaa=$(dig +short AAAA "$previous_domain" | awk '/:/ {print tolower($0)}' | sort -u)
  current_aaaa=$(dig +short AAAA "$DOMAIN" | awk '/:/ {print tolower($0)}' | sort -u)
  [[ "$previous_aaaa" == "$current_aaaa" ]] ||
    die "AAAA-записи нового домена должны совпадать с адресами действующего домена ${previous_domain}."
  success "DNS нового домена ${DOMAIN} совпадает с текущим серверным адресом."
}
apply_panel_connection_state() {
  validate_settings
  validate_user_arrays || die 'Невалидный набор пользователей.'
  verify_manifest_drift >/dev/null 2>&1 ||
    die 'Обнаружено внешнее изменение управляемых файлов; изменение подключения остановлено.'
  if [[ ! -x "$CADDY_BIN" || -L "$CADDY_BIN" ]] || ! caddy_has_forwardproxy "$CADDY_BIN"; then
    die 'Установленный Caddy не прошёл проверку.'
  fi
  if [[ "$TLS_MODE" == 'existing' ]]; then
    validate_existing_certificate
  fi
  if [[ "$CLI_DOMAIN_CHANGE" != 1 ]]; then validate_connection_dns "$PREVIOUS_DOMAIN"; fi
  PANEL_BASEPATH=$("$(find_python)" - "$CADDY_CONFIG" <<'PY'
import re
import sys
with open(sys.argv[1], encoding="utf-8") as fh:
    text = fh.read()
match = re.search(r'handle_path "/([A-Za-z0-9_-]{32,64})/\*" \{', text)
if not match:
    raise SystemExit("panel base path could not be read from managed Caddyfile")
print(match.group(1))
PY
)
  local -a artifacts=()
  prepare_plan_artifacts
  artifacts=("$PREPARED_PLAN_FILE" "$PREPARED_USERS_FILE" "$PREPARED_CADDY_FILE")
  [[ -s "${artifacts[0]}" && -s "${artifacts[1]}" && -s "${artifacts[2]}" ]] ||
    die 'Не удалось подготовить новую конфигурацию подключения.'

  begin_transaction
  install_candidate_config "${artifacts[0]}" "${artifacts[1]}" "${artifacts[2]}"
  replace_static_site
  maybe_fail 'config_committed'
  validate_panel_user_candidate
  systemctl restart "$SERVICE_NAME"
  service_is_active || die 'Служба прокси не запустилась после изменения подключения.'
  maybe_fail 'service_started'
  apply_firewall
  wait_for_tls_and_decoy
  if [[ "$CLI_DOMAIN_CHANGE" == 1 ]]; then wait_for_decoy_domain_tls "$PROBE_SECRET"; fi
  run_panel_user_health_checks
  replace_client_bundle "${artifacts[0]}" "${artifacts[1]}"
  maybe_fail 'client_bundle_written'
  install_manifest
  commit_transaction
}


# Decoy changes must not rewrite proxy credentials, client bundles, TLS state,
# firewall, panel state or the installed bridge. Scope both the integrity check
# and rollback to the files that this operation actually modifies.
verify_decoy_drift() {
  assert_sensitive_file_security "$MANIFEST_FILE" 'manifest.json'
  "$(find_python)" - "$MANIFEST_FILE" "$SETTINGS_FILE" "$USERS_FILE" "$CADDY_CONFIG" "${CONFIG_DIR}/decoys" <<'PY'
import hashlib,json,pathlib,stat,sys
manifest,*paths=sys.argv[1:]
resources=json.load(open(manifest,encoding="utf-8"))["resources"]
root=pathlib.Path(paths.pop())
for raw in paths:
    p=pathlib.Path(raw)
    expected=resources.get(raw)
    st=p.lstat()
    if not expected or not stat.S_ISREG(st.st_mode) or st.st_uid!=expected.get("uid") or st.st_gid!=expected.get("gid") or oct(stat.S_IMODE(st.st_mode))!=expected.get("mode") or hashlib.sha256(p.read_bytes()).hexdigest()!=expected.get("sha256"):
        raise SystemExit("managed configuration differs: "+p.name)
if root.exists() or root.is_symlink():
    for p in [root,*root.rglob("*")]:
        st=p.lstat()
        if st.st_uid!=0 or st.st_mode&0o022 or not (stat.S_ISDIR(st.st_mode) or stat.S_ISREG(st.st_mode)):
            raise SystemExit("unsafe decoy path")
        expected=resources.get(str(p))
        if expected and (st.st_uid!=expected.get("uid") or st.st_gid!=expected.get("gid") or oct(stat.S_IMODE(st.st_mode))!=expected.get("mode") or (stat.S_ISREG(st.st_mode) and hashlib.sha256(p.read_bytes()).hexdigest()!=expected.get("sha256"))):
            raise SystemExit("managed decoy file differs")
for name in resources:
    if name==str(root) or name.startswith(str(root)+"/"):
        if not pathlib.Path(name).exists(): raise SystemExit("managed decoy file is missing")
PY
}

install_decoy_manifest() {
  local temp
  temp=$(mktemp "${RUNTIME_DIR}/decoy-manifest.XXXXXX")
  "$(find_python)" - "$MANIFEST_FILE" "$temp" "$CADDY_CONFIG" "${CONFIG_DIR}/decoys" <<'PY'
import hashlib,json,pathlib,stat,sys
source,target,caddy,root=sys.argv[1:]
doc=json.load(open(source,encoding="utf-8"));resources=doc["resources"]
for name in list(resources):
    if name==root or name.startswith(root+"/"): del resources[name]
root=pathlib.Path(root)
for p in [pathlib.Path(caddy),root,*sorted(root.rglob("*"))]:
    st=p.lstat()
    if not (stat.S_ISREG(st.st_mode) or stat.S_ISDIR(st.st_mode)): raise SystemExit("unsafe decoy manifest path")
    entry={"kind":"directory" if stat.S_ISDIR(st.st_mode) else "file","uid":st.st_uid,"gid":st.st_gid,"mode":oct(stat.S_IMODE(st.st_mode))}
    if stat.S_ISREG(st.st_mode):entry["sha256"]=hashlib.sha256(p.read_bytes()).hexdigest()
    resources[str(p)]=entry
with open(target,"w",encoding="utf-8") as f:json.dump(doc,f,indent=2,sort_keys=True);f.write("\n")
PY
  install_file_atomically "$temp" "$MANIFEST_FILE" 0640 root "$SERVICE_GROUP"
}

begin_decoy_transaction() {
  install -d -m 0700 -o root -g root -- "$BACKUP_ROOT"
  CURRENT_BACKUP=$(mktemp -d "${BACKUP_ROOT}/decoy-transaction-$(date -u +%Y%m%dT%H%M%SZ)-XXXXXX")
  chmod 0700 "$CURRENT_BACKUP"
  install -d -m 0700 -- "${CURRENT_BACKUP}/payload"
  : >"${CURRENT_BACKUP}/present.list"
  service_is_active && SERVICE_WAS_ACTIVE=1 || SERVICE_WAS_ACTIVE=0
  printf 'service_active=%s\n' "$SERVICE_WAS_ACTIVE" >"${CURRENT_BACKUP}/service.state"
  snapshot_target 'decoy-sites' "${CONFIG_DIR}/decoys"
  snapshot_target 'panel-caddyfile' "$CADDY_CONFIG"
  snapshot_target 'panel-manifest' "$MANIFEST_FILE"
  local marker_tmp
  marker_tmp=$(mktemp "${STATE_DIR}/.transaction.XXXXXX")
  printf '{"schema_version":1,"status":"in_progress","scope":"decoy","backup":%s}\n' \
    "$(printf '%s' "$CURRENT_BACKUP" | "$(find_python)" -c 'import json,sys; print(json.dumps(sys.stdin.read()))')" >"$marker_tmp"
  chown root:"$SERVICE_GROUP" "$marker_tmp"
  chmod 0640 "$marker_tmp"
  mv -fT -- "$marker_tmp" "$TRANSACTION_FILE"
  TRANSACTION_SCOPE='decoy'
  TRANSACTION_ARMED=1
  TRANSACTION_COMMITTED=0
  maybe_fail 'backup_created'
}

rollback_decoy_transaction() {
  (( TRANSACTION_ARMED == 1 && TRANSACTION_COMMITTED == 0 )) || return 0
  (( ROLLBACK_IN_PROGRESS == 0 )) || return 0
  ROLLBACK_IN_PROGRESS=1
  set +e
  local failed=0
  systemctl stop "$SERVICE_NAME" >/dev/null 2>&1 || failed=1
  if service_is_active; then
    failed=1
  else
    restore_panel_user_target 'decoy-sites' "${CONFIG_DIR}/decoys" || failed=1
    restore_panel_user_target 'panel-caddyfile' "$CADDY_CONFIG" || failed=1
    restore_panel_user_target 'panel-manifest' "$MANIFEST_FILE" || failed=1
    if (( SERVICE_WAS_ACTIVE == 1 )); then
      systemctl start "$SERVICE_NAME" >/dev/null 2>&1 || failed=1
      service_is_active || failed=1
    fi
  fi
  if (( failed == 0 )); then rm -f -- "$TRANSACTION_FILE" || failed=1; fi
  set -e
  ROLLBACK_IN_PROGRESS=0
  if (( failed != 0 )); then
    error 'Откат HTML-заглушки не завершён; сохранён маркер транзакции.'
    return 1
  fi
  TRANSACTION_ARMED=0
  TRANSACTION_SCOPE='full'
  warn 'Предыдущий HTML и Caddyfile восстановлены.'
}

apply_panel_decoy_state() {
  DECOY_ERROR_STAGE=41
  verify_decoy_drift
  if [[ ! -x "$CADDY_BIN" || -L "$CADDY_BIN" ]] || ! caddy_has_forwardproxy "$CADDY_BIN"; then
    die 'Установленный Caddy не прошёл проверку.'
  fi
  DECOY_ERROR_STAGE=42
  PANEL_BASEPATH=$("$(find_python)" - "$CADDY_CONFIG" <<'PY'
import re,sys
text=open(sys.argv[1],encoding="utf-8").read()
match=re.search(r'handle_path "/([A-Za-z0-9_-]{32,64})/\*" \{',text)
if not match: raise SystemExit("panel base path could not be read")
print(match.group(1))
PY
)
  local candidate decoy_root decoy_dir
  candidate=$(mktemp "${RUNTIME_DIR}/decoy-caddy.XXXXXX")
  render_caddyfile "$SETTINGS_FILE" "$USERS_FILE" "$PANEL_BASEPATH" >"$candidate"
  caddy_cli "$CADDY_BIN" adapt --config "$candidate" --adapter caddyfile >/dev/null
  DECOY_ERROR_STAGE=43
  begin_decoy_transaction
  decoy_root="${CONFIG_DIR}/decoys"
  decoy_dir="${decoy_root}/${PANEL_DECOY_DOMAIN}"
  [[ ! -L "$decoy_root" && ! -L "$decoy_dir" ]] || die 'Небезопасный каталог HTML-заглушки.'
  install -d -m 0750 -o root -g "$SERVICE_GROUP" -- "$decoy_root" "$decoy_dir"
  install_file_atomically "$PANEL_DECOY_STAGE_FILE" "${decoy_dir}/index.html" 0640 root "$SERVICE_GROUP"
  # Replacing an already published page is atomic and does not restart Caddy.
  # A first publication or changed route does require a restart.
  DECOY_ERROR_STAGE=44
  if ! cmp -s -- "$candidate" "$CADDY_CONFIG"; then
    install_file_atomically "$candidate" "$CADDY_CONFIG" 0640 root "$SERVICE_GROUP"
    validate_panel_user_candidate
    maybe_fail 'config_committed'
    systemctl restart "$SERVICE_NAME"
  fi
  service_is_active || die 'Служба Caddy не запущена.'
  DECOY_ERROR_STAGE=45
  verify_published_decoy "$PANEL_DECOY_DOMAIN" "$PANEL_DECOY_STAGE_FILE"
  DECOY_ERROR_STAGE=46
  install_decoy_manifest
  commit_transaction
  TRANSACTION_SCOPE='full'
  DECOY_ERROR_STAGE=0
}

# A successful restart is insufficient: check that the selected HTTPS
# virtual host serves exactly the newly installed HTML, without browser cache.
verify_published_decoy() {
  local domain=$1 expected=$2 received
  received=$(mktemp "${RUNTIME_DIR}/decoy-verify.XXXXXX")
  local attempt
  for ((attempt=1; attempt<=10; attempt++)); do
    if curl --noproxy '*' -fsS --resolve "${domain}:443:127.0.0.1" \
        --connect-timeout 2 --max-time 5 -H 'Cache-Control: no-cache' \
        "https://${domain}/" -o "$received" && cmp -s -- "$expected" "$received"; then
      rm -f -- "$received"
      success 'Опубликованный HTML совпадает с сохранённым файлом.'
      return 0
    fi
    sleep 1
  done
  rm -f -- "$received"
  die 'Caddy не отдал сохранённый HTML для выбранного домена; выполняется откат.'
}

parse_panel_decoy_change_request() {
  local parsed
  parsed=$("$(find_python)" -c '
import base64, json, re, sys
try:
    limit=6*2*1024*1024+64*1024
    raw=sys.stdin.buffer.read(limit+1)
    if len(raw)>limit: raise ValueError()
    request=json.loads(raw)
    if type(request) is not dict or set(request)!={"operation","payload"} or request["operation"]!="decoy.update": raise ValueError()
    p=request["payload"]
    if type(p) is not dict or set(p)!={"domain","html"}: raise ValueError()
    domain,html=p["domain"],p["html"]
    if type(domain) is not str or not re.fullmatch(r"[a-z0-9](?:[a-z0-9.-]{0,251}[a-z0-9])?",domain): raise ValueError()
    labels=domain.split(".")
    if len(domain)>253 or any(not x or len(x)>63 or x[0]=="-" or x[-1]=="-" for x in labels): raise ValueError()
    if type(html) is not str or not html or len(html.encode("utf-8"))>2*1024*1024 or chr(0) in html: raise ValueError()
    print(domain)
    print(base64.b64encode(html.encode("utf-8")).decode("ascii"))
except Exception:
    raise SystemExit("invalid panel decoy request")
') || die 'Запрос HTML-заглушки имеет неверный формат.'
  mapfile -t PANEL_DECOY_REQUEST_FIELDS <<<"$parsed"
  (( ${#PANEL_DECOY_REQUEST_FIELDS[@]} == 2 )) || die 'Запрос HTML-заглушки неполон.'
}
panel_decoy_change_command() {
  noninteractive_guard
  [[ -f "$SETTINGS_FILE" && ! -L "$SETTINGS_FILE" && -f "$USERS_FILE" && ! -L "$USERS_FILE" ]] ||
    die 'Управляемая конфигурация подключения не найдена.'
  parse_panel_decoy_change_request
  load_settings
  load_users
  PANEL_DECOY_DOMAIN=${PANEL_DECOY_REQUEST_FIELDS[0]}
  [[ "$PANEL_DECOY_DOMAIN" == "$DOMAIN" || "$PANEL_DECOY_DOMAIN" == "$PROBE_SECRET" ]] ||
    die 'Выбранная DNS-запись не принадлежит текущему подключению.'
  ensure_runtime_dir
  PANEL_DECOY_STAGE_FILE=$(mktemp "${RUNTIME_DIR}/decoy-html.XXXXXX")
  printf '%s' "${PANEL_DECOY_REQUEST_FIELDS[1]}" | base64 -d >"$PANEL_DECOY_STAGE_FILE" ||
    die 'Не удалось декодировать HTML-заглушку.'
  chmod 0600 "$PANEL_DECOY_STAGE_FILE"
  apply_panel_decoy_state >/dev/null
  rm -f -- "$PANEL_DECOY_STAGE_FILE"
  PANEL_DECOY_STAGE_FILE=''
  printf '{"ok":true}\n'
}

# Only snapshot ACL-related configuration; do not copy binaries, clients,
# accounting or restart the bridge which owns this operation.
begin_acl_transaction() {
  install -d -m 0700 -o root -g root -- "$BACKUP_ROOT"
  CURRENT_BACKUP=$(mktemp -d "${BACKUP_ROOT}/acl-transaction-$(date -u +%Y%m%dT%H%M%SZ)-XXXXXX")
  install -d -m 0700 -- "${CURRENT_BACKUP}/payload"
  : >"${CURRENT_BACKUP}/present.list"
  service_is_active && SERVICE_WAS_ACTIVE=1 || SERVICE_WAS_ACTIVE=0
  printf 'service_active=%s\n' "$SERVICE_WAS_ACTIVE" >"${CURRENT_BACKUP}/service.state"
  snapshot_target 'panel-settings' "$SETTINGS_FILE"
  snapshot_target 'panel-caddyfile' "$CADDY_CONFIG"
  snapshot_target 'acl-egress' "${CONFIG_DIR}/egress.nft"
  snapshot_target 'panel-manifest' "$MANIFEST_FILE"
  local marker_tmp
  marker_tmp=$(mktemp "${STATE_DIR}/.transaction.XXXXXX")
  printf '{"schema_version":1,"status":"in_progress","scope":"acl","backup":%s}\n' \
    "$(printf '%s' "$CURRENT_BACKUP" | "$(find_python)" -c 'import json,sys; print(json.dumps(sys.stdin.read()))')" >"$marker_tmp"
  chown root:"$SERVICE_GROUP" "$marker_tmp"
  chmod 0640 "$marker_tmp"
  mv -fT "$marker_tmp" "$TRANSACTION_FILE"
  TRANSACTION_SCOPE='acl'
  TRANSACTION_ARMED=1
  TRANSACTION_COMMITTED=0
  maybe_fail 'backup_created'
}

rollback_acl_transaction() {
  (( TRANSACTION_ARMED == 1 && TRANSACTION_COMMITTED == 0 )) || return 0
  (( ROLLBACK_IN_PROGRESS == 0 )) || return 0
  ROLLBACK_IN_PROGRESS=1
  set +e
  local failed=0
  systemctl stop "$SERVICE_NAME" >/dev/null 2>&1 || failed=1
  if service_is_active; then
    failed=1
  else
    restore_panel_user_target 'panel-settings' "$SETTINGS_FILE" || failed=1
    restore_panel_user_target 'panel-caddyfile' "$CADDY_CONFIG" || failed=1
    restore_panel_user_target 'acl-egress' "${CONFIG_DIR}/egress.nft" || failed=1
    restore_panel_user_target 'panel-manifest' "$MANIFEST_FILE" || failed=1
    if (( SERVICE_WAS_ACTIVE == 1 && failed == 0 )); then
      systemctl start "$SERVICE_NAME" >/dev/null 2>&1 || failed=1
      service_is_active || failed=1
    fi
  fi
  if (( failed == 0 )); then rm -f -- "$TRANSACTION_FILE" || failed=1; fi
  set -e
  ROLLBACK_IN_PROGRESS=0
  if (( failed != 0 )); then
    error 'Откат ACL не завершён; сохранён маркер транзакции.'
    return 1
  fi
  TRANSACTION_ARMED=0
  TRANSACTION_SCOPE='full'
}

panel_acl_change_command() {
  noninteractive_guard
  local selected plan candidate firewall
  selected=$("$(find_python)" -c '
import json,sys
def unique(pairs):
    result={}
    for key,value in pairs:
        if key in result: raise ValueError("duplicate key")
        result[key]=value
    return result
raw=sys.stdin.buffer.read(4097)
if len(raw)>4096: raise SystemExit("oversized request")
d=json.loads(raw,object_pairs_hook=unique)
if type(d) is not dict or set(d)!={"operation","payload"} or d["operation"]!="acl.update": raise SystemExit("invalid request")
p=d["payload"]
if type(p) is not dict or set(p)!={"preset"} or p["preset"] not in ("basic","balanced","maximum"): raise SystemExit("invalid preset")
print(p["preset"])
') || die 'Некорректный запрос ACL.'
  valid_acl_preset "$selected" || die 'Неизвестный пресет ACL.'
  load_settings
  load_users
  [[ -f "$MANIFEST_FILE" && ! -L "$MANIFEST_FILE" && -f "${CONFIG_DIR}/egress.nft" && ! -L "${CONFIG_DIR}/egress.nft" ]] ||
    die 'Сначала обновите сервер до версии с системным ACL.'
  verify_manifest_drift >/dev/null || die 'Обнаружено внешнее изменение управляемой конфигурации.'
  if [[ "$selected" == "$ACL_PRESET" ]]; then printf '{"ok":true}\n'; return 0; fi
  ACL_PRESET=$selected
  read_panel_basepath
  plan=$(mktemp "${RUNTIME_DIR}/acl-plan.XXXXXX")
  candidate=$(mktemp "${RUNTIME_DIR}/acl-caddy.XXXXXX")
  firewall=$(mktemp "${RUNTIME_DIR}/acl-egress.XXXXXX")
  "$(find_python)" - "$SETTINGS_FILE" "$plan" "$selected" <<'PY'
import json,sys
with open(sys.argv[1],encoding="utf-8") as f: doc=json.load(f)
doc["egress"]["acl_preset"]=sys.argv[3]
with open(sys.argv[2],"w",encoding="utf-8") as f: json.dump(doc,f,ensure_ascii=False,indent=2,sort_keys=True);f.write("\n")
PY
  render_caddyfile "$plan" "$USERS_FILE" "$PANEL_BASEPATH" >"$candidate"
  caddy_cli "$CADDY_BIN" adapt --config "$candidate" --adapter caddyfile >/dev/null
  render_egress_firewall "$firewall"
  begin_acl_transaction
  install_file_atomically "$plan" "$SETTINGS_FILE" 0600 root root
  install_file_atomically "$candidate" "$CADDY_CONFIG" 0640 root "$SERVICE_GROUP"
  install_file_atomically "$firewall" "${CONFIG_DIR}/egress.nft" 0600 root root
  maybe_fail 'config_committed'
  # The bridge intentionally has no CAP_NET_ADMIN. The existing root
  # ExecStartPre applies nft atomically and prevents Caddy startup on failure.
  systemctl restart "$SERVICE_NAME"
  service_is_active || die 'Не удалось запустить Caddy с выбранным ACL.'
  run_panel_user_health_checks >&2
  install_manifest
  commit_transaction
  # A successful ACL change needs no historical full backup.
  rm -rf --one-file-system -- "$CURRENT_BACKUP" || warn 'Не удалось удалить завершённый снимок ACL.'
  printf '{"ok":true}\n'
}

panel_connection_change_command() {
  noninteractive_guard
  [[ -f "$SETTINGS_FILE" && ! -L "$SETTINGS_FILE" && -f "$USERS_FILE" && ! -L "$USERS_FILE" ]] ||
    die 'Управляемая конфигурация подключения не найдена.'
  parse_panel_connection_change_request
  load_settings
  load_users
  PREVIOUS_DOMAIN=$DOMAIN
  DOMAIN=${PANEL_CONNECTION_REQUEST_FIELDS[0]}
  HTTP3_ENABLED=${PANEL_CONNECTION_REQUEST_FIELDS[1]}
  apply_panel_connection_state >/dev/null
  printf '{"ok":true}\n'
}

parse_panel_user_change_request() {
  local parsed
  # shellcheck disable=SC2016
  parsed=$("$(find_python)" -c '
import json, re, sys
def unique_object(pairs):
    result = {}
    for key, value in pairs:
        if key in result: raise ValueError("duplicate key")
        result[key] = value
    return result
try:
    request = json.load(sys.stdin, object_pairs_hook=unique_object)
    if type(request) is not dict or set(request) != {"operation", "payload"}: raise ValueError("invalid request")
    operation, payload = request["operation"], request["payload"]
    if type(payload) is not dict: raise ValueError("invalid payload")
    if operation in {"users.create", "users.rotate"}:
        if set(payload) != {"username", "password"}: raise ValueError("invalid payload")
        username, password, new_username = payload["username"], payload["password"], "-"
    elif operation == "users.delete" or operation == "users.reset-traffic":
        if set(payload) != {"username"}: raise ValueError("invalid payload")
        username, password, new_username = payload["username"], "-", "-"
    elif operation == "users.rename":
        if not {"username", "new_username"}.issubset(payload) or set(payload) - {"username", "new_username", "password"}: raise ValueError("invalid payload")
        username, new_username, password = payload["username"], payload["new_username"], payload.get("password", "")
    else: raise ValueError("invalid operation")
    if not isinstance(username, str) or not re.fullmatch(r"[A-Za-z0-9._-]{1,64}", username): raise ValueError("invalid username")
    if operation == "users.rename" and (not isinstance(new_username, str) or not re.fullmatch(r"[A-Za-z0-9._-]{1,64}", new_username)): raise ValueError("invalid new username")
    if operation in {"users.create", "users.rotate"} or (operation == "users.rename" and password):
        if not isinstance(password, str) or not re.fullmatch(r"[A-Za-z0-9._~!$()*+,=@%/-]{12,128}", password): raise ValueError("invalid password")
    if not password: password = "-"
    print(operation); print(username); print(password); print(new_username)
except Exception:
    raise SystemExit("invalid panel user request")
') || die 'Запрос управления пользователями имеет неверный формат.'
  mapfile -t PANEL_USER_REQUEST_FIELDS <<<"$parsed"
  (( ${#PANEL_USER_REQUEST_FIELDS[@]} == 4 )) || die 'Запрос управления пользователями неполон.'
}
run_panel_user_health_checks() {
  info 'Проверяю Caddy, маршрут панели, HTTP/2 и доступность прокси.'
  wait_for_service
  wait_for_panel_public_route
  verify_h2_alpn
  verify_listeners
  verify_proxy_connect_if_supported
}

apply_panel_user_state() {
  validate_settings
  validate_user_arrays || die 'Невалидный набор пользователей.'
  verify_panel_user_drift >/dev/null 2>&1 ||
    die 'Обнаружено внешнее изменение файлов пользователей; операция панели остановлена.'
  if [[ ! -x "$CADDY_BIN" || -L "$CADDY_BIN" ]] || ! caddy_has_forwardproxy "$CADDY_BIN"; then
    die 'Установленный Caddy не прошёл проверку.'
  fi
  PANEL_BASEPATH=$("$(find_python)" - "$CADDY_CONFIG" <<'PY'
import re
import sys
with open(sys.argv[1], encoding="utf-8") as fh:
    text = fh.read()
match = re.search(r'handle_path "/([A-Za-z0-9_-]{32,64})/\*" \{', text)
if not match:
    raise SystemExit("panel base path could not be read from managed Caddyfile")
print(match.group(1))
PY
)
  local -a artifacts=()
  prepare_plan_artifacts
  artifacts=("$PREPARED_PLAN_FILE" "$PREPARED_USERS_FILE" "$PREPARED_CADDY_FILE")
  [[ -s "${artifacts[0]}" && -s "${artifacts[1]}" && -s "${artifacts[2]}" ]] ||
    die 'Не удалось подготовить конфигурацию пользователей.'

  if (( TRANSACTION_ARMED != 1 )); then begin_panel_user_transaction; fi
  install_candidate_config "${artifacts[0]}" "${artifacts[1]}" "${artifacts[2]}"
  maybe_fail 'config_committed'
  validate_panel_user_candidate
  systemctl restart "$SERVICE_NAME"
  service_is_active || die 'Служба прокси не запустилась после изменения пользователей.'
  maybe_fail 'service_started'
  run_panel_user_health_checks
  replace_client_bundle "${artifacts[0]}" "${artifacts[1]}"
  maybe_fail 'client_bundle_written'
  install_panel_user_manifest
  rm -f -- "$TRANSACTION_FILE"
  printf '%s\n' 'committed' >"${CURRENT_BACKUP}/status"
  TRANSACTION_COMMITTED=1
  TRANSACTION_ARMED=0
  TRANSACTION_SCOPE='full'
}

validate_panel_user_change_request() {
  parse_panel_user_change_request
  printf '%s\t%s\n' "${PANEL_USER_REQUEST_FIELDS[0]}" "${PANEL_USER_REQUEST_FIELDS[1]}"
}

panel_user_reset_traffic() {
  local username=$1 python_bin
  [[ ! -L "$USER_USAGE_FILE" ]] || die 'Файл учёта трафика небезопасен.'
  begin_panel_user_transaction
  if [[ ! -e "$USER_USAGE_FILE" ]]; then install -m 0640 -o root -g "$SERVICE_GROUP" /dev/null "$USER_USAGE_FILE"; printf '%s\n' '{"users":{}}' >"$USER_USAGE_FILE"; elif [[ ! -f "$USER_USAGE_FILE" ]]; then die 'Файл учёта трафика небезопасен.'; fi
  python_bin=$(find_python) || die 'Для сброса трафика нужен Python 3.'
  "$python_bin" - "$USER_USAGE_FILE" "$username" <<'PY'
import json, os, stat, sys, tempfile
path, username = sys.argv[1:3]
st = os.stat(path, follow_symlinks=False)
if not stat.S_ISREG(st.st_mode) or st.st_mode & 0o022: raise SystemExit("unsafe traffic usage file")
fd = os.open(path, os.O_RDONLY | getattr(os, "O_NOFOLLOW", 0))
with os.fdopen(fd, "r", encoding="utf-8") as source: doc = json.load(source)
users = doc.setdefault("users", {})
if not isinstance(users, dict): raise SystemExit("invalid traffic usage document")
entry = users.setdefault(username, {})
if not isinstance(entry, dict): raise SystemExit("invalid user traffic record")
for key in ("used_bytes", "uploaded_bytes", "downloaded_bytes"): entry[key] = 0
entry["active_sessions"] = 0
directory = os.path.dirname(path)
tmp_fd, tmp_path = tempfile.mkstemp(prefix=".user-usage-reset-", dir=directory)
try:
    os.fchmod(tmp_fd, stat.S_IMODE(st.st_mode))
    if os.geteuid() == 0: os.fchown(tmp_fd, st.st_uid, st.st_gid)
    with os.fdopen(tmp_fd, "w", encoding="utf-8") as target:
        json.dump(doc, target, ensure_ascii=False, separators=(",", ":")); target.write("\n"); target.flush(); os.fsync(target.fileno())
    os.replace(tmp_path, path)
    dir_fd = os.open(directory, os.O_RDONLY); os.fsync(dir_fd); os.close(dir_fd)
finally:
    if os.path.exists(tmp_path): os.unlink(tmp_path)
PY
  systemctl restart "$SERVICE_NAME"
  service_is_active || die 'Прокси не запустился после сброса трафика.'
  run_panel_user_health_checks
  rm -f -- "$TRANSACTION_FILE"
  printf '%s\n' 'committed' >"${CURRENT_BACKUP}/status"
  TRANSACTION_COMMITTED=1
  TRANSACTION_ARMED=0
  TRANSACTION_SCOPE='full'
}
panel_user_change_command() {
  noninteractive_guard
  [[ -f "$SETTINGS_FILE" && ! -L "$SETTINGS_FILE" && -f "$USERS_FILE" && ! -L "$USERS_FILE" ]] ||
    die 'Управляемая конфигурация пользователей не найдена.'
  parse_panel_user_change_request
  local operation=${PANEL_USER_REQUEST_FIELDS[0]}
  local username=${PANEL_USER_REQUEST_FIELDS[1]}
  local password=${PANEL_USER_REQUEST_FIELDS[2]}
  local new_username=${PANEL_USER_REQUEST_FIELDS[3]}
  [[ "$password" == "-" ]] && password=""
  load_settings
  load_users
  local index=-1 current
  for current in "${!USERNAMES[@]}"; do
    [[ "${USERNAMES[$current]}" == "$username" ]] && index=$current
  done

  case "$operation" in
    users.create)
      (( index < 0 )) || die 'Пользователь с таким логином уже существует.'
      (( ${#USERNAMES[@]} < 500 )) || die 'Достигнут лимит в 500 пользователей.'
      USERNAMES+=("$username")
      PASSWORDS+=("$password")
      ;;
    users.delete)
      (( index >= 0 )) || die 'Пользователь не найден.'
      unset 'USERNAMES[index]' 'PASSWORDS[index]'
      USERNAMES=("${USERNAMES[@]}")
      PASSWORDS=("${PASSWORDS[@]}")
      ;;
    users.rotate)
      (( index >= 0 )) || die 'Пользователь не найден.'
      PASSWORDS[index]=$password
      ;;
    users.rename)
      (( index >= 0 )) || die 'Пользователь не найден.'
      for current in "${!USERNAMES[@]}"; do
        [[ "${USERNAMES[$current]}" == "$new_username" && "$current" != "$index" ]] && die 'Пользователь с новым логином уже существует.'
      done
      begin_panel_user_transaction
      USERNAMES[index]=$new_username
      [[ -z "$password" ]] || PASSWORDS[index]=$password
      install -d -m 0750 -o root -g "$SERVICE_GROUP" -- "$(dirname "$USER_POLICY_FILE")"
      if [[ ! -e "$USER_POLICY_FILE" ]]; then install -m 0640 -o root -g "$SERVICE_GROUP" /dev/null "$USER_POLICY_FILE"; printf '%s\n' '{"users":{}}' >"$USER_POLICY_FILE"; fi
      "$(find_python)" - "$USER_POLICY_FILE" "$username" "$new_username" <<'PY'
import json, os, stat, sys, tempfile
path, old, new = sys.argv[1:4]
st=os.stat(path,follow_symlinks=False)
if not stat.S_ISREG(st.st_mode) or st.st_mode & 0o022: raise SystemExit("unsafe user policy file")
with open(path,encoding="utf-8") as source: doc=json.load(source)
users=doc.setdefault("users",{})
if old in users:
    if new in users: raise SystemExit("new username policy already exists")
    users[new]=users.pop(old)
fd,tmp=tempfile.mkstemp(prefix=".users-policy-rename-",dir=os.path.dirname(path))
try:
    os.fchmod(fd,stat.S_IMODE(st.st_mode))
    if os.geteuid()==0: os.fchown(fd,st.st_uid,st.st_gid)
    with os.fdopen(fd,"w",encoding="utf-8") as target:
        json.dump(doc,target,ensure_ascii=False,separators=(",",":"));target.write("\n");target.flush();os.fsync(target.fileno())
    os.replace(tmp,path)
finally:
    if os.path.exists(tmp): os.unlink(tmp)
PY
      if [[ -f "$USER_USAGE_FILE" && ! -L "$USER_USAGE_FILE" ]]; then
        "$(find_python)" - "$USER_USAGE_FILE" "$username" "$new_username" <<'PY'
import json, os, stat, sys, tempfile
path, old, new = sys.argv[1:4]
st=os.stat(path,follow_symlinks=False)
if not stat.S_ISREG(st.st_mode) or st.st_mode & 0o022: raise SystemExit("unsafe traffic usage file")
with open(path,encoding="utf-8") as source: doc=json.load(source)
users=doc.setdefault("users",{})
if old in users:
    if new in users: raise SystemExit("new username usage already exists")
    users[new]=users.pop(old)
fd,tmp=tempfile.mkstemp(prefix=".user-usage-rename-",dir=os.path.dirname(path))
try:
    os.fchmod(fd,stat.S_IMODE(st.st_mode))
    if os.geteuid()==0: os.fchown(fd,st.st_uid,st.st_gid)
    with os.fdopen(fd,"w",encoding="utf-8") as target:
        json.dump(doc,target,ensure_ascii=False,separators=(",",":"));target.write("\n");target.flush();os.fsync(target.fileno())
    os.replace(tmp,path)
finally:
    if os.path.exists(tmp): os.unlink(tmp)
PY
      fi
      ;;
    users.reset-traffic)
      (( index >= 0 )) || die 'Пользователь не найден.'
      panel_user_reset_traffic "$username"
      printf '{"ok":true,"username":"%s"}\n' "$username"
      return 0
      ;;
    *)
      die 'Операция управления пользователями не поддерживается.'
      ;;
  esac

  apply_panel_user_state >/dev/null
  printf '{"ok":true,"username":"%s"}\n' "$username"
}

# Reuse the same authenticated local transport and operation registry as the
# web panel. Do not hold the global installer lock while waiting for the bridge:
# its child manager command acquires that lock for the transaction.
cli_bridge() {
  local operation=$1
  shift
  printf '%s\n' "$@" | "$(find_python)" -c '
import json,socket,sys,time
path,operation=sys.argv[1:3]
args=sys.stdin.read().splitlines()
def call(op,payload=None):
    request={"operation":op}
    if payload is not None: request["payload"]=payload
    with socket.socket(socket.AF_UNIX,socket.SOCK_STREAM) as conn:
        conn.settimeout(8)
        conn.connect(path)
        conn.sendall((json.dumps(request)+"\n").encode())
        limit=4*1024*1024 if op=="users.list" else 65536
        raw=conn.makefile("rb").readline(limit+1)
    if not raw or len(raw)>limit: raise ValueError("invalid bridge response")
    response=json.loads(raw)
    if not response.get("ok"): raise ValueError(response.get("error","bridge operation failed"))
    return response.get("data",{})
def policy(offset):
    return {"expires_at":args[offset],"traffic_limit_bytes":int(args[offset+1]),"disabled":args[offset+2]=="true"}
try:
    if operation=="health":
        if call("health").get("status")!="available": raise ValueError("bridge unavailable")
    elif operation in {"users.list","users.show"}:
        data=call("users.list")
        if operation=="users.show":
            if args[0] not in data.get("users",[]): raise ValueError("user not found")
            print(json.dumps({"username":args[0],**data.get("details",{}).get(args[0],{})},ensure_ascii=False))
            sys.exit(0)
        if args and args[0]=="--json":
            print(json.dumps(data,ensure_ascii=False))
            sys.exit(0)
        for username in data.get("users",[]):
            p=data.get("details",{}).get(username,{})
            limit=p.get("traffic_limit_bytes",0)
            print("{} | {} | срок: {} | трафик: {:.2f} / {} ГБ".format(username,"отключён" if p.get("disabled") else "включён",p.get("expires_at") or "без срока",p.get("used_bytes",0)/1073741824,format(limit/1073741824,".2f") if limit else "∞"))
    elif operation=="users.policy":
        p=call("users.list").get("details",{}).get(args[0])
        if p is None: raise ValueError("user not found")
        print(p.get("expires_at") or "-")
        print(p.get("traffic_limit_bytes",0))
        print("true" if p.get("disabled") else "false")
    else:
        p={"username":args[0]}
        if operation=="users.create": p.update(password=args[1],**policy(2))
        elif operation=="users.rename":
            p["new_username"]=args[1]
            if args[2]: p["password"]=args[2]
        elif operation=="users.rotate": p["password"]=args[1]
        elif operation=="users.update":
            if args[1]!="__keep__": p["expires_at"]=args[1]
            if args[2]!="__keep__": p["traffic_limit_bytes"]=int(args[2])
            if args[3]!="__keep__": p["disabled"]=args[3]=="true"
        elif operation not in {"users.delete","users.reset-traffic"}: raise ValueError("invalid CLI operation")
        data=call(operation,p)
        if operation=="users.update":
            if data.get("status")!="updated": raise ValueError("policy was not updated")
        else:
            identifier=data["operation_id"]
            deadline=time.monotonic()+900
            while time.monotonic()<deadline:
                status=call("operation.status",{"id":identifier})
                if status.get("status")=="succeeded": break
                if status.get("status")=="failed": raise ValueError(status.get("error") or "operation failed")
                time.sleep(1)
            else: raise ValueError("operation still running; check the bridge journal")
        print("Операция выполнена.")
except (OSError,ValueError,KeyError,TypeError) as e:
    print("Ошибка manager bridge: "+str(e),file=sys.stderr)
    sys.exit(1)
' "$BRIDGE_SOCKET_PATH" "$operation"
}

cli_user_password() {
  local choice value
  choice=$(menu 'Пароль пользователя' 'Сгенерировать' 'Ввести свой')
  if [[ "$choice" == 1 ]]; then value=$(generate_password); else value=$(prompt_secret 'Новый пароль'); fi
  is_valid_password "$value" || die 'Пароль не соответствует требованиям.'
  printf '%s' "$value"
}

cli_user_policy_fields() {
  local expiry limit state normalized
  expiry=$(prompt_value 'Срок действия (RFC3339, например 2027-01-01T00:00:00Z; - без срока)' "$1")
  limit=$(prompt_value 'Лимит трафика в ГБ (0 — без ограничения)' "$2")
  state=$(menu 'Статус пользователя' 'Включён' 'Отключён')
  normalized=$("$(find_python)" - "$expiry" "$limit" <<'PY'
import datetime,decimal,re,sys
decimal.getcontext().prec=60
expiry,limit=sys.argv[1:]
if expiry=="-": expiry=""
elif not re.fullmatch(r"\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(?:\.\d{1,9})?(?:Z|[+-]\d\d:\d\d)",expiry): raise SystemExit("invalid expiry")
else: datetime.datetime.fromisoformat(expiry.replace("Z","+00:00"))
if not re.fullmatch(r"\d{1,12}(?:[.,]\d{1,40})?",limit): raise SystemExit("invalid limit")
value=int(decimal.Decimal(limit.replace(",","."))*1073741824)
if value>2**63-1: raise SystemExit("limit is too large")
print(expiry or "-");print(value)
PY
) || die 'Некорректный срок или лимит.'
  mapfile -t CLI_POLICY_FIELDS <<<"$normalized"
  [[ "${CLI_POLICY_FIELDS[0]}" != "-" ]] || CLI_POLICY_FIELDS[0]=""
  if [[ "$state" == 2 ]]; then CLI_POLICY_FIELDS+=("true"); else CLI_POLICY_FIELDS+=("false"); fi
}

cli_edit_user_flow() {
  local username=$1 choice new_username password previous limit
  while true; do
    choice=$(menu 'Изменение пользователя' 'Сменить логин' 'Сменить пароль' 'Изменить срок, лимит и статус' 'Сбросить трафик' 'Назад')
    case "$choice" in
      1)
        new_username=$(prompt_value 'Новый логин')
        if is_valid_username "$new_username"; then
          if cli_bridge users.rename "$username" "$new_username" ''; then username=$new_username; fi
        else warn 'Недопустимый логин.'; fi ;;
      2)
        password=$(cli_user_password)
        if cli_bridge users.rotate "$username" "$password"; then printf 'Новый пароль: %s\n' "$password"; fi ;;
      3)
        if previous=$(cli_bridge users.policy "$username"); then
          local -a fields=()
          mapfile -t fields <<<"$previous"
          limit=$("$(find_python)" -c 'from decimal import Decimal,getcontext;import sys;getcontext().prec=60;print(format(Decimal(sys.argv[1])/1073741824,"f"))' "${fields[1]}")
          printf 'Текущий статус: %s\n' "${fields[2]}"
          cli_user_policy_fields "${fields[0]}" "$limit"
          cli_bridge users.update "$username" "${CLI_POLICY_FIELDS[@]}" || true
        fi ;;
      4)
        if confirm "Сбросить трафик пользователя $username?" 'no'; then cli_bridge users.reset-traffic "$username" || true; fi ;;
      5) return 0 ;;
    esac
  done
}

cli_users_flow() {
  local action username password
  while true; do
    cli_bridge users.list || warn 'Не удалось получить список пользователей.'
    action=$(menu 'Управление пользователями' 'Добавить пользователя' 'Удалить пользователя' 'Изменить пользователя' 'Назад')
    [[ "$action" != 4 ]] || return 0
    username=$(prompt_value 'Логин пользователя')
    is_valid_username "$username" || { warn 'Недопустимый логин.'; continue; }
    case "$action" in
      1)
        password=$(cli_user_password)
        cli_user_policy_fields '-' '0'
        if cli_bridge users.create "$username" "$password" "${CLI_POLICY_FIELDS[@]}"; then
          printf 'Логин: %s\nПароль: %s\n' "$username" "$password"
        fi
        ;;
      2)
        if confirm "Удалить пользователя $username?" 'no'; then cli_bridge users.delete "$username" || true; fi
        ;;
      3)
        cli_edit_user_flow "$username"
        ;;
    esac
  done
}

export_clients_flow() {
  load_settings
  load_users
  confirm_drift_if_needed
  confirm "Пересоздать защищённый клиентский bundle в ${OUTPUT_DIR}?" 'yes' ||
    die 'Экспорт отменён.'
  begin_transaction
  replace_client_bundle "$SETTINGS_FILE" "$USERS_FILE"
  commit_transaction
  success "Файлы подключения пересозданы: ${OUTPUT_DIR}"
}

show_installation_status() {
  load_settings
  load_users
  printf '\nСтатус %s\n' "$APP_NAME"
  printf 'Домен прокси: %s\n' "$DOMAIN"
  printf 'Домен probe: %s\n' "$PROBE_SECRET"
  printf 'Учётных записей: %d\n' "${#USERNAMES[@]}"
  printf 'HTTP/3: %s\n' "$HTTP3_ENABLED"
  printf 'Сервис active: %s\n' "$(service_is_active && printf yes || printf no)"
  printf 'Сервис enabled: %s\n' "$(service_is_enabled && printf yes || printf no)"
  if [[ -x "$CADDY_BIN" ]]; then
    printf 'Caddy: %s\n' "$(caddy_cli "$CADDY_BIN" version 2>/dev/null || printf unknown)"
    printf 'Forwardproxy module: %s\n' \
      "$(caddy_has_forwardproxy "$CADDY_BIN" && printf yes || printf no)"
  fi
  printf 'TCP/443 listener: %s\n' "$( [[ -n "$(socket_lines tcp 443 || true)" ]] && printf yes || printf no )"
  printf 'UDP/443 listener: %s\n' "$( [[ -n "$(socket_lines udp 443 || true)" ]] && printf yes || printf no )"
  if verify_manifest_drift >/dev/null 2>&1; then
    printf 'Config drift: no\n'
  else
    printf 'Config drift: YES\n'
  fi
}

health_item() {
  local label=$1
  shift
  # Do not place the check itself inside an if/|| expression: Bash disables
  # errexit throughout called functions in that context, masking early errors.
  ( trap - ERR; set -e; "$@" ) >/dev/null 2>&1 &
  local check_pid=$!
  if wait "$check_pid"; then
    printf '[ OK ] %s\n' "$label"
  else
    printf '[FAIL] %s\n' "$label"
    HEALTH_FAILED=$((HEALTH_FAILED+1))
  fi
}
health_tls() {
  local domain=$1
  timeout 12 openssl s_client -connect "127.0.0.1:${LISTEN_PORT}" -servername "$domain" -verify_hostname "$domain" -verify_return_error </dev/null >/dev/null 2>&1
}
health_panel_route() {
  local code
  code=$(curl -sS -o /dev/null -w '%{http_code}' --resolve "${DOMAIN}:${LISTEN_PORT}:127.0.0.1" --connect-timeout 3 --max-time 8 "https://${DOMAIN}:${LISTEN_PORT}/${PANEL_BASEPATH}/$1") || return 1
  [[ "$code" == "$2" ]]
}
health_proxy_connect() {
  local index config
  index=$("$(find_python)" - "$USER_POLICY_FILE" "$USERS_FILE" <<'PY'
import datetime,json,sys
try: users=json.load(open(sys.argv[1])).get("users",{})
except FileNotFoundError: users={}
for i,line in enumerate(open(sys.argv[2])):
    name=line.rstrip("\n").split("\t")[0]
    p=users.get(name,{})
    expiry=p.get("expires_at")
    if not p.get("disabled") and (not expiry or datetime.datetime.fromisoformat(expiry.replace("Z","+00:00"))>datetime.datetime.now(datetime.timezone.utc)) and not p.get("traffic_limit_bytes"):
        print(i);break
PY
) || return 1
  [[ "$index" =~ ^[0-9]+$ ]] || return 125
  config=$(mktemp "${RUNTIME_DIR}/health-proxy.XXXXXX") || return 1
  {
    printf 'proxy = "https://%s:%s"\n' "$DOMAIN" "$LISTEN_PORT"
    printf 'proxy-user = "%s:%s"\n' "${USERNAMES[index]}" "${PASSWORDS[index]}"
    printf 'resolve = "%s:%s:127.0.0.1"\n' "$DOMAIN" "$LISTEN_PORT"
    printf 'url = "https://example.com/"\noutput = "/dev/null"\nnoproxy = ""\nsilent\nshow-error\nfail\nconnect-timeout = 5\nmax-time = 20\n'
  } >"$config" || { rm -f -- "$config"; return 1; }
  local connect_rc=0
  curl --config "$config" || connect_rc=$?
  rm -f -- "$config"
  return "$connect_rc"
}
diagnose_installation() {
  load_settings
  load_users
  read_panel_basepath
  HEALTH_FAILED=0
  printf '\nHealthcheck NaiveProxy\nПрокси: %s\nProbe: %s\n' "$DOMAIN" "$PROBE_SECRET"
  local service
  for service in "$SERVICE_NAME" "$PANEL_SERVICE_NAME" "$BRIDGE_SERVICE_NAME"; do
    health_item "$service: активен" systemctl is-active --quiet "$service"
    health_item "$service: автозапуск" systemctl is-enabled --quiet "$service"
  done
  health_item 'Наличие manifest.json' test -f "$MANIFEST_FILE"
  health_item 'Целостность управляемых файлов' verify_manifest_drift
  health_item 'Модуль forwardproxy' caddy_has_forwardproxy "$CADDY_BIN"
  health_item 'Защита исходящих соединений Caddy' /usr/sbin/nft list table inet naiveproxy_egress
  health_item 'Конфигурация Caddy (синтаксис)' validate_panel_user_candidate
  health_item 'Конфигурация Caddy (проверка модулей и TLS)' runuser -u "$SERVICE_USER" -- env "HOME=$CADDY_DATA_DIR" "XDG_DATA_HOME=$CADDY_DATA_DIR" "XDG_CONFIG_HOME=$CADDY_DATA_DIR" "$CADDY_BIN" validate --config "$CADDY_CONFIG" --adapter caddyfile
  health_item 'DNS A/AAAA обоих доменов' validate_dns
  health_item 'TLS: домен прокси' health_tls "$DOMAIN"
  if [[ -n "$PROBE_SECRET" ]]; then health_item 'TLS: домен probe' health_tls "$PROBE_SECRET"; fi
  health_item 'HTTP/2 ALPN' verify_h2_alpn
  health_item 'TCP/UDP listeners' verify_listeners
  health_item 'Панель: локальный HTTP API' curl -fsS --max-time 5 "http://127.0.0.1:${PANEL_PORT}/api/health"
  health_item 'Manager bridge: Unix socket API' cli_bridge health
  health_item 'Панель: публичный HTTPS-маршрут' health_panel_route api/health 200
  health_item 'Панель: защита API от неавторизованных запросов' health_panel_route api/status 401
  if can_run_default_proxy_health_check && (( ${#USERNAMES[@]} > 0 )); then
    local connect_rc=0
    health_proxy_connect >/dev/null 2>&1 || connect_rc=$?
    case "$connect_rc" in
      0) printf '[ OK ] Авторизованный HTTPS CONNECT\n' ;;
      125) printf '[SKIP] Нет активного пользователя без лимита для smoke-теста\n' ;;
      *) printf '[FAIL] Авторизованный HTTPS CONNECT\n'; HEALTH_FAILED=$((HEALTH_FAILED+1)) ;;
    esac
  else printf '[SKIP] CONNECT: нет пользователей или ограничивающая ACL\n'; fi
  if ufw_is_active && [[ "$MANAGE_UFW" == true ]]; then
    health_item 'UFW TCP/443' ufw_rule_exists '443/tcp'
    if [[ "$HTTP3_ENABLED" == true ]]; then health_item 'UFW UDP/443' ufw_rule_exists '443/udp'; fi
  fi
  printf '\nОшибок: %s\n' "$HEALTH_FAILED"
  if (( HEALTH_FAILED != 0 )); then
    warn 'Подробности: journalctl -u naiveproxy-caddy.service -u naiveproxy-panel.service -u naiveproxy-manager-bridge.service --since today'
    if [[ "${1:-}" == '--menu' ]]; then return 0; fi
    return 1
  fi
  success 'Healthcheck завершён.'
}

cleanup_managed_garbage() {
  if [[ -e "$BUILD_ROOT" || -L "$BUILD_ROOT" ]]; then
    ensure_build_root
    cleanup_build_area
  fi
  cleanup_runtime_dir
  # Only aged, known atomic-write remnants; never touch live databases or auth records.
  if [[ -d "$PANEL_AUTH_DIR/geo-cache" && ! -L "$PANEL_AUTH_DIR" && ! -L "$PANEL_AUTH_DIR/geo-cache" ]]; then
    find "$PANEL_AUTH_DIR/geo-cache" -maxdepth 1 -type f -name '.geo-*' -mmin +1440 -delete
  fi
  prune_completed_update_snapshots || die 'Не удалось очистить старые автоматические снимки.'
  success 'Временные файлы и устаревшие автоматические снимки очищены. Два последних полных снимка, ручные бэкапы, сертификаты, базы и журналы сохранены.'
}

remove_all_managed_ufw_rules() {
  have ufw || return 0
  local rule
  for rule in '80/tcp' '443/tcp' '443/udp'; do
    remove_managed_ufw_rule "$rule"
  done
}

uninstall_flow() {
  load_settings
  load_users
  warn 'Будут удалены сервисы Caddy и панели, их конфигурация, сертификаты, binary и сайт, управляемые этим менеджером.'
  warn "Клиентские файлы будут удалены; резервные копии ${BACKUP_ROOT} сохранятся."
  local target backup_path target_path
  backup_path=$(realpath -m -- "$BACKUP_ROOT")
  for target in "$CONFIG_DIR" "$STATE_DIR" "$WEB_ROOT" "$LOG_DIR" "$OUTPUT_DIR" "$PANEL_STATE_DIR" "$BUILD_ROOT" "$RUNTIME_DIR" "$HISTORY_DIR" "$AUDIT_DIR" "$(dirname "$CADDY_BIN")"; do
    target_path=$(realpath -m -- "$target")
    [[ "$backup_path" != "$target_path" && "$backup_path" != "$target_path/"* ]] || die "Резервные копии находятся внутри удаляемого пути: $target"
  done
  if [[ "${1:-}" == --yes ]]; then
    if [[ "${2:-}" != --accept-drift ]]; then
      verify_manifest_drift || die 'Обнаружены внешние изменения. Проверьте их перед удалением или явно укажите --accept-drift.'
    fi
  else
    local phrase
    phrase=$(prompt_value 'Для подтверждения введите УДАЛИТЬ NAIVEPROXY')
    [[ "$phrase" == 'УДАЛИТЬ NAIVEPROXY' ]] || { info 'Удаление отменено.'; return 0; }
    confirm_drift_if_needed
  fi
  cleanup_managed_garbage
  begin_transaction
  systemctl stop "$SERVICE_NAME"
  systemctl disable "$SERVICE_NAME"
  systemctl stop "$PANEL_SERVICE_NAME"
  systemctl disable "$PANEL_SERVICE_NAME"
  systemctl stop "$BRIDGE_SERVICE_NAME"
  systemctl disable "$BRIDGE_SERVICE_NAME"
  for target in "$SERVICE_NAME" "$PANEL_SERVICE_NAME" "$BRIDGE_SERVICE_NAME"; do
    if systemctl is-active --quiet "$target"; then die "Служба не остановлена: $target"; fi
  done
  safe_remove_managed_target "$PANEL_STATE_DIR"
  safe_remove_managed_target "$PANEL_BIN"
  safe_remove_managed_target "$PANEL_SERVICE_FILE"
  safe_remove_managed_target "$BRIDGE_BIN"
  safe_remove_managed_target "$BRIDGE_SERVICE_FILE"
  safe_remove_managed_target "$CONFIG_DIR"
  safe_remove_managed_target "$CADDY_BIN"
  safe_remove_managed_target "$SERVICE_FILE"
  safe_remove_managed_target "$WEB_ROOT"
  safe_remove_managed_target "$OUTPUT_DIR"
  safe_remove_managed_target "$SELF_INSTALL_PATH"
  safe_remove_managed_target "$MANAGEMENT_COMMAND_PATH"
  safe_remove_managed_target "$CADDY_DATA_DIR"
  safe_remove_managed_target "$LOG_DIR"
  remove_all_managed_ufw_rules
  systemctl daemon-reload
  commit_transaction
  remove_legacy_management_link
  rm -f -- /run/lock/naiveproxy-manager-bridge-operations.json
  safe_remove_managed_target "$STATE_DIR"
  safe_remove_managed_target "$HISTORY_DIR"
  safe_remove_managed_target "$AUDIT_DIR"
  rmdir -- "$(dirname "$CADDY_BIN")" 2>/dev/null || true
  cleanup_runtime_dir
  if [[ -f "$RUNTIME_DIR/.owner" && ! -L "$RUNTIME_DIR/.owner" ]] && grep -Fxq "$APP_ID" "$RUNTIME_DIR/.owner"; then
    rm -f -- "$RUNTIME_DIR/.owner"
    rmdir -- "$RUNTIME_DIR" 2>/dev/null || true
  fi
  remove_managed_service_identities
  success 'NaiveProxy удалён. Резервные копии сохранены. Общие системные пакеты не удалялись.'
}

restore_target_from_backup() {
  local backup=$1
  local label=$2
  local target=$3
  safe_remove_managed_target "$target"
  if grep -Fxq "$label" "${backup}/present.list"; then
    cp -a -- "${backup}/payload/${label}" "$target"
  fi
}

rollback_previous_operation_flow() {
  local -a backups=()
  mapfile -t backups < <(
    find "$BACKUP_ROOT" -mindepth 1 -maxdepth 1 -type d -name 'transaction-*' \
      -exec test -f '{}/status' ';' -print | sort -r
  )
  (( ${#backups[@]} > 0 )) || die 'Нет завершённых backup для отката.'
  local index=0 backup
  printf '\nДоступные backup:\n' >&2
  for backup in "${backups[@]}"; do
    ((++index))
    printf '  %d) %s\n' "$index" "$(basename "$backup")" >&2
    (( index >= 10 )) && break
  done
  local selected
  selected=$(prompt_value 'Номер backup' '1')
  [[ "$selected" =~ ^[0-9]+$ ]] || die 'Некорректный номер.'
  (( 10#$selected >= 1 && 10#$selected <= index )) || die 'Некорректный номер.'
  backup=${backups[$((10#$selected - 1))]}
  confirm "Восстановить состояние до операции из $(basename "$backup")?" 'no' ||
    die 'Восстановление отменено.'

  begin_transaction
  systemctl stop "$SERVICE_NAME" >/dev/null 2>&1 || true
  systemctl stop "$PANEL_SERVICE_NAME" >/dev/null 2>&1 || true
  systemctl stop "$BRIDGE_SERVICE_NAME" >/dev/null 2>&1 || true
  restore_target_from_backup "$backup" 'config' "$CONFIG_DIR"
  restore_target_from_backup "$backup" 'binary' "$CADDY_BIN"
  restore_target_from_backup "$backup" 'unit' "$SERVICE_FILE"
  restore_target_from_backup "$backup" 'web' "$WEB_ROOT"
  restore_target_from_backup "$backup" 'clients' "$OUTPUT_DIR"
  restore_target_from_backup "$backup" 'self' "$SELF_INSTALL_PATH"
  restore_target_from_backup "$backup" 'management-command' "$MANAGEMENT_COMMAND_PATH"
  restore_target_from_backup "$backup" 'caddy-data' "$CADDY_DATA_DIR"
  restore_target_from_backup "$backup" 'logs' "$LOG_DIR"
  restore_target_from_backup "$backup" 'panel-state' "$PANEL_STATE_DIR"
  restore_target_from_backup "$backup" 'panel-binary' "$PANEL_BIN"
  restore_target_from_backup "$backup" 'panel-unit' "$PANEL_SERVICE_FILE"
  restore_target_from_backup "$backup" 'bridge-binary' "$BRIDGE_BIN"
  restore_target_from_backup "$backup" 'bridge-unit' "$BRIDGE_SERVICE_FILE"
  systemctl daemon-reload

  local old_active old_enabled
  old_active=$(awk -F= '$1=="service_active"{print $2}' "${backup}/service.state")
  old_enabled=$(awk -F= '$1=="service_enabled"{print $2}' "${backup}/service.state")
  local old_panel_active old_panel_enabled old_bridge_active old_bridge_enabled
  old_panel_active=$(awk -F= '$1=="panel_active"{print $2}' "${backup}/service.state")
  old_panel_enabled=$(awk -F= '$1=="panel_enabled"{print $2}' "${backup}/service.state")
  old_bridge_active=$(awk -F= '$1=="bridge_active"{print $2}' "${backup}/service.state")
  old_bridge_enabled=$(awk -F= '$1=="bridge_enabled"{print $2}' "${backup}/service.state")
  old_bridge_active=${old_bridge_active:-0}
  old_bridge_enabled=${old_bridge_enabled:-0}
  if [[ "$old_bridge_enabled" == '1' && -f "$BRIDGE_SERVICE_FILE" ]]; then
    systemctl enable "$BRIDGE_SERVICE_NAME" >/dev/null
  else
    systemctl disable "$BRIDGE_SERVICE_NAME" >/dev/null 2>&1 || true
  fi
  if [[ "$old_bridge_active" == '1' && -f "$BRIDGE_SERVICE_FILE" ]]; then
    systemctl start "$BRIDGE_SERVICE_NAME"
    systemctl is-active --quiet "$BRIDGE_SERVICE_NAME"
  else
    systemctl stop "$BRIDGE_SERVICE_NAME" >/dev/null 2>&1 || true
  fi
  if [[ "$old_panel_enabled" == '1' && -f "$PANEL_SERVICE_FILE" ]]; then
    systemctl enable "$PANEL_SERVICE_NAME" >/dev/null
  else
    systemctl disable "$PANEL_SERVICE_NAME" >/dev/null 2>&1 || true
  fi
  if [[ "$old_panel_active" == '1' && -f "$PANEL_SERVICE_FILE" ]]; then
    systemctl start "$PANEL_SERVICE_NAME"
  else
    systemctl stop "$PANEL_SERVICE_NAME" >/dev/null 2>&1 || true
  fi
  if [[ "$old_enabled" == '1' && -f "$SERVICE_FILE" ]]; then
    systemctl enable "$SERVICE_NAME" >/dev/null
  else
    systemctl disable "$SERVICE_NAME" >/dev/null 2>&1 || true
  fi
  if [[ "$old_active" == '1' && -f "$SERVICE_FILE" ]]; then
    systemctl start "$SERVICE_NAME"
    load_settings
    load_users
    run_local_health_checks
  fi
  if [[ -f "$SETTINGS_FILE" ]]; then
    load_settings
    apply_firewall
  else
    remove_all_managed_ufw_rules
  fi
  commit_transaction
  success 'Предыдущее состояние восстановлено.'
}

recover_incomplete_transaction() {
  [[ -f "$TRANSACTION_FILE" && ! -L "$TRANSACTION_FILE" ]] || return 0
  local python_bin backup scope
  python_bin=$(find_python) || die 'Для восстановления transaction нужен Python 3.'
  backup=$("$python_bin" -c '
import json,sys
with open(sys.argv[1], "r", encoding="utf-8") as fh:
    print(json.load(fh)["backup"])
' "$TRANSACTION_FILE")
  scope=$("$python_bin" -c 'import json,sys; print(json.load(open(sys.argv[1], encoding="utf-8")).get("scope", "full"))' "$TRANSACTION_FILE")
  if [[ "$scope" == 'acl' ]]; then
    [[ "$backup" == "${BACKUP_ROOT}/acl-transaction-"* && -d "$backup" && ! -L "$backup" ]] ||
      die 'Найдена повреждённая транзакция ACL.'
  elif [[ "$scope" == 'decoy' ]]; then
    [[ "$backup" == "${BACKUP_ROOT}/decoy-transaction-"* && -d "$backup" && ! -L "$backup" ]] ||
      die 'Найдена повреждённая транзакция HTML-заглушки.'
  elif [[ "$scope" == 'panel_users' ]]; then
    [[ "$backup" == "${BACKUP_ROOT}/panel-users-transaction-"* && -d "$backup" ]] ||
      die 'Найдена повреждённая transaction пользователей.'
  else
    [[ "$scope" == 'full' && "$backup" == "${BACKUP_ROOT}/transaction-"* && -d "$backup" ]] ||
      die 'Найдена повреждённая незавершённая transaction.'
  fi
  warn "Найдена незавершённая операция: $(basename "$backup")."
  confirm 'Автоматически восстановить состояние из её snapshot?' 'yes' ||
    die 'Сначала завершите восстановление незавершённой transaction.'
  CURRENT_BACKUP=$backup
  TRANSACTION_SCOPE=$scope
  SERVICE_WAS_ACTIVE=$(awk -F= '$1=="service_active"{print $2}' "${backup}/service.state")
  SERVICE_WAS_ENABLED=$(awk -F= '$1=="service_enabled"{print $2}' "${backup}/service.state")
  PANEL_SERVICE_WAS_ACTIVE=$(awk -F= '$1=="panel_active"{print $2}' "${backup}/service.state")
  PANEL_SERVICE_WAS_ENABLED=$(awk -F= '$1=="panel_enabled"{print $2}' "${backup}/service.state")
  BRIDGE_SERVICE_WAS_ACTIVE=$(awk -F= '$1=="bridge_active"{print $2}' "${backup}/service.state")
  BRIDGE_SERVICE_WAS_ENABLED=$(awk -F= '$1=="bridge_enabled"{print $2}' "${backup}/service.state")
  PANEL_SERVICE_WAS_ACTIVE=${PANEL_SERVICE_WAS_ACTIVE:-0}
  BRIDGE_SERVICE_WAS_ACTIVE=${BRIDGE_SERVICE_WAS_ACTIVE:-0}
  BRIDGE_SERVICE_WAS_ENABLED=${BRIDGE_SERVICE_WAS_ENABLED:-0}
  PANEL_SERVICE_WAS_ENABLED=${PANEL_SERVICE_WAS_ENABLED:-0}
  TRANSACTION_ARMED=1
  TRANSACTION_COMMITTED=0
  rollback_transaction
}

print_help() {
  cat <<EOF
${APP_NAME} ${APP_VERSION}

Использование:
  sudo bash naiveproxy-manager.sh
  sudo naiveproxy-manager --status
  sudo naiveproxy-manager --diagnose
  sudo naiveproxy-manager --apply-quick PROXY_DOMAIN PROBE_DOMAIN --yes
  sudo naiveproxy-manager
  sudo naiveproxy-manager --apply-manifest SETTINGS_JSON USERS_TSV --yes
  naiveproxy-manager.sh --version

Внутренние тестовые команды:
  --internal-render-config SETTINGS_JSON USERS_TSV
  --internal-render-clients SETTINGS_JSON USERS_TSV OUTPUT_DIR
  --internal-render-site OUTPUT_DIR TITLE
  --internal-validate-settings SETTINGS_JSON USERS_TSV

Внимание: render-config выводит credentials, а render-clients/render-site записывают файлы.

По умолчанию используется HTTP/2 и отдельный домен для probe resistance.
Пользователи, диагностика, настройки, очистка и удаление доступны в меню naiveproxy-manager.
Дополнительно поддерживаются ACME/existing TLS, H2/H3,
несколько пользователей, PAC, decoy site, ACL, destination ports,
upstream hop, lifecycle-операции, backup и автоматический rollback.
EOF
}

noninteractive_guard() {
  require_root
  assert_runtime_paths
  acquire_lock
  ensure_runtime_dir
  [[ ! -e "$TRANSACTION_FILE" && ! -L "$TRANSACTION_FILE" ]] ||
    die 'Есть незавершённая transaction; запустите установщик интерактивно для восстановления.'
}

apply_noninteractive_loaded_plan() {
  update_progress dependencies
  validate_settings
  validate_user_arrays || die 'Невалидный набор пользователей.'
  check_supported_platform
  install_dependencies
  run_preflight
  local candidate_binary
  if [[ -f "$MANIFEST_FILE" ]]; then
    verify_manifest_drift >/dev/null ||
      die 'Обнаружен config drift; non-interactive apply запрещён.'
    prune_completed_update_snapshots || warn 'Не удалось очистить старые автоматические снимки перед сборкой.'
    candidate_binary=$(stage_installed_binary || true)
  fi
  if [[ -z "${candidate_binary:-}" ]]; then
    prepare_candidate_binary
    candidate_binary=$PREPARED_CANDIDATE
  fi
  # Applying a manifest is also an installer/update path: always build the
  # pinned panel release so an existing server receives the current frontend,
  # backend and manager bridge. The auth candidate below preserves admin state.
  prepare_panel_binary
  require_prepared_panel fresh || { error 'Обновление остановлено: обязательные тесты не пройдены.'; return 1; }
  prepare_panel_auth_candidate
  local -a artifacts=()
  prepare_plan_artifacts
  artifacts=("$PREPARED_PLAN_FILE" "$PREPARED_USERS_FILE" "$PREPARED_CADDY_FILE")
  [[ -s "${artifacts[0]}" && -s "${artifacts[1]}" && -s "${artifacts[2]}" ]] ||
    die 'Не удалось подготовить plan artifacts.'
  apply_installation "$candidate_binary" "${artifacts[0]}" "${artifacts[1]}" "${artifacts[2]}"
}

apply_quick_noninteractive() {
  [[ $# == 3 && "$3" == '--yes' ]] ||
    die 'Формат: --apply-quick PROXY_DOMAIN PROBE_DOMAIN --yes'
  noninteractive_guard
  DOMAIN=${1,,}
  PROBE_SECRET=${2,,}
  is_valid_domain "$DOMAIN" || die 'Некорректный домен прокси.'
  is_valid_domain "$PROBE_SECRET" || die 'Некорректный домен probe.'
  [[ "$DOMAIN" != "$PROBE_SECRET" ]] || die 'Домены должны различаться.'
  INSTALL_MODE='quick'
  SERVER_BUILD_MODE='source_patched'
  TLS_MODE='acme'
  ACME_EMAIL=''
  HTTP3_ENABLED='false'
  AUTO_HTTPS_REDIRECTS='true'
  DECOY_MODE='static'
  DECOY_TITLE='Web Service'
  PROBE_MODE='secret_domain'
  PROBE_SECRET=${2,,}
  is_valid_domain "$PROBE_SECRET" || die 'Некорректный домен probe.'
  PAC_ENABLED='false'
  HIDE_IP='true'
  HIDE_VIA='true'
  TARGET_PORTS_MODE='web'
  TARGET_PORTS='80 443'
  ACL_MODE='hardened'
  ACL_CUSTOM=''
  UPSTREAM_URL=''
  DIAL_TIMEOUT='30s'
  MAX_IDLE_CONNS='256'
  MAX_IDLE_CONNS_PER_HOST='8'
  MANAGE_UFW='true'
  OPEN_HTTP_PORT='true'
  create_generated_users 1 user
  apply_noninteractive_loaded_plan
}

apply_manifest_noninteractive() {
  [[ $# == 3 && "$3" == '--yes' ]] ||
    die 'Формат: --apply-manifest SETTINGS_JSON USERS_TSV --yes'
  noninteractive_guard
  load_settings "$1"
  load_users "$2"
  apply_noninteractive_loaded_plan
}


change_panel_basepath_flow() {
  load_settings
  load_users
  [[ -x "$PANEL_BIN" && -f "$PANEL_AUTH_FILE" && ! -L "$PANEL_AUTH_FILE" ]] ||
    die 'Панель или файл авторизации не найдены.'
  local python_bin candidate plan_file users_file caddy_candidate old_auth old_caddy new_basepath
  python_bin=$(find_python)
  new_basepath=$("$python_bin" -c 'import secrets; print(secrets.token_urlsafe(24))')
  [[ "$new_basepath" =~ ^[A-Za-z0-9_-]{32,64}$ ]] || die 'Не удалось создать безопасный basePath.'
  if [[ "${1:-}" != --yes ]]; then
    confirm 'Изменить секретный адрес панели? Старый адрес после применения перестанет работать.' 'no' ||
      { info 'Изменение basePath отменено.'; return 0; }
  fi
  candidate=$(mktemp "${RUNTIME_DIR}/panel-auth-basepath.XXXXXX")
  plan_file=$(mktemp "${RUNTIME_DIR}/panel-plan-basepath.XXXXXX")
  users_file=$(mktemp "${RUNTIME_DIR}/panel-users-basepath.XXXXXX")
  caddy_candidate=$(mktemp "${RUNTIME_DIR}/panel-caddy-basepath.XXXXXX")
  old_auth=$(mktemp "${RUNTIME_DIR}/panel-auth-previous.XXXXXX")
  old_caddy=$(mktemp "${RUNTIME_DIR}/panel-caddy-previous.XXXXXX")
  cp -- "$PANEL_AUTH_FILE" "$candidate"
  cp -- "$PANEL_AUTH_FILE" "$old_auth"
  cp -- "$CADDY_CONFIG" "$old_caddy"
  chmod 0600 "$candidate" "$old_auth" "$old_caddy" "$plan_file" "$users_file" "$caddy_candidate"
  "$PANEL_BIN" -auth-file "$candidate" -set-basepath "$new_basepath"
  PANEL_BASEPATH=$new_basepath
  write_plan_json "$plan_file"
  write_users_file "$users_file"
  render_caddyfile "$plan_file" "$users_file" "$PANEL_BASEPATH" >"$caddy_candidate"
  if ! runuser -u "$SERVICE_USER" -- env "HOME=$CADDY_DATA_DIR" "XDG_DATA_HOME=$CADDY_DATA_DIR" "XDG_CONFIG_HOME=$CADDY_DATA_DIR" \
      "$CADDY_BIN" adapt --config "$caddy_candidate" --adapter caddyfile --validate >/dev/null; then
    die 'Новая конфигурация Caddy не прошла проверку; действующие настройки не изменены.'
  fi
  install_file_atomically "$candidate" "$PANEL_AUTH_FILE" 0600 "$PANEL_USER" "$PANEL_GROUP"
  install_file_atomically "$caddy_candidate" "$CADDY_CONFIG" 0640 root "$SERVICE_GROUP"
  if ! systemctl restart "$PANEL_SERVICE_NAME" || ! systemctl restart "$SERVICE_NAME" ||
     ! systemctl is-active --quiet "$PANEL_SERVICE_NAME" || ! systemctl is-active --quiet "$SERVICE_NAME" ||
     ! curl -k -fsS -o /dev/null --resolve "${DOMAIN}:443:127.0.0.1" --connect-timeout 3 --max-time 8 "https://${DOMAIN}/${PANEL_BASEPATH}/login"; then
    warn 'Не удалось применить новый адрес. Возвращаю прежние файлы конфигурации.'
    install_file_atomically "$old_auth" "$PANEL_AUTH_FILE" 0600 "$PANEL_USER" "$PANEL_GROUP"
    install_file_atomically "$old_caddy" "$CADDY_CONFIG" 0640 root "$SERVICE_GROUP"
    systemctl restart "$PANEL_SERVICE_NAME" >/dev/null 2>&1 || true
    systemctl restart "$SERVICE_NAME" >/dev/null 2>&1 || true
    die 'Изменение basePath отменено; прежний адрес панели восстановлен.'
  fi
  install_manifest
  success 'Секретный адрес панели изменён.'
  printf '\nНовый адрес панели: https://%s/%s/login\n\n' "$DOMAIN" "$PANEL_BASEPATH"
}

change_panel_admin_flow() {
  [[ -x "$PANEL_BIN" && -f "$PANEL_AUTH_FILE" && ! -L "$PANEL_AUTH_FILE" ]] ||
    die 'Панель или файл авторизации не найдены.'
  load_settings
  read_panel_basepath
  local candidate old_auth credentials_file python_bin panel_login panel_password panel_url
  if [[ "${1:-}" != --yes ]]; then
    confirm 'Сгенерировать новые логин и пароль администратора? Старые данные перестанут работать.' 'no' ||
      { info 'Генерация новых данных администратора отменена.'; return 0; }
  fi
  candidate=$(mktemp "${RUNTIME_DIR}/panel-auth-admin.XXXXXX")
  old_auth=$(mktemp "${RUNTIME_DIR}/panel-auth-admin-previous.XXXXXX")
  credentials_file=$(mktemp "${RUNTIME_DIR}/panel-admin-credentials.XXXXXX")
  cp -- "$PANEL_AUTH_FILE" "$candidate"
  cp -- "$PANEL_AUTH_FILE" "$old_auth"
  chmod 0600 "$candidate" "$old_auth" "$credentials_file"
  "$PANEL_BIN" -auth-file "$candidate" -admin-recovery-public-key "$ADMIN_RECOVERY_PUBLIC_KEY" -generate-admin >"$credentials_file" ||
    die 'Не удалось сгенерировать новые данные администратора. Текущие данные сохранены.'
  python_bin=$(find_python)
  panel_login=$("$python_bin" -c 'import json,sys; print(json.load(open(sys.argv[1], encoding="utf-8"))["username"])' "$credentials_file")
  panel_password=$("$python_bin" -c 'import json,sys; print(json.load(open(sys.argv[1], encoding="utf-8"))["password"])' "$credentials_file")
  [[ -n "$panel_login" && -n "$panel_password" ]] ||
    die 'Генератор вернул неполные данные. Текущие данные сохранены.'
  install_file_atomically "$candidate" "$PANEL_AUTH_FILE" 0600 "$PANEL_USER" "$PANEL_GROUP"
  if ! systemctl restart "$PANEL_SERVICE_NAME" || ! systemctl is-active --quiet "$PANEL_SERVICE_NAME"; then
    install_file_atomically "$old_auth" "$PANEL_AUTH_FILE" 0600 "$PANEL_USER" "$PANEL_GROUP"
    systemctl restart "$PANEL_SERVICE_NAME" >/dev/null 2>&1 || true
    die 'Не удалось перезапустить панель. Прежние данные администратора восстановлены.'
  fi
  install_manifest
  panel_url="https://${DOMAIN}/${PANEL_BASEPATH}/login"
  printf '\nНовые данные администратора панели (сохраните их сейчас):\nURL: %s\nЛогин: %s\nПароль: %s\n\n' "$panel_url" "$panel_login" "$panel_password" >&2
  success 'Данные администратора успешно сгенерированы и применены.'
}

# Hold the installer lock only for an action, never while browsing menus
# or sending a user operation to manager bridge (which needs its own lock).
audit_cli() {
  # Only fixed action labels, never arguments or credentials. Root bridge and
  # CLI use the same lock and bounded log; the panel has restricted audit RPC access.
  [[ "$TEST_MODE" != 1 && "$SOURCE_ONLY" != 1 && -d "$CONFIG_DIR" && ! -L "$CONFIG_DIR" ]] || return 0
  if [[ -x "$BRIDGE_BIN" && ! -L "$BRIDGE_BIN" && $("$BRIDGE_BIN" -h 2>&1) == *"-audit-cli-action"* ]]; then
    "$BRIDGE_BIN" -install-root "$INSTALL_ROOT" -audit-dir "$AUDIT_DIR" -audit-legacy-dir "$CONFIG_DIR" -audit-cli-action "$1" -audit-cli-status "$2"
    return
  fi
  "$(find_python)" - "$CONFIG_DIR" "$1" "$2" <<'PY'
import fcntl,json,os,pathlib,stat,sys,time
root,action,status=sys.argv[1:]
if not all(c.isascii() and (c.isalnum() or c in "._-") for c in action+status): raise SystemExit(1)
root=pathlib.Path(root)
flags=os.O_NOFOLLOW|os.O_CLOEXEC
def secure(fd):
    s=os.fstat(fd)
    if not stat.S_ISREG(s.st_mode) or s.st_uid!=0 or stat.S_IMODE(s.st_mode)!=0o600: raise OSError("unsafe audit file")
with os.fdopen(os.open(root/"audit.lock",os.O_CREAT|os.O_RDWR|flags,0o600),"r+") as lock:
    secure(lock.fileno());fcntl.flock(lock,fcntl.LOCK_EX)
    path=root/"audit.jsonl"
    if path.exists() or path.is_symlink():
        s=path.lstat()
        if not stat.S_ISREG(s.st_mode) or s.st_uid!=0 or stat.S_IMODE(s.st_mode)!=0o600: raise OSError("unsafe audit file")
        if s.st_size>=2*1024*1024: os.replace(path,root/"audit.jsonl.1")
    with os.fdopen(os.open(path,os.O_WRONLY|os.O_APPEND|os.O_CREAT|flags,0o600),"a") as out:
        secure(out.fileno())
        out.write(json.dumps({"at":int(time.time()),"source":"cli","action":action,"target":"","status":status})+"\n")
PY
}

management_locked_action() {
  acquire_lock
  ensure_runtime_dir
  recover_incomplete_transaction
  CLI_AUDIT_ACTION="cli.$1"
  audit_cli "$CLI_AUDIT_ACTION" started || true
  "$@"
  audit_cli "$CLI_AUDIT_ACTION" completed || true
  CLI_AUDIT_ACTION=''
  cleanup_runtime_dir
  cleanup_build_area
  if ! is_test_mode; then exec 9>&-; fi
  LOCK_ACQUIRED=0
}

panel_settings_flow() {
  local choice
  while true; do
    choice=$(menu 'Настройки панели' \
      'Изменить DNS-записи прокси и probe resistance' \
      'Посмотреть данные панели' \
      'Изменить basePath' \
      'Изменить данные администратора' \
      'Назад')
    case "$choice" in
      1) management_locked_action change_panel_domains_flow ;;
      2) management_locked_action show_panel_credentials ;;
      3) management_locked_action change_panel_basepath_flow ;;
      4) management_locked_action change_panel_admin_flow ;;
      5) return 0 ;;
    esac
  done
}

interactive_main() {
  require_root
  require_tty
  assert_runtime_paths
  acquire_lock
  ensure_runtime_dir
  recover_incomplete_transaction
  print_banner

  local action
  action=$(menu 'Действие' \
    'Установка / обновление' \
    'Выход')
  case "$action" in
    1) run_install_flow ;;
    2) return 0 ;;
  esac
}

management_main() {
  require_root
  require_tty
  assert_runtime_paths
  [[ -f "$SETTINGS_FILE" && -f "$USERS_FILE" ]] || die 'NaiveProxy ещё не установлен. Запустите установочный скрипт.'
  local action
  while true; do
    action=$(menu 'Управление NaiveProxy' \
      'Управление пользователями' \
      'Настройки панели' \
      'Диагностика' \
      'Очистка от мусора' \
      'Удаление' \
      'Выход')
    case "$action" in
      1) cli_users_flow ;;
      2) panel_settings_flow ;;
      3) management_locked_action diagnose_installation --menu ;;
      4) management_locked_action cleanup_managed_garbage ;;
      5)
        management_locked_action uninstall_flow
        # A completed uninstall removes the command and its configuration.
        # A cancelled uninstall leaves the menu open.
        if [[ ! -f "$SETTINGS_FILE" ]]; then return 0; fi
        ;;
      6) return 0 ;;
    esac
  done
}

# Public commands intentionally never acquire the installer lock for user
# changes: the bridge owns that transaction and waits for the child manager.
cli_installed_guard() {
  require_root
  assert_runtime_paths
  [[ -f "$SETTINGS_FILE" && ! -L "$SETTINGS_FILE" && -f "$USERS_FILE" && ! -L "$USERS_FILE" ]] ||
    die 'NaiveProxy не установлен.'
  [[ ! -e "$TRANSACTION_FILE" && ! -L "$TRANSACTION_FILE" ]] ||
    die 'Есть незавершённая транзакция. Запустите менеджер интерактивно для восстановления.'
}

cli_usage() {
  cat <<'EOF'
Использование: naiveproxy-manager [команда]

  Без аргументов / --manage              Интерактивное меню
  users list [--json]                     Список пользователей
  users show LOGIN                        Данные пользователя (JSON)
  users add LOGIN [--password-stdin | --generate-password]
      [--expires RFC3339|none] [--limit-gb N] [--disabled]
  users delete LOGIN --yes
  users rename LOGIN NEW_LOGIN
  users password LOGIN [--password-stdin | --generate-password]
  users update LOGIN [--expires RFC3339|none] [--limit-gb N]
      [--enabled | --disabled]
  users enable LOGIN
  users disable LOGIN
  users reset-traffic LOGIN --yes

  panel show                              URL, логин и доступный пароль
  panel domains                           Текущие DNS-имена
  panel set-domains [--proxy DOMAIN] [--probe DOMAIN] --yes
  panel rotate-basepath --yes              Сгенерировать новый адрес панели
  panel reset-admin --yes                  Сгенерировать новые данные админа
  panel reset-totp --yes                   Отключить TOTP (аварийный доступ root)

  update --check                          Проверить обновление из текущей ветки
  update --source                         Показать выбранный источник обновлений
  update --source BRANCH                  Выбрать ветку репозитория (root)
  update --yes                            Установить обновление (root)
  update --yes --allow-branch-switch       Явно разрешить переход между расходящимися ветками
  status                                  Состояние установки
  diagnose                                Healthcheck (код 1 при ошибках)
  cleanup                                 Очистить временные файлы
  uninstall --yes [--accept-drift]         Удалить установку, оставить бэкапы
  --help                                  Эта справка

Пароль пользователя по умолчанию генерируется и выводится один раз.
--password-stdin читает одну строку без передачи пароля в аргументах процесса.
Срок none и лимит 0 снимают соответствующее ограничение.
При users update неуказанные поля сохраняются. Лимит в ГиБ (1 ГиБ = 2^30 байт).
Пароль старого администратора, сохранённый только как хеш, невосстановим.
Все изменения выполняются от root. Команды не требуют TTY.
EOF
}

cli_policy_value() {
  "$(find_python)" - "$1" "$2" <<'PY'
import datetime,decimal,re,sys
kind,value=sys.argv[1:]
if kind=="expiry":
    if value=="none": print("");sys.exit(0)
    if not re.fullmatch(r"\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(?:\.\d{1,9})?(?:Z|[+-]\d\d:\d\d)",value): raise SystemExit("Некорректный срок RFC3339")
    try: datetime.datetime.fromisoformat(value.replace("Z","+00:00"))
    except ValueError: raise SystemExit("Некорректная дата")
    print(value)
elif kind=="limit":
    if not re.fullmatch(r"\d{1,12}(?:[.,]\d{1,40})?",value): raise SystemExit("Некорректный лимит")
    decimal.getcontext().prec=60
    n=int(decimal.Decimal(value.replace(",","."))*1073741824)
    if n>2**63-1: raise SystemExit("Слишком большой лимит")
    print(n)
else: raise SystemExit("Неизвестный параметр")
PY
}

cli_read_password() {
  local mode=$1 value=''
  if [[ "$mode" == stdin ]]; then
    IFS= read -r value || [[ -n "$value" ]] || die 'Не получен пароль из stdin.'
  else
    value=$(generate_password)
  fi
  is_valid_password "$value" || die 'Пароль не соответствует требованиям (12–128 допустимых символов).'
  printf '%s' "$value"
}

cli_users_command() {
  local action=${1:-} username password mode='' expiry='__keep__' limit='__keep__' disabled='__keep__' new_username
  [[ -n "$action" ]] || die 'Укажите действие users. Используйте --help.'
  shift
  if [[ "$action" == list ]]; then
    [[ $# == 0 || ( $# == 1 && "$1" == --json ) ]] || die 'Использование: users list [--json]'
    cli_installed_guard
    cli_bridge users.list "$@"
    return
  fi
  [[ $# -ge 1 ]] || die 'Укажите логин пользователя.'
  username=$1; shift
  is_valid_username "$username" || die 'Недопустимый логин пользователя.'
  case "$action" in
    show|enable|disable)
      [[ $# == 0 ]] || die 'Лишние аргументы.'
      cli_installed_guard
      case "$action" in
        show) cli_bridge users.show "$username" ;;
        enable) cli_bridge users.update "$username" '__keep__' '__keep__' false ;;
        disable) cli_bridge users.update "$username" '__keep__' '__keep__' true ;;
      esac ;;
    delete|reset-traffic)
      [[ $# == 1 && "$1" == --yes ]] || die 'Подтвердите действие флагом --yes.'
      cli_installed_guard
      cli_bridge "users.$action" "$username" ;;
    rename)
      [[ $# == 1 ]] || die 'Использование: users rename LOGIN NEW_LOGIN'
      new_username=$1
      is_valid_username "$new_username" || die 'Недопустимый новый логин.'
      cli_installed_guard
      cli_bridge users.rename "$username" "$new_username" '' ;;
    add|password|update)
      while (( $# > 0 )); do
        case "$1" in
          --password-stdin|--generate-password)
            [[ "$action" != update && -z "$mode" ]] || die 'Недопустимый или повторный способ ввода пароля.'
            if [[ "$1" == --password-stdin ]]; then mode=stdin; else mode=generate; fi
            shift ;;
          --expires)
            [[ "$action" != password && $# -ge 2 && "$expiry" == '__keep__' ]] || die 'Укажите срок один раз.'
            expiry=$(cli_policy_value expiry "$2"); shift 2 ;;
          --limit-gb)
            [[ "$action" != password && $# -ge 2 && "$limit" == '__keep__' ]] || die 'Укажите лимит один раз.'
            limit=$(cli_policy_value limit "$2"); shift 2 ;;
          --enabled|--disabled)
            [[ "$action" != password && "$disabled" == '__keep__' ]] || die 'Укажите статус один раз.'
            if [[ "$1" == --disabled ]]; then disabled=true; else disabled=false; fi
            shift ;;
          *) die "Неизвестный параметр users: $1" ;;
        esac
      done
      cli_installed_guard
      if [[ "$action" == update ]]; then
        [[ "$expiry" != '__keep__' || "$limit" != '__keep__' || "$disabled" != '__keep__' ]] || die 'Укажите хотя бы один изменяемый параметр.'
        cli_bridge users.update "$username" "$expiry" "$limit" "$disabled"
      else
        mode=${mode:-generate}
        password=$(cli_read_password "$mode")
        if [[ "$action" == add ]]; then
          [[ "$expiry" != '__keep__' ]] || expiry=''
          [[ "$limit" != '__keep__' ]] || limit=0
          [[ "$disabled" != '__keep__' ]] || disabled=false
          cli_bridge users.create "$username" "$password" "$expiry" "$limit" "$disabled"
        else
          cli_bridge users.rotate "$username" "$password"
        fi
        if [[ "$mode" == generate ]]; then printf 'Логин: %s\nПароль: %s\n' "$username" "$password"; fi
      fi ;;
    *) die 'Неизвестное действие users. Используйте --help.' ;;
  esac
}

cli_panel_command() {
  local action=${1:-} proxy='' probe='' yes=0
  [[ -n "$action" ]] || die 'Укажите действие panel. Используйте --help.'
  shift
  case "$action" in
    show|domains)
      [[ $# == 0 ]] || die 'Лишние аргументы.'
      cli_installed_guard
      noninteractive_guard
      if [[ "$action" == show ]]; then show_panel_credentials; else load_settings; printf 'Прокси: %s\nProbe: %s\n' "$DOMAIN" "$PROBE_SECRET"; fi ;;
    rotate-basepath|reset-admin|reset-totp)
      [[ $# == 1 && "$1" == --yes ]] || die 'Подтвердите изменение флагом --yes.'
      cli_installed_guard
      noninteractive_guard
      case "$action" in rotate-basepath) change_panel_basepath_flow --yes ;; reset-admin) change_panel_admin_flow --yes ;; reset-totp) reset_panel_totp ;; esac ;;
    set-domains)
      while (( $# > 0 )); do
        case "$1" in
          --proxy) [[ $# -ge 2 && -z "$proxy" ]] || die 'Укажите --proxy один раз.'; proxy=${2,,}; is_valid_domain "$proxy" || die 'Недопустимый домен прокси.'; shift 2 ;;
          --probe) [[ $# -ge 2 && -z "$probe" ]] || die 'Укажите --probe один раз.'; probe=${2,,}; is_valid_domain "$probe" || die 'Недопустимый домен probe.'; shift 2 ;;
          --yes) [[ "$yes" == 0 ]] || die 'Повторный --yes.'; yes=1; shift ;;
          *) die "Неизвестный параметр panel: $1" ;;
        esac
      done
      [[ "$yes" == 1 && ( -n "$proxy" || -n "$probe" ) ]] || die 'Укажите --proxy и/или --probe, а также --yes.'
      cli_installed_guard
      noninteractive_guard
      change_panel_domains_flow --yes "$proxy" "$probe" ;;
    *) die 'Неизвестное действие panel. Используйте --help.' ;;
  esac
}

cli_dispatch() {
  local group=$1 arg yes=0 drift=''
  shift
  for arg in "$@"; do
    if [[ "$arg" == --help || "$arg" == -h ]]; then cli_usage; return 0; fi
  done
  case "$group" in
    users) cli_users_command "$@" ;;
    update) cli_update_command "$@" ;;
    panel)
      case "${1:-}" in set-domains|rotate-basepath|reset-admin|reset-totp) CLI_AUDIT_ACTION="panel.$1" ;; esac
      if [[ -n "$CLI_AUDIT_ACTION" ]]; then audit_cli "$CLI_AUDIT_ACTION" started || true; fi
      cli_panel_command "$@"
      if [[ -n "$CLI_AUDIT_ACTION" ]]; then audit_cli "$CLI_AUDIT_ACTION" succeeded || true; fi
      CLI_AUDIT_ACTION='' ;;
    status|diagnose|cleanup)
      [[ $# == 0 ]] || die 'Лишние аргументы.'
      cli_installed_guard
      noninteractive_guard
      case "$group" in
        status) show_installation_status ;;
        diagnose) diagnose_installation --cli ;;
        cleanup) CLI_AUDIT_ACTION=cli.cleanup; audit_cli "$CLI_AUDIT_ACTION" started || true; cleanup_managed_garbage; audit_cli "$CLI_AUDIT_ACTION" succeeded || true; CLI_AUDIT_ACTION='' ;;
      esac ;;
    uninstall)
      for arg in "$@"; do
        case "$arg" in
          --yes) [[ "$yes" == 0 ]] || die 'Повторный --yes.'; yes=1 ;;
          --accept-drift) [[ -z "$drift" ]] || die 'Повторный --accept-drift.'; drift=$arg ;;
          *) die "Неизвестный параметр удаления: $arg" ;;
        esac
      done
      [[ "$yes" == 1 ]] || die 'Для полного удаления требуется --yes.'
      cli_installed_guard
      noninteractive_guard
      CLI_AUDIT_ACTION=cli.uninstall
      audit_cli "$CLI_AUDIT_ACTION" started || true
      uninstall_flow --yes "$drift"
      CLI_AUDIT_ACTION='' ;;
  esac
}

# Source selection is persistent local state, not part of the installed release.
valid_update_source_ref() {
  local ref=$1 branch
  [[ "$ref" == refs/heads/* ]] || return 1
  branch=${ref#refs/heads/}
  [[ "$branch" =~ ^[A-Za-z0-9][A-Za-z0-9._/-]{0,199}$ ]] &&
    git check-ref-format "$ref" >/dev/null 2>&1
}

read_update_source() {
  local file="${PANEL_STATE_DIR}/update-source" ref
  if [[ ! -e "$file" && ! -L "$file" ]]; then
    printf '%s\n' "$PANEL_SOURCE_REF"
    return 0
  fi
  [[ -f "$file" && ! -L "$file" && "$(stat -c '%u:%a:%s' -- "$file")" =~ ^0:644:[0-9]{1,3}$ ]] ||
    die 'Небезопасный файл источника обновлений.'
  ref=$(cat -- "$file")
  valid_update_source_ref "$ref" || die 'Некорректный сохранённый источник обновлений.'
  printf '%s\n' "$ref"
}

resolve_update_head() {
  local ref=$1 result sha actual
  valid_update_source_ref "$ref" || die 'Недопустимое имя ветки.'
  result=$(git ls-remote --exit-code --refs https://github.com/get-rked/NaiveProxy.git "$ref") ||
    die 'Ветка не найдена или GitHub недоступен.'
  IFS=$'\t' read -r sha actual <<<"$result"
  [[ "$sha" =~ ^[a-f0-9]{40}$ && "$actual" == "$ref" && "$result" != *$'\n'* ]] ||
    die 'Не удалось однозначно определить коммит ветки.'
  printf '%s\n' "$sha"
}

select_update_source() {
  local ref="refs/heads/${1#refs/heads/}" candidate latest
  valid_update_source_ref "$ref" || die 'Недопустимое имя ветки.'
  noninteractive_guard
  if systemctl is-active --quiet naiveproxy-stable-update.service; then
    die 'Смена источника запрещена во время обновления.'
  fi
  latest=$(resolve_update_head "$ref") || die 'Источник не изменён.'
  [[ -d "$PANEL_STATE_DIR" && ! -L "$PANEL_STATE_DIR" ]] ||
    die 'Каталог состояния панели не найден.'
  candidate=$(mktemp "${RUNTIME_DIR}/update-source.XXXXXX")
  printf '%s\n' "$ref" >"$candidate"
  install_file_atomically "$candidate" "${PANEL_STATE_DIR}/update-source" 0644 root root
  rm -f -- "$candidate"
  success "Источник обновлений: ${ref#refs/heads/} (${latest:0:8}). Установленная версия не изменена."
}

update_relation_allowed() {
  local relation=$1 installed_ref=$2 selected_ref=$3 allow_switch=$4
  [[ "$relation" == ahead ]] && return 0
  [[ "$allow_switch" == 1 && "$installed_ref" != "$selected_ref" &&
     ( "$relation" == behind || "$relation" == diverged ) ]]
}

cli_update_command() {
  local allow_switch=0
  if [[ "${1:-}" == --source ]]; then
    [[ $# -le 2 ]] || die 'Использование: naiveproxy-manager update --source [BRANCH]'
    cli_installed_guard
    if [[ $# == 2 ]]; then select_update_source "$2"; else
      local ref
      ref=$(read_update_source) || die 'Не удалось прочитать источник.'
      printf '%s\n' "${ref#refs/heads/}"
    fi
    return 0
  fi
  if [[ $# == 2 && "$1" == --yes && "$2" == --allow-branch-switch ]]; then
    allow_switch=1
  else
    [[ $# == 1 && ( "$1" == --check || "$1" == --yes ) ]] ||
      die 'Использование: naiveproxy-manager update --check | --yes [--allow-branch-switch] | --source [BRANCH]'
  fi
  cli_installed_guard
  local installed installed_ref latest relation source_ref
  source_ref=$(read_update_source) || die 'Не удалось прочитать источник.'
  [[ -f "${PANEL_STATE_DIR}/release.json" && ! -L "${PANEL_STATE_DIR}/release.json" ]] ||
    die 'Версия установки неизвестна. Один раз обновитесь обычным установщиком.'
  installed=$("$(find_python)" -c 'import json,sys; print(json.load(open(sys.argv[1]))["commit"])' "${PANEL_STATE_DIR}/release.json")
  installed_ref=$("$(find_python)" -c 'import json,sys; print(json.load(open(sys.argv[1]))["branch"])' "${PANEL_STATE_DIR}/release.json")
  [[ "$installed" =~ ^[a-f0-9]{40}$ ]] || die 'Версия установки неизвестна.'
  latest=$(resolve_update_head "$source_ref") || die 'Не удалось проверить источник.'
  printf 'Источник: %s\nУстановленная ветка: %s\nУстановлено: %s\nДоступно: %s\n' "${source_ref#refs/heads/}" "${installed_ref#refs/heads/}" "$installed" "$latest"
  if [[ "$installed" == "$latest" ]]; then info 'Установлена актуальная версия.'; return 0; fi
  relation=$(curl --fail --silent --show-error --connect-timeout 10 --max-time 30 \
    "https://api.github.com/repos/get-rked/NaiveProxy/compare/${installed}...${latest}" |
    "$(find_python)" -c 'import json,sys; print(json.load(sys.stdin)["status"])')
  if ! update_relation_allowed "$relation" "$installed_ref" "$source_ref" "$allow_switch"; then
    if update_relation_allowed "$relation" "$installed_ref" "$source_ref" 1; then
      if [[ "$1" == --check ]]; then
        info 'Ветка расходится с установленной. Для явного перехода: naiveproxy-manager update --yes --allow-branch-switch'
        return 0
      fi
      die 'Для перехода на расходящуюся ветку требуется --allow-branch-switch.'
    fi
    die 'Ветка не является продолжением установленной версии; понижение версии в пределах одной ветки запрещено.'
  fi
  if [[ "$1" == --check ]]; then info 'Доступно обновление. Для установки: naiveproxy-manager update --yes'; return 0; fi
  # The root caller owns the service, which survives the bridge/panel restart.
  # Do not acquire the installer lock here: the child owns that lock.
  systemd-run --unit=naiveproxy-stable-update --collect --wait --pipe \
    --property=Type=exec --property=RuntimeMaxSec=3600 --property=TimeoutStopSec=120 \
    "$SELF_INSTALL_PATH" --internal-update-stable "$latest" "$source_ref" "$allow_switch"
}

write_update_status() {
  local commit=$1 status=$2 stage=$3 temp
  [[ "$commit" =~ ^[a-f0-9]{40}$ && "$status" =~ ^(running|succeeded|failed)$ && "$stage" =~ ^[a-z_]+$ ]] || return 1
  [[ -d "$PANEL_STATE_DIR" && ! -L "$PANEL_STATE_DIR" ]] || return 1
  temp=$(mktemp "${PANEL_STATE_DIR}/.update-status.XXXXXX")
  printf '{"status":"%s","stage":"%s","commit":"%s","at":%s}\n' "$status" "$stage" "$commit" "$(date +%s)" >"$temp"
  chmod 0644 "$temp"
  chown root:root "$temp"
  mv -fT -- "$temp" "${PANEL_STATE_DIR}/update-status.json"
}

update_progress() {
  local commit=${NAIVEPROXY_MANAGER_UPDATE_COMMIT:-}
  [[ "$commit" =~ ^[a-f0-9]{40}$ ]] || return 0
  if ! write_update_status "$commit" running "$1"; then warn 'Не удалось сохранить этап обновления.'; fi
}

write_installed_release() {
  [[ "$PREPARED_PANEL_COMMIT" =~ ^[a-f0-9]{40}$ ]] || return 0
  local temp release_ref="$PANEL_SOURCE_REF"
  if [[ -n "${NAIVEPROXY_MANAGER_SELECTED_SOURCE:-}" && "${NAIVEPROXY_MANAGER_PINNED_RELEASE:-}" == "$PREPARED_PANEL_COMMIT" ]]; then
    release_ref=$NAIVEPROXY_MANAGER_SELECTED_SOURCE
    valid_update_source_ref "$release_ref" || die 'Некорректная ветка установленной версии.'
  fi
  temp=$(mktemp "${RUNTIME_DIR}/release.XXXXXX")
  printf '{"commit":"%s","branch":"%s","caddy":"%s","forwardproxy":"%s"}\n' "$PREPARED_PANEL_COMMIT" "$release_ref" "$CADDY_CORE_VERSION" "$FORWARDPROXY_SOURCE_REF" >"$temp"
  install_file_atomically "$temp" "${PANEL_STATE_DIR}/release.json" 0644 root root
}
# Root CLI owns the update service. No web or Manager Bridge RPC can start it.
run_stable_update() {
  require_root
  assert_runtime_paths
  [[ $# == 3 && "$1" =~ ^[a-f0-9]{40}$ && "$3" =~ ^[01]$ ]] || die 'Недопустимые параметры обновления.'
  local requested=$1 source_ref=$2 allow_switch=$3 latest installed installed_ref compare temp script_file rc=0 selected
  selected=$(read_update_source) || die 'Не удалось прочитать источник.'
  if [[ "$selected" != "$source_ref" ]] || ! valid_update_source_ref "$source_ref"; then
    die 'Источник обновлений изменился.'
  fi
  [[ -f "$SETTINGS_FILE" && -f "$USERS_FILE" && -f "${PANEL_STATE_DIR}/release.json" ]] || die 'Неизвестная версия установки.'
  installed=$("$(find_python)" -c 'import json,sys; print(json.load(open(sys.argv[1]))["commit"])' "${PANEL_STATE_DIR}/release.json")
  installed_ref=$("$(find_python)" -c 'import json,sys; print(json.load(open(sys.argv[1]))["branch"])' "${PANEL_STATE_DIR}/release.json")
  [[ "$installed" =~ ^[a-f0-9]{40}$ && "$installed" != "$requested" ]] || die 'Обновление не требуется.'
  # This directory is private and is not part of the installer staging area.
  temp=$(mktemp -d "${STATE_DIR}/stable-update.XXXXXX")
  chmod 0700 "$temp"
  script_file="$temp/naiveproxy-manager.sh"
  write_update_status "$requested" running verify
  audit_cli update.stable started || true
  # Separate strict child shell: failures must not be masked by a conditional
  # invocation of the installer functions. The existing installer owns flock.
  (
    trap - ERR EXIT INT TERM
    set -Eeuo pipefail
    latest=$(resolve_update_head "$source_ref")
    [[ "$latest" == "$requested" ]]
    download_file "https://api.github.com/repos/get-rked/NaiveProxy/compare/${installed}...${requested}" "$temp/compare.json"
    compare=$("$(find_python)" -c 'import json,sys; print(json.load(open(sys.argv[1]))["status"])' "$temp/compare.json")
    update_relation_allowed "$compare" "$installed_ref" "$source_ref" "$allow_switch"
    write_update_status "$requested" running download
    download_file "https://raw.githubusercontent.com/get-rked/NaiveProxy/${requested}/naiveproxy-manager.sh" "$script_file"
    chmod 0700 "$script_file"
    bash -n "$script_file"
    # An older installer would remove the source-selection command and
    # silently return to its hardcoded branch. Do not lose the management path.
    if [[ -e "${PANEL_STATE_DIR}/update-source" || "$source_ref" != "$installed_ref" ]]; then
      grep -Fxq "readonly UPDATE_SOURCE_SCHEMA=$UPDATE_SOURCE_SCHEMA" "$script_file" ||
        die 'Выбранная версия ещё не поддерживает переключение источника. Сначала перенесите поддержку в целевую ветку.'
    fi
    NAIVEPROXY_MANAGER_SELECTED_SOURCE="$source_ref" NAIVEPROXY_MANAGER_UPDATE_COMMIT="$requested" NAIVEPROXY_MANAGER_PINNED_RELEASE="$requested" bash "$script_file" --apply-manifest "$SETTINGS_FILE" "$USERS_FILE" --yes
  ) &
  local child=$!
  if wait "$child"; then write_update_status "$requested" succeeded complete; audit_cli update.stable succeeded || true; else rc=$?; write_update_status "$requested" failed error; audit_cli update.stable failed || true; fi
  rm -rf -- "$temp"
  return "$rc"
}
reset_panel_totp() {
  local candidate
  candidate=$(mktemp "${RUNTIME_DIR}/reset-totp.XXXXXX")
  cp -- "$PANEL_AUTH_FILE" "$candidate"
  chmod 0600 "$candidate"
  local previous
  previous=$(mktemp "${RUNTIME_DIR}/reset-totp-previous.XXXXXX")
  cp -- "$PANEL_AUTH_FILE" "$previous"
  "$PANEL_BIN" -auth-file "$candidate" -reset-totp
  install_file_atomically "$candidate" "$PANEL_AUTH_FILE" 0600 "$PANEL_USER" "$PANEL_GROUP"
  if ! systemctl restart "$PANEL_SERVICE_NAME" || ! systemctl is-active --quiet "$PANEL_SERVICE_NAME"; then
    install_file_atomically "$previous" "$PANEL_AUTH_FILE" 0600 "$PANEL_USER" "$PANEL_GROUP"
    systemctl restart "$PANEL_SERVICE_NAME" || true
    die 'Панель не запустилась. Прежняя конфигурация TOTP восстановлена.'
  fi
  success 'TOTP отключён. Войдите с логином и паролем.'
}

main() {
  local command=${1:-}
  case "$command" in
    --version)
      printf '%s %s\n' "$APP_NAME" "$APP_VERSION"
      ;;
    --help | -h)
      if [[ "$(basename -- "$0")" == naiveproxy-manager ]]; then cli_usage; else print_help; cli_usage; fi
      ;;
    users|panel|update|status|diagnose|cleanup|uninstall)
      shift
      cli_dispatch "$command" "$@"
      ;;
    --internal-update-stable)
      shift
      run_stable_update "$@"
      ;;
    --internal-render-bridge-unit)
      [[ $# == 2 ]] || die 'Укажите путь для временного systemd unit.'
      render_bridge_service_unit "$2"
      ;;
    --internal-validate-panel-user-change)
      [[ $# == 1 ]] || die 'Команда принимает только JSON из stdin.'
      validate_panel_user_change_request
      ;;
    --internal-panel-connection-change)
      [[ $# == 1 ]] || die 'Команда принимает только JSON из stdin.'
      panel_connection_change_command
      ;;
    --internal-panel-acl-change)
      [[ $# == 1 ]] || die 'Команда принимает только JSON из stdin.'
      panel_acl_change_command
      ;;
    --internal-panel-decoy-change)
      [[ $# == 1 ]] || die 'Команда принимает только JSON из stdin.'
      panel_decoy_change_command
      ;;
    --internal-panel-user-change)
      [[ $# == 1 ]] || die 'Команда принимает только JSON из stdin.'
      panel_user_change_command
      ;;
    --internal-render-config)
      [[ $# == 3 || $# == 4 ]] || die 'Нужны SETTINGS_JSON, USERS_TSV и необязательный PANEL_BASEPATH.'
      render_caddyfile "$2" "$3" "${4:-}"
      ;;
    --internal-render-clients)
      [[ $# == 4 ]] || die 'Нужны SETTINGS_JSON, USERS_TSV и OUTPUT_DIR.'
      stage_client_bundle "$2" "$3" "$4"
      ;;
    --internal-render-site)
      [[ $# == 3 ]] || die 'Нужны OUTPUT_DIR и TITLE.'
      render_static_site "$2" "$3"
      ;;
    --internal-validate-settings)
      [[ $# == 3 ]] || die 'Нужны SETTINGS_JSON и USERS_TSV.'
      load_settings "$2"
      load_users "$3"
      printf '%s\n' 'OK'
      ;;
    --status)
      require_root
      assert_runtime_paths
      acquire_lock
      ensure_runtime_dir
      show_installation_status
      ;;
    --diagnose)
      require_root
      assert_runtime_paths
      acquire_lock
      ensure_runtime_dir
      diagnose_installation --cli
      ;;
    --apply-quick)
      shift
      apply_quick_noninteractive "$@"
      ;;
    --apply-manifest)
      shift
      apply_manifest_noninteractive "$@"
      ;;
    --manage)
      shift
      management_main "$@"
      ;;
    '')
      if [[ "$(basename -- "$0")" == 'naiveproxy-manager' || "$(basename -- "$0")" == 'get-naiveproxy' ]]; then
        management_main
      else
        interactive_main
      fi
      ;;
    *)
      die "Неизвестная команда: ${command}. Используйте --help."
      ;;
  esac
}

if [[ "$SOURCE_ONLY" != '1' ]]; then
  trap 'handle_error $? $LINENO "$BASH_COMMAND"' ERR
  trap 'handle_signal' INT TERM
  trap 'cleanup_all' EXIT
  main "$@"
fi
