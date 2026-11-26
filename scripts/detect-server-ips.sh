#!/usr/bin/env bash
# Detect public egress addresses independently for IPv4 and IPv6.
set -Eeuo pipefail

CURL_BIN="${NAIVEPROXY_CURL_BIN:-curl}"
command -v "$CURL_BIN" >/dev/null 2>&1 || {
  printf '[IP] ОШИБКА: не найдена команда curl. Установите curl или задайте NAIVEPROXY_SERVER_IPS вручную.\n' >&2
  exit 1
}

valid_ipv4() {
  local value="$1" a b c d octet
  [[ "$value" =~ ^[0-9]{1,3}(\.[0-9]{1,3}){3}$ ]] || return 1
  IFS=. read -r a b c d <<< "$value"
  for octet in "$a" "$b" "$c" "$d"; do
    ((10#$octet <= 255)) || return 1
  done
}

valid_ipv6() {
  local value="${1,,}"
  [[ "$value" == *:* && "$value" =~ ^[0-9a-f:]+$ && "${#value}" -le 39 && "$value" != *:::* ]]
}

detect_family() {
  local family="$1" flag endpoint value
  if [[ "$family" == "4" ]]; then flag="-4"; else flag="-6"; fi
  for endpoint in https://api.ipify.org https://checkip.amazonaws.com; do
    printf '[IP] Проверка IPv%s через %s...\n' "$family" "$endpoint" >&2
    value="$("$CURL_BIN" --silent --show-error --fail --connect-timeout 5 --max-time 10 "$flag" "$endpoint" 2>/dev/null | tr -d '[:space:]')" || continue
    if [[ "$family" == "4" ]] && valid_ipv4 "$value"; then
      printf '%s' "$value"
      return 0
    elif [[ "$family" == "6" ]] && valid_ipv6 "$value"; then
      printf '%s' "$value"
      return 0
    fi
  done
  return 1
}

declare -a addresses=()
if address="$(detect_family 4)"; then
  addresses+=("$address")
  printf '[IP] Обнаружен публичный IPv4: %s\n' "$address" >&2
else
  printf '[IP] Публичный IPv4 не обнаружен.\n' >&2
fi
if address="$(detect_family 6)"; then
  addresses+=("$address")
  printf '[IP] Обнаружен публичный IPv6: %s\n' "$address" >&2
else
  printf '[IP] Публичный IPv6 не обнаружен или IPv6 недоступен.\n' >&2
fi

(("${#addresses[@]}" > 0)) || {
  printf '[IP] ОШИБКА: не удалось определить ни один публичный IP. Проверьте исходящий доступ или задайте NAIVEPROXY_SERVER_IPS вручную.\n' >&2
  exit 1
}
IFS=,
printf '%s\n' "${addresses[*]}"
