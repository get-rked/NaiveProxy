#!/usr/bin/env bash
set -Eeuo pipefail

ROOT="${NAIVEPROXY_TRANSACTION_ROOT:-/}"
SYSTEMCTL_BIN="${NAIVEPROXY_SYSTEMCTL_BIN:-systemctl}"
ACTION="${1:-}"
SNAPSHOT="${2:-}"
SERVICES=(naiveproxy-caddy.service naiveproxy-manager.service fail2ban.service)
PATHS=(
  opt/naiveproxy/bin
  opt/naiveproxy/web
  opt/naiveproxy/data
  etc/naiveproxy
  etc/systemd/system/naiveproxy-caddy.service
  etc/systemd/system/naiveproxy-manager.service
  etc/fail2ban/filter.d/naiveproxy-auth.conf
  etc/fail2ban/filter.d/naiveproxy-admin.conf
  etc/fail2ban/jail.d/naiveproxy.local
  usr/local/bin/caddy
)

die(){ printf '[transaction] %s\n' "$*" >&2; exit 1; }
root_path(){ printf '%s/%s' "${ROOT%/}" "$1"; }
[[ -n "$SNAPSHOT" ]] || die "snapshot path is required"
[[ "$SNAPSHOT" = /* ]] || die "snapshot path must be absolute"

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
  if (("${#present[@]}" > 0)); then
    tar -C "$ROOT" -cpf "$SNAPSHOT/files.tar" --numeric-owner \
      --exclude='opt/naiveproxy/data/traffic' \
      --exclude='opt/naiveproxy/data/backups' "${present[@]}"
  else
    tar -cf "$SNAPSHOT/files.tar" --files-from /dev/null
  fi
  chmod 0600 "$SNAPSHOT"/*
  for service in naiveproxy-manager.service naiveproxy-caddy.service; do
    "$SYSTEMCTL_BIN" stop "$service" 2>/dev/null || true
  done
  ;;
commit)
  [[ -f "$SNAPSHOT/files.tar" && -f "$SNAPSHOT/services" ]] || die "incomplete snapshot"
  rm -rf -- "$SNAPSHOT"
  ;;
rollback)
  [[ -f "$SNAPSHOT/files.tar" && -f "$SNAPSHOT/present" && -f "$SNAPSHOT/absent" ]] || die "incomplete snapshot"
  for service in naiveproxy-manager.service naiveproxy-caddy.service; do
    "$SYSTEMCTL_BIN" stop "$service" 2>/dev/null || true
  done
  while IFS= read -r path; do
    case "$path" in
      opt/naiveproxy/data)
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
  "$SYSTEMCTL_BIN" daemon-reload || true
  while read -r service active enabled; do
    [[ -n "$service" ]] || continue
    if [[ "$enabled" == enabled ]]; then
      "$SYSTEMCTL_BIN" enable "$service" >/dev/null 2>&1 || true
    else
      "$SYSTEMCTL_BIN" disable "$service" >/dev/null 2>&1 || true
    fi
    if [[ "$active" == active ]]; then
      "$SYSTEMCTL_BIN" start "$service" || die "could not restore active service $service"
    else
      "$SYSTEMCTL_BIN" stop "$service" 2>/dev/null || true
    fi
  done < "$SNAPSHOT/services"
  rm -rf -- "$SNAPSHOT"
  ;;
*)
  die "usage: $0 begin|commit|rollback ABSOLUTE_SNAPSHOT_DIR"
  ;;
esac
