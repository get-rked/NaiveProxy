#!/usr/bin/env bash
set -Eeuo pipefail
ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd -P)"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

cat >"$TMP/getent-ok" <<'MOCK'
#!/usr/bin/env bash
case "$1:$2" in
  ahostsv4:proxy.example.com|ahostsv4:gate.example.com) printf '192.0.2.10 STREAM host\n' ;;
  ahostsv6:proxy.example.com|ahostsv6:gate.example.com) printf '2001:db8::10 STREAM host\n' ;;
  *) exit 2 ;;
esac
MOCK
chmod 0700 "$TMP/getent-ok"
NAIVEPROXY_GETENT_BIN="$TMP/getent-ok" bash "$ROOT/scripts/domain-precheck.sh" proxy.example.com gate.example.com '192.0.2.10,2001:db8::10' >"$TMP/ok.log"
grep -q 'proxy.example.com A 192.0.2.10' "$TMP/ok.log"
grep -q 'proxy.example.com AAAA 2001:db8::10' "$TMP/ok.log"
grep -q 'gate.example.com A 192.0.2.10' "$TMP/ok.log"
grep -q 'gate.example.com AAAA 2001:db8::10' "$TMP/ok.log"

cat >"$TMP/getent-mismatch" <<'MOCK'
#!/usr/bin/env bash
case "$1" in
  ahostsv4) printf '192.0.2.10 STREAM host\n' ;;
  ahostsv6) printf '2606:4700:4700::1111 STREAM host\n' ;;
  *) exit 2 ;;
esac
MOCK
chmod 0700 "$TMP/getent-mismatch"
if NAIVEPROXY_GETENT_BIN="$TMP/getent-mismatch" bash "$ROOT/scripts/domain-precheck.sh" proxy.example.com gate.example.com '192.0.2.10' >"$TMP/mismatch.log" 2>&1; then
  echo "Unexpected AAAA record was accepted" >&2
  exit 1
fi
grep -q 'Cloudflare' "$TMP/mismatch.log"

cat >"$TMP/getent-mapped" <<'MOCK'
#!/usr/bin/env bash
case "$1" in
  ahostsv4) printf '2.27.8.71 STREAM host\\n' ;;
  ahostsv6) printf '::ffff:2.27.8.71 STREAM host\\n' ;;
  *) exit 2 ;;
esac
MOCK
chmod 0700 "$TMP/getent-mapped"
NAIVEPROXY_GETENT_BIN="$TMP/getent-mapped" bash "$ROOT/scripts/domain-precheck.sh" proxy.example.com gate.example.com '2.27.8.71' >"$TMP/mapped.log"
grep -q 'proxy.example.com A (IPv4-mapped AAAA) 2.27.8.71' "$TMP/mapped.log"

cat >"$TMP/getent-empty" <<'MOCK'
#!/usr/bin/env bash
exit 2
MOCK
chmod 0700 "$TMP/getent-empty"
if NAIVEPROXY_GETENT_BIN="$TMP/getent-empty" bash "$ROOT/scripts/domain-precheck.sh" proxy.example.com gate.example.com '192.0.2.10' >/dev/null 2>&1; then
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

cat >"$TMP/curl-mock" <<'MOCK'
#!/usr/bin/env bash
family=""
for arg in "$@"; do
  case "$arg" in -4) family=4 ;; -6) family=6 ;; esac
done
case "$family" in
  4) printf '2.27.8.71\\n' ;;
  6) printf '2001:db8::71\\n' ;;
  *) exit 2 ;;
esac
MOCK
chmod 0700 "$TMP/curl-mock"
detected="$(NAIVEPROXY_CURL_BIN="$TMP/curl-mock" bash "$ROOT/scripts/detect-server-ips.sh")"
[[ "$detected" == "2.27.8.71,2001:db8::71" ]]

cat >"$TMP/curl-v4-only" <<'MOCK'
#!/usr/bin/env bash
for arg in "$@"; do
  case "$arg" in -4) printf '192.0.2.44\\n'; exit 0 ;; -6) exit 7 ;; esac
done
exit 2
MOCK
chmod 0700 "$TMP/curl-v4-only"
detected="$(NAIVEPROXY_CURL_BIN="$TMP/curl-v4-only" bash "$ROOT/scripts/detect-server-ips.sh")"
[[ "$detected" == "192.0.2.44" ]]

echo "domain-precheck tests passed"
