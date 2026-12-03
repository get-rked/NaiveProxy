#!/usr/bin/env bash
set -Eeuo pipefail
SOURCE_DIR="${1:?usage: build-caddy.sh SOURCE_DIR OUTPUT_PATH}"
OUTPUT_PATH="${2:?usage: build-caddy.sh SOURCE_DIR OUTPUT_PATH}"
CADDY_VERSION="${NAIVEPROXY_CADDY_VERSION   :-v2.11.4}"
XCADDY_VERSION="${NAIVEPROXY_XCADDY_VERSION   :-v0.4.5}"
CACHE_ROOT="${NAIVEPROXY_CADDY_CACHE_DIR:-/var/cache/naiveproxy/caddy}"
GO_BIN="${NAIVEPROXY_GO_BIN:-go}"
[[ -d "$SOURCE_DIR/third_party/forwardproxy" ]] || { echo "[ОШИБКА] Не найден локальный forwardproxy" >&2; exit 2; }
[[ -f "$SOURCE_DIR/go.mod" && -f "$SOURCE_DIR/go.sum" ]] || { echo "[ОШИБКА] Не найдены Go module manifests" >&2; exit 2; }
mkdir -p "$CACHE_ROOT" "$(dirname "$OUTPUT_PATH")"
chmod 0755 "$CACHE_ROOT"
arch="$("$GO_BIN" env GOARCH)"
go_version="$("$GO_BIN" version)"
fingerprint="$(
  {
    printf 'caddy=%s\nxcaddy=%s\narch=%s\ngo=%s\n' "$CADDY_VERSION" "$XCADDY_VERSION" "$arch" "$go_version"
    cd "$SOURCE_DIR"
    sha256sum go.mod go.sum
    find third_party/forwardproxy -type f -print0 | sort -z | xargs -0 -r sha256sum
  } | sha256sum | awk '{print $1}'
)"
cache_dir="$CACHE_ROOT/$fingerprint"
cached_binary="$cache_dir/caddy"
exec 9>"$CACHE_ROOT/$fingerprint.lock"
flock 9
if [[ -s "$cached_binary" ]]; then
  echo "[NaiveProxy] Найдена готовая сборка Caddy (cache $fingerprint)"
  install -m 0755 "$cached_binary" "$OUTPUT_PATH"
  exit 0
fi
echo "[NaiveProxy] Готовой сборки для этой версии модулей нет — собираю Caddy"
echo "[NaiveProxy] Версии: Caddy $CADDY_VERSION, xcaddy $XCADDY_VERSION, Go $go_version, $arch"
tmp_dir="$(mktemp -d "$CACHE_ROOT/.build.XXXXXX")"
trap 'rm -rf "$tmp_dir"' EXIT
cd "$SOURCE_DIR"
echo "[NaiveProxy] Этап 1/3: загрузка Caddy и модулей расширений"
"$GO_BIN" run "github.com/caddyserver/xcaddy/cmd/xcaddy@$XCADDY_VERSION" build "$CADDY_VERSION" --with github.com/caddyserver/forwardproxy=./third_party/forwardproxy --output "$tmp_dir/caddy"
[[ -s "$tmp_dir/caddy" ]] || { echo "[ОШИБКА] xcaddy не создал бинарник" >&2; exit 1; }
echo "[NaiveProxy] Этап 2/3: проверка собранного бинарника"
"$tmp_dir/caddy" version
echo "[NaiveProxy] Этап 3/3: сохранение сборки в кеш"
mkdir -p "$cache_dir"
install -m 0755 "$tmp_dir/caddy" "$cache_dir/caddy.tmp"
mv -f "$cache_dir/caddy.tmp" "$cached_binary"
install -m 0755 "$cached_binary" "$OUTPUT_PATH"
echo "[NaiveProxy] Сборка Caddy завершена и сохранена в кеш"
