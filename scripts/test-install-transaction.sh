#!/usr/bin/env bash
set -Eeuo pipefail
on_error() {
  local status=$?
  printf 'install transaction test failed: command=%s caller=%s (status %s)\\n' "$BASH_COMMAND" "$(caller)" "$status" >&2
  exit "$status"
}
trap on_error ERR
SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd -P)"
TX="$SCRIPT_DIR/install-transaction.sh"
ROOT="$(mktemp -d)"
SNAP="$(mktemp -d)"
BIN="$ROOT/bin"
mkdir -p "$BIN" "$ROOT/opt/naiveproxy/bin" "$ROOT/opt/naiveproxy/web" "$ROOT/opt/naiveproxy/data/traffic" "$ROOT/opt/naiveproxy/data/sites" "$ROOT/etc/naiveproxy" "$ROOT/etc/systemd/system" "$ROOT/usr/local/bin"
cat > "$BIN/systemctl" <<'SH'
#!/usr/bin/env bash
set -eu
state="${NAIVEPROXY_TEST_SERVICE_STATE:?}"
cmd="$1"; shift
case "$cmd" in
 is-active)
  [[ "${1:-}" == --quiet ]] && shift
  [[ "$(cat "$state/$1.active" 2>/dev/null || echo inactive)" == active ]]
  ;;
 is-enabled)
  [[ "${1:-}" == --quiet ]] && shift
  [[ "$(cat "$state/$1.enabled" 2>/dev/null || echo disabled)" == enabled ]]
  ;;
 stop) echo inactive > "$state/$1.active" ;;
 start) echo active > "$state/$1.active" ;;
 enable) echo enabled > "$state/$1.enabled" ;;
 disable) echo disabled > "$state/$1.enabled" ;;
 restart) echo active > "$state/$1.active" ;;
 daemon-reload) : ;;
 *) exit 2 ;;
esac
SH
chmod +x "$BIN/systemctl"
STATE="$ROOT/state"; mkdir -p "$STATE"
export NAIVEPROXY_TRANSACTION_ROOT="$ROOT" NAIVEPROXY_SYSTEMCTL_BIN="$BIN/systemctl" NAIVEPROXY_TEST_SERVICE_STATE="$STATE"
printf old-binary > "$ROOT/opt/naiveproxy/bin/npmgr"
printf old-ui > "$ROOT/opt/naiveproxy/web/index.html"
printf old-db > "$ROOT/opt/naiveproxy/data/manager.db"
printf old-wal > "$ROOT/opt/naiveproxy/data/manager.db-wal"
printf old-shm > "$ROOT/opt/naiveproxy/data/manager.db-shm"
printf preserve-traffic > "$ROOT/opt/naiveproxy/data/traffic/events.jsonl"
printf old-env > "$ROOT/etc/naiveproxy/manager.env"
printf old-backup-key > "$ROOT/etc/naiveproxy/backup.key"
printf old-unit > "$ROOT/etc/systemd/system/naiveproxy-manager.service"
for service in naiveproxy-caddy.service naiveproxy-manager.service fail2ban.service; do
 echo active > "$STATE/$service.active"
 echo enabled > "$STATE/$service.enabled"
done
bash "$TX" begin "$SNAP"
[[ "$(cat "$STATE/naiveproxy-manager.service.active")" == inactive ]]
printf new-binary > "$ROOT/opt/naiveproxy/bin/npmgr"
printf new-ui > "$ROOT/opt/naiveproxy/web/index.html"
printf new-db > "$ROOT/opt/naiveproxy/data/manager.db"
printf new-env > "$ROOT/etc/naiveproxy/manager.env"
printf new-backup-key > "$ROOT/etc/naiveproxy/backup.key"
printf new-unit > "$ROOT/etc/systemd/system/naiveproxy-manager.service"
printf new-caddy > "$ROOT/usr/local/bin/caddy"
echo active > "$STATE/naiveproxy-caddy.service.active"
echo active > "$STATE/naiveproxy-manager.service.active"
bash "$TX" rollback "$SNAP"
[[ "$(cat "$ROOT/opt/naiveproxy/bin/npmgr")" == old-binary ]]
[[ "$(cat "$ROOT/opt/naiveproxy/web/index.html")" == old-ui ]]
[[ "$(cat "$ROOT/opt/naiveproxy/data/manager.db")" == old-db ]]
[[ "$(cat "$ROOT/opt/naiveproxy/data/manager.db-wal")" == old-wal ]]
[[ "$(cat "$ROOT/opt/naiveproxy/data/manager.db-shm")" == old-shm ]]
[[ "$(cat "$ROOT/opt/naiveproxy/data/traffic/events.jsonl")" == preserve-traffic ]]
[[ "$(cat "$ROOT/etc/naiveproxy/manager.env")" == old-env ]]
[[ "$(cat "$ROOT/etc/naiveproxy/backup.key")" == old-backup-key ]]
[[ "$(cat "$ROOT/etc/systemd/system/naiveproxy-manager.service")" == old-unit ]]
[[ ! -e "$ROOT/usr/local/bin/caddy" ]]
for service in naiveproxy-caddy.service naiveproxy-manager.service fail2ban.service; do
 [[ "$(cat "$STATE/$service.active")" == active ]]
 [[ "$(cat "$STATE/$service.enabled")" == enabled ]]
done
# First-install rollback removes newly-created application files and restores disabled services.
rm -rf "$SNAP"; mkdir "$SNAP"
rm -rf "$ROOT/opt/naiveproxy" "$ROOT/etc/naiveproxy" "$ROOT/etc/systemd/system/naiveproxy-manager.service"
for service in naiveproxy-caddy.service naiveproxy-manager.service fail2ban.service; do
 echo inactive > "$STATE/$service.active"; echo disabled > "$STATE/$service.enabled"
done
bash "$TX" begin "$SNAP"
mkdir -p "$ROOT/opt/naiveproxy/bin" "$ROOT/opt/naiveproxy/data"
printf new > "$ROOT/opt/naiveproxy/bin/npmgr"
bash "$TX" rollback "$SNAP"
[[ ! -e "$ROOT/opt/naiveproxy/bin" ]]
[[ ! -e "$ROOT/etc/naiveproxy" ]]
for service in naiveproxy-caddy.service naiveproxy-manager.service fail2ban.service; do
 [[ "$(cat "$STATE/$service.active")" == inactive ]]
 [[ "$(cat "$STATE/$service.enabled")" == disabled ]]
done
rm -rf "$ROOT" "$SNAP"
printf 'install transaction tests: OK\n'
