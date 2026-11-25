#!/usr/bin/env bash
set -Eeuo pipefail
ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd -P)"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT
cat >"$TMP/fake-curl" <<'FAKE'
#!/usr/bin/env bash
url=""
for arg in "$@"; do
  if [[ "$arg" == https://* ]]; then url="$arg"; fi
done
host="${url#https://}"
host="${host%%/*}"
if [[ ",${FAKE_CURL_FAIL_HOSTS:-}," == *",${host},"* ]]; then
  printf '000'
else
  printf '204'
fi
FAKE
chmod 0700 "$TMP/fake-curl"

all_output="$(CURL_BIN="$TMP/fake-curl" bash "$ROOT/scripts/telegram-precheck.sh")"
grep -q 'доступно 4 из 4' <<<"$all_output"
grep -q 'telegram.org' <<<"$all_output"
grep -q 'api.telegram.org' <<<"$all_output"
grep -q 'web.telegram.org' <<<"$all_output"
grep -q 't.me' <<<"$all_output"

partial_output="$(FAKE_CURL_FAIL_HOSTS='t.me,web.telegram.org' CURL_BIN="$TMP/fake-curl" bash "$ROOT/scripts/telegram-precheck.sh")"
grep -q 'доступно 2 из 4' <<<"$partial_output"
grep -q 'Доступность Telegram частичная' <<<"$partial_output"

blocked_output="$(FAKE_CURL_FAIL_HOSTS='telegram.org,api.telegram.org,web.telegram.org,t.me' CURL_BIN="$TMP/fake-curl" bash "$ROOT/scripts/telegram-precheck.sh")"
grep -q 'доступно 0 из 4' <<<"$blocked_output"
grep -q 'установка будет продолжена' <<<"$blocked_output"
printf 'Telegram precheck tests: OK\n'
