#!/usr/bin/env bash
set -Eeuo pipefail
ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd -P)"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

cat >"$TMP/getent-ok" <<'MOCK'
#!/usr/bin/env bash
case "$1:$2" in
  ahostsv4:proxy.example.com|ahostsv4:gate.example.com|ahostsv4:panel.example.com) printf '192.0.2.10 STREAM host\n' ;;
  ahostsv6:proxy.example.com|ahostsv6:gate.example.com|ahostsv6:panel.example.com) printf '2001:db8::10 STREAM host\n' ;;
  *) exit 2 ;;
esac
MOCK
chmod 0700 "$TMP/getent-ok"
NAIVEPROXY_GETENT_BIN="$TMP/getent-ok" bash "$ROOT/scripts/domain-precheck.sh" proxy.example.com gate.example.com panel.example.com '192.0.2.10,2001:db8::10' >"$TMP/ok.log"
grep -q 'proxy.example.com A 192.0.2.10' "$TMP/ok.log"
grep -q 'proxy.example.com AAAA 2001:db8::10' "$TMP/ok.log"
grep -q 'gate.example.com A 192.0.2.10' "$TMP/ok.log"
grep -q 'gate.example.com AAAA 2001:db8::10' "$TMP/ok.log"
grep -q 'panel.example.com A 192.0.2.10' "$TMP/ok.log"
grep -q 'panel.example.com AAAA 2001:db8::10' "$TMP/ok.log"

cat >"$TMP/getent-mismatch" <<'MOCK'
#!/usr/bin/env bash
case "$1" in
  ahostsv4) printf '192.0.2.10 STREAM host\n' ;;
  ahostsv6) printf '2606:4700:4700::1111 STREAM host\n' ;;
  *) exit 2 ;;
esac
MOCK
chmod 0700 "$TMP/getent-mismatch"
if NAIVEPROXY_GETENT_BIN="$TMP/getent-mismatch" bash "$ROOT/scripts/domain-precheck.sh" proxy.example.com gate.example.com panel.example.com '192.0.2.10' >"$TMP/mismatch.log" 2>&1; then
  echo "Unexpected AAAA record was accepted" >&2
  exit 1
fi
grep -q 'Cloudflare' "$TMP/mismatch.log"

cat >"$TMP/getent-empty" <<'MOCK'
#!/usr/bin/env bash
exit 2
MOCK
chmod 0700 "$TMP/getent-empty"
if NAIVEPROXY_GETENT_BIN="$TMP/getent-empty" bash "$ROOT/scripts/domain-precheck.sh" proxy.example.com gate.example.com panel.example.com '192.0.2.10' >/dev/null 2>&1; then
  echo "Empty DNS response was unexpectedly accepted" >&2
  exit 1
fi

if NAIVEPROXY_GETENT_BIN="$TMP/getent-ok" bash "$ROOT/scripts/domain-precheck.sh" proxy.example.com proxy.example.com '192.0.2.10' >/dev/null 2>&1; then
  echo "Identical domain and probe domain were unexpectedly accepted" >&2
  exit 1
fi

if NAIVEPROXY_GETENT_BIN="$TMP/getent-ok" bash "$ROOT/scripts/domain-precheck.sh" proxy.example.com gate.example.com '999.1.1.1' >/dev/null 2>&1; then
  echo "Invalid IPv4 address was unexpectedly accepted" >&2
  exit 1
fi

echo "domain-precheck tests passed"
