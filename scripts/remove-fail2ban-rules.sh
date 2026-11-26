#!/usr/bin/env bash
set -Eeuo pipefail
ROOT="${NAIVEPROXY_FAIL2BAN_ROOT:-/}"
SYSTEMCTL_BIN="${NAIVEPROXY_SYSTEMCTL_BIN:-systemctl}"
[[ "$ROOT" == /* ]] || { echo "Fail2ban root must be absolute" >&2; exit 2; }
remove_rule() { local relative="$1"; local path="$ROOT/${relative#/}"; rm -f -- "$path"; }
# Remove only NaiveProxy-owned rules; preserve all other Fail2ban files and package.
remove_rule /etc/fail2ban/filter.d/naiveproxy-auth.conf
remove_rule /etc/fail2ban/filter.d/naiveproxy-admin.conf
remove_rule /etc/fail2ban/jail.d/naiveproxy.local
if "$SYSTEMCTL_BIN" is-active --quiet fail2ban.service 2>/dev/null; then
  "$SYSTEMCTL_BIN" restart fail2ban.service
fi
