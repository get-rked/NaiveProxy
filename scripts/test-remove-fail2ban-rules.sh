#!/usr/bin/env bash
set -Eeuo pipefail
SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd -P)"
ROOT="$(mktemp -d)"
trap 'rm -rf "$ROOT"' EXIT
mkdir -p "$ROOT/etc/fail2ban/filter.d" "$ROOT/etc/fail2ban/jail.d" "$ROOT/etc/fail2ban/action.d" "$ROOT/bin"
for file in naiveproxy-auth.conf naiveproxy-admin.conf unrelated-filter.conf; do printf 'test\n' > "$ROOT/etc/fail2ban/filter.d/$file"; done
printf 'naiveproxy jail\n' > "$ROOT/etc/fail2ban/jail.d/naiveproxy.local"
printf 'other jail\n' > "$ROOT/etc/fail2ban/jail.d/sshd.local"
printf 'custom action\n' > "$ROOT/etc/fail2ban/action.d/custom.local"
cat > "$ROOT/bin/systemctl" <<'SH'
#!/usr/bin/env bash
set -Eeuo pipefail
printf '%s\n' "$*" >> "$NAIVEPROXY_TEST_SYSTEMCTL_LOG"
case "$*" in
  'is-active --quiet fail2ban.service') [[ "${NAIVEPROXY_TEST_FAIL2BAN_ACTIVE:-0}" == 1 ]] ;;
  'restart fail2ban.service') exit 0 ;;
  *) exit 90 ;;
esac
SH
chmod +x "$ROOT/bin/systemctl"
export NAIVEPROXY_FAIL2BAN_ROOT="$ROOT" NAIVEPROXY_SYSTEMCTL_BIN="$ROOT/bin/systemctl"
export NAIVEPROXY_TEST_SYSTEMCTL_LOG="$ROOT/systemctl.log"
NAIVEPROXY_TEST_FAIL2BAN_ACTIVE=1 bash "$SCRIPT_DIR/remove-fail2ban-rules.sh"
[[ ! -e "$ROOT/etc/fail2ban/filter.d/naiveproxy-auth.conf" ]]
[[ ! -e "$ROOT/etc/fail2ban/filter.d/naiveproxy-admin.conf" ]]
[[ ! -e "$ROOT/etc/fail2ban/jail.d/naiveproxy.local" ]]
[[ -f "$ROOT/etc/fail2ban/filter.d/unrelated-filter.conf" ]]
[[ -f "$ROOT/etc/fail2ban/jail.d/sshd.local" ]]
[[ -f "$ROOT/etc/fail2ban/action.d/custom.local" ]]
grep -qx 'restart fail2ban.service' "$NAIVEPROXY_TEST_SYSTEMCTL_LOG"
: > "$NAIVEPROXY_TEST_SYSTEMCTL_LOG"
printf 'naiveproxy jail\n' > "$ROOT/etc/fail2ban/jail.d/naiveproxy.local"
NAIVEPROXY_TEST_FAIL2BAN_ACTIVE=0 bash "$SCRIPT_DIR/remove-fail2ban-rules.sh"
if grep -q '^restart ' "$NAIVEPROXY_TEST_SYSTEMCTL_LOG"; then exit 1; fi
[[ ! -e "$ROOT/etc/fail2ban/jail.d/naiveproxy.local" ]]
echo 'Fail2ban rule removal tests: OK'
