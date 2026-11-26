#!/usr/bin/env bash
set -Eeuo pipefail

ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd -P)"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT
mkdir -p "$TMP/bin"
export MOCK_FIREWALL_STATE="$TMP/state"
: > "$MOCK_FIREWALL_STATE"

cat > "$TMP/bin/ufw" <<'MOCK'
#!/usr/bin/env bash
case "$1" in
  status)
    if [[ "${MOCK_UFW_ACTIVE:-0}" == "1" ]]; then
      printf 'Status: active\n'
      cat "$MOCK_FIREWALL_STATE"
    else
      printf 'Status: inactive\n'
    fi
    ;;
  allow)
    printf '%s ALLOW Anywhere\n' "$2" >> "$MOCK_FIREWALL_STATE"
    ;;
  *)
    exit 2
    ;;
esac
MOCK
cat > "$TMP/bin/systemctl" <<'MOCK'
#!/usr/bin/env bash
[[ "$1" == "is-active" && "$2" == "--quiet" && "$3" == "firewalld" && "${MOCK_FIREWALLD_ACTIVE:-0}" == "1" ]]
MOCK
cat > "$TMP/bin/firewall-cmd" <<'MOCK'
#!/usr/bin/env bash
case "$1" in
  --permanent)
    printf '%s\n' "$2" >> "$MOCK_FIREWALL_STATE"
    ;;
  --reload)
    ;;
  --query-port=*)
    grep -Fqx "${1#--query-port=}" "$MOCK_FIREWALL_STATE"
    ;;
  *)
    exit 2
    ;;
esac
MOCK
chmod +x "$TMP/bin/"*
export PATH="$TMP/bin:$PATH"

# Active UFW receives exactly the three public service rules.
MOCK_UFW_ACTIVE=1 MOCK_FIREWALLD_ACTIVE=0 bash "$ROOT/scripts/configure-firewall.sh" >"$TMP/ufw.log"
grep -Fq '80/tcp ALLOW' "$MOCK_FIREWALL_STATE"
grep -Fq '443/tcp ALLOW' "$MOCK_FIREWALL_STATE"
grep -Fq '443/udp ALLOW' "$MOCK_FIREWALL_STATE"
if grep -Eq '8787|2019' "$MOCK_FIREWALL_STATE"; then exit 1; fi

# Active firewalld receives permanent rules and verifies them.
: > "$MOCK_FIREWALL_STATE"
MOCK_UFW_ACTIVE=0 MOCK_FIREWALLD_ACTIVE=1 bash "$ROOT/scripts/configure-firewall.sh" >"$TMP/firewalld.log"
grep -Fqx -- '--add-port=80/tcp' "$MOCK_FIREWALL_STATE"
grep -Fqx -- '--add-port=443/tcp' "$MOCK_FIREWALL_STATE"
grep -Fqx -- '--add-port=443/udp' "$MOCK_FIREWALL_STATE"

# An inactive UFW is not enabled automatically.
: > "$MOCK_FIREWALL_STATE"
MOCK_UFW_ACTIVE=0 MOCK_FIREWALLD_ACTIVE=0 bash "$ROOT/scripts/configure-firewall.sh" >"$TMP/inactive.log" 2>&1
grep -q 'не найден активный поддерживаемый firewall' "$TMP/inactive.log"
[[ ! -s "$MOCK_FIREWALL_STATE" ]]

echo "firewall configuration tests passed"
