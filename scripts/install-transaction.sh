#!/usr/bin/env bash
set -Eeuo pipefail

ROOT="${NAIVEPROXY_TRANSACTION_ROOT:-/}"
SYSTEMCTL_BIN="${NAIVEPROXY_SYSTEMCTL_BIN:-systemctl}"
ACTION="${1:-}"
SNAPSHOT="${2:-}"
SERVICES=(naiveproxy-caddy.service naiveproxy-manager.service naiveproxy-panel.service naiveproxy-manager-bridge.service fail2ban.service)
PATHS=(
  opt/NaiveProxy/bin
  opt/NaiveProxy/web
  opt/NaiveProxy/data
  opt/NaiveProxy/config
  opt/NaiveProxy/panel-data
  opt/NaiveProxy/www
  opt/NaiveProxy/clients
  opt/NaiveProxy/logs
  etc/systemd/system/naiveproxy-caddy.service
  etc/systemd/system/naiveproxy-manager.service
  etc/systemd/system/naiveproxy-panel.service
  etc/systemd/system/naiveproxy-manager-bridge.service
  etc/fail2ban/filter.d/naiveproxy-auth.conf
  etc/fail2ban/filter.d/naiveproxy-admin.conf
  etc/fail2ban/jail.d/naiveproxy.local
  usr/local/bin/caddy
  usr/local/bin/get-naiveproxy
)

die(){ printf '[transaction] %s\n' "$*" >&2; exit 1; }
root_path(){ printf '%s/%s' "${ROOT%/}" "$1"; }
[[ -n "$SNAPSHOT" ]] || die "snapshot path is required"
[[ "$SNAPSHOT" = /* ]] || die "snapshot path must be absolute"

restore_service_states() {
  local service active enabled
  "$SYSTEMCTL_BIN" daemon-reload || true
  while read -r service active enabled; do
    [[ -n "$service" ]] || continue
    if [[ "$enabled" == enabled ]]; then
      "$SYSTEMCTL_BIN" enable "$service" >/dev/null 2>&1 || true
    else
      "$SYSTEMCTL_BIN" disable "$service" >/dev/null 2>&1 || true
    fi
    if [[ "$active" == active ]]; then
      if [[ "$service" == fail2ban.service ]]; then
        "$SYSTEMCTL_BIN" restart "$service" || die "could not restore active service $service"
      else
        "$SYSTEMCTL_BIN" start "$service" || die "could not restore active service $service"
      fi
    else
      "$SYSTEMCTL_BIN" stop "$service" 2>/dev/null || true
    fi
  done < "$SNAPSHOT/services"
}

case "$ACTION" in
begin)
  [[ -d "$SNAPSHOT" ]] || die "snapshot directory must exist"
  chmod 0700 "$SNAPSHOT"
  : > "$SNAPSHOT/present"
  : > "$SNAPSHOT/absent"
  present=()
  for path in "${PATHS[@]}"; do
    if [[ -e "$(root_path "$path")" || -L "$(root_path "$path")" ]]; then
      printf '%s\n' "$path" >> "$SNAPSHOT/present"
      present+=("$path")
    else
      printf '%s\n' "$path" >> "$SNAPSHOT/absent"
    fi
  done
  for service in "${SERVICES[@]}"; do
    active=inactive
    enabled=disabled
    "$SYSTEMCTL_BIN" is-active --quiet "$service" && active=active || true
    "$SYSTEMCTL_BIN" is-enabled --quiet "$service" && enabled=enabled || true
    printf '%s %s %s\n' "$service" "$active" "$enabled" >> "$SNAPSHOT/services"
  done

  # Stop writers before archiving SQLite so committed WAL pages are checkpointed
  # and the database, key, WAL and SHM files are captured as one consistent set.
  for service in naiveproxy-manager.service naiveproxy-caddy.service naiveproxy-panel.service naiveproxy-manager-bridge.service; do
    if grep -E "^$service active " "$SNAPSHOT/services" >/dev/null; then
      if ! "$SYSTEMCTL_BIN" stop "$service"; then
        restore_service_states
        die "could not stop $service before snapshot"
      fi
      if "$SYSTEMCTL_BIN" is-active --quiet "$service"; then
        restore_service_states
        die "$service remained active; refusing an inconsistent snapshot"
      fi
    fi
  done

  if (( "${#present[@]}" > 0 )); then
    if tar -C "$ROOT" -cpf "$SNAPSHOT/files.tar" --numeric-owner \
      --exclude='opt/NaiveProxy/data/traffic' \
      --exclude='opt/NaiveProxy/data/backups' "${present[@]}"; then
      :
    else
      restore_service_states
      die "could not create consistent installation snapshot"
    fi
  else
    tar -cf "$SNAPSHOT/files.tar" --files-from /dev/null || {
      restore_service_states
      die "could not create empty installation snapshot"
    }
  fi
  chmod 0600 "$SNAPSHOT"/*
  ;;
commit)
  [[ -f "$SNAPSHOT/files.tar" && -f "$SNAPSHOT/services" ]] || die "incomplete snapshot"
  rm -rf -- "$SNAPSHOT"
  ;;
rollback)
  [[ -f "$SNAPSHOT/files.tar" && -f "$SNAPSHOT/present" && -f "$SNAPSHOT/absent" && -f "$SNAPSHOT/services" ]] || die "incomplete snapshot"
  for service in naiveproxy-manager.service naiveproxy-caddy.service; do
    "$SYSTEMCTL_BIN" stop "$service" 2>/dev/null || true
  done
  while IFS= read -r path; do
    case "$path" in
      opt/NaiveProxy/data)
        if grep -Fxq "$path" "$SNAPSHOT/present"; then
          data="$(root_path "$path")"
          if [[ -d "$data" && ! -L "$data" ]]; then
            find "$data" -mindepth 1 -maxdepth 1 ! -name traffic ! -name backups -exec rm -rf -- {} +
          else
            rm -rf -- "$data"
          fi
        else
          rm -rf -- "$(root_path "$path")"
        fi
        ;;
      *) rm -rf -- "$(root_path "$path")" ;;
    esac
  done < <(cat "$SNAPSHOT/present" "$SNAPSHOT/absent")
  tar -C "$ROOT" -xpf "$SNAPSHOT/files.tar" --numeric-owner
  restore_service_states
  rm -rf -- "$SNAPSHOT"
  ;;
*)
  die "usage: $0 begin|commit|rollback ABSOLUTE_SNAPSHOT_DIR"
  ;;
esac
