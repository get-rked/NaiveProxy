#!/usr/bin/env bash
# Run on a clean native Linux builder, in a disposable checkout.
set -euo pipefail
umask 077
root=$(git rev-parse --show-toplevel)
cd "$root"
[[ -z $(git status --porcelain) ]] || { echo "Clean checkout required" >&2; exit 1; }
rev=$(git rev-parse HEAD)
arch=$(uname -m)
case "$arch" in x86_64|aarch64) ;; *) exit 2 ;; esac
dest=${1:?output directory required}
mkdir -p "$dest"
out=$(realpath "$dest")/$rev-$arch
mkdir "$out"
export CRONET_TEST_LIBRARY="$out/caddy-candidate.cronet.so"
(cd frontend && npm install --no-audit --no-fund && npm test && npm run build)
(cd panel && go mod tidy && go test -race ./... &&
 CGO_ENABLED=0 go build -trimpath -ldflags '-s -w' -o "$out/naiveproxy-panel" . &&
 CGO_ENABLED=0 go build -trimpath -ldflags '-s -w' -o "$out/naiveproxy-manager-bridge" ./cmd/manager-bridge)
(cd vendor/forwardproxy && bash prepare-cronet.sh "$CRONET_TEST_LIBRARY" && go mod tidy && go test -race -tags=with_purego ./...)
export XCADDY_GO_BUILD_FLAGS="-ldflags '-w -s' -trimpath -tags=nobadger,nomysql,nopgx,with_purego"
version=$(sed -n "s/^readonly CADDY_CORE_VERSION='\([^']*\)'$/\1/p" naiveproxy-manager.sh)
(cd "$out" && CGO_ENABLED=0 xcaddy build "$version" --output "$out/caddy-candidate" --with "github.com/caddyserver/forwardproxy=$root/vendor/forwardproxy")
"$out/caddy-candidate" list-modules | grep -F 'http.handlers.forward_proxy'
cp naiveproxy-manager.sh "$out/"
cd "$out"
printf '%s %s\n' "$rev" "$arch" >release
sha256sum release naiveproxy-manager.sh caddy-candidate caddy-candidate.cronet.so naiveproxy-panel naiveproxy-manager-bridge >SHA256SUMS
echo "Sign SHA256SUMS offline after review: $out"
