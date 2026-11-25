#!/usr/bin/env bash
set -Eeuo pipefail
ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd -P)"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT
cat >"$TMP/getent-ok" <<'MOCK'
#!/usr/bin/env bash
[[ "$1" == ahosts ]] || exit 2
case "$2" in
  proxy.example.com|gate.example.com)
    printf '192.0.2.10 STREAM host\n2001:db8::10 STREAM host\n'
    ;;
  *)
    exit 2
    ;;
esac
MOCK
chmod +x "$TMP/getent-ok"
NAIVEPROXY_GETENT_BIN="$TMP/getent-ok" bash "$ROOT/scripts/domain-precheck.sh" proxy.example.com gate.example.com '192.0.2.10,2001:db8::10' >/dev/null

cat >"$TMP/getent-mismatch" <<'MOCK'
#!/usr/bin/env bash
printf '198.51.100.20 STREAM host\n'
MOCK
chmod +x "$TMP/getent-mismatch"
if NAIVEPROXY_GETENT_BIN="$TMP/getent-mismatch" bash "$ROOT/scripts/domain-precheck.sh" proxy.example.com gate.example.com '192.0.2.10' >/dev/null 2>&1; then
  echo "DNS mismatch was unexpectedly accepted" >&2
  exit 1
fi
echo "domain-precheck tests passed"
