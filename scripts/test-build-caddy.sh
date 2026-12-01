#!/usr/bin/env bash
set -Eeuo pipefail
ROOT="$(mktemp -d)"
trap 'rm -rf "$ROOT"' EXIT
mkdir -p "$ROOT/source/third_party/forwardproxy" "$ROOT/bin" "$ROOT/cache"
printf 'module example.test/naiveproxy\n' > "$ROOT/source/go.mod"
printf 'sum example.test/module v1.0.0 h1:abc=\n' > "$ROOT/source/go.sum"
printf 'package forwardproxy\n' > "$ROOT/source/third_party/forwardproxy/plugin.go"
cat > "$ROOT/bin/go" <<'SH'
#!/usr/bin/env bash
set -Eeuo pipefail
if [[ "$1" == "version" ]]; then echo 'go version go1.26.11 linux/amd64'; exit 0; fi
if [[ "$1" == "env" ]]; then echo amd64; exit 0; fi
if [[ "$1" == "run" ]]; then
  out=''
  while (($#)); do
    if [[ "$1" == '--output' ]]; then shift; out="$1"; fi
    shift
  done
  [[ -n "$out" ]]
  printf '#!/usr/bin/env bash\necho "v2.11.9 test-build"\n' > "$out"
  chmod +x "$out"
  exit 0
fi
exit 91
SH
chmod +x "$ROOT/bin/go"
export NAIVEPROXY_CADDY_CACHE_DIR="$ROOT/cache" NAIVEPROXY_GO_BIN="$ROOT/bin/go"
bash "$(dirname "$0")/build-caddy.sh" "$ROOT/source" "$ROOT/output/caddy" > "$ROOT/first.log"
grep -q 'Сборка Caddy завершена' "$ROOT/first.log"
[[ -x "$ROOT/output/caddy" ]]
rm "$ROOT/output/caddy"
bash "$(dirname "$0")/build-caddy.sh" "$ROOT/source" "$ROOT/output/caddy" > "$ROOT/second.log"
grep -q 'Найдена готовая сборка Caddy' "$ROOT/second.log"
if grep -q 'Готовой сборки.*нет' "$ROOT/second.log"; then exit 1; fi
[[ -x "$ROOT/output/caddy" ]]
printf '\n// changed source\n' >> "$ROOT/source/third_party/forwardproxy/plugin.go"
bash "$(dirname "$0")/build-caddy.sh" "$ROOT/source" "$ROOT/output/caddy" > "$ROOT/third.log"
grep -q 'Готовой сборки.*нет' "$ROOT/third.log"
printf 'Caddy build cache tests: OK\n'
