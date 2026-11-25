#!/usr/bin/env bash
# Resolve A and AAAA independently so IPv6 results are not hidden by
# AI_ADDRCONFIG on hosts without a configured IPv6 interface.
set -Eeuo pipefail

GETENT_BIN="${NAIVEPROXY_GETENT_BIN:-getent}"
TIMEOUT_BIN="${NAIVEPROXY_TIMEOUT_BIN:-timeout}"

die() { printf '[DNS] ОШИБКА: %s\n' "$*" >&2; exit 1; }

[[ $# -eq 4 ]] || die "Использование: domain-precheck.sh DOMAIN PROBE_DOMAIN PANEL_DOMAIN 'IP1,IP2'"
command -v "$GETENT_BIN" >/dev/null 2>&1 || die "Не найдена команда getent"
command -v "$TIMEOUT_BIN" >/dev/null 2>&1 || die "Не найдена команда timeout"

normalize_domain() {
  local value="${1,,}"
  value="${value%.}"
  [[ "$value" =~ ^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$ ]] || die "Некорректное DNS-имя: $1"
  printf '%s' "$value"
}

domain="$(normalize_domain "$1")"
probe="$(normalize_domain "$2")"
panel="$(normalize_domain "$3")"
[[ "$domain" != "$probe" ]] || die "Домен подключения и probe-домен должны различаться"
[[ "$panel" != "$domain" && "$panel" != "$probe" ]] || die "Домен панели должен отличаться от домена подключения и probe-домена"

expected_raw="${4//,/ }"
read -r -a expected <<< "$expected_raw"
(("${#expected[@]}" > 0)) || die "Не заданы ожидаемые IP сервера"

declare -A expected_set=()
for ip in "${expected[@]}"; do
  if [[ "$ip" =~ ^[0-9]{1,3}(\.[0-9]{1,3}){3}$ ]]; then
    IFS=. read -r a b c d <<< "$ip"
    for octet in "$a" "$b" "$c" "$d"; do
      ((10#$octet <= 255)) || die "Некорректный IPv4 адрес сервера: $ip"
    done
  elif [[ "$ip" =~ ^[0-9a-fA-F:]+$ && "$ip" == *:* && "$ip" != *:::* && ${#ip} -le 39 ]]; then
    :
  else
    die "Некорректный IP адрес сервера: $ip"
  fi
  expected_set["$ip"]=1
done

resolve_and_check() {
  local hostname="$1" family query output address found=0 total=0
  declare -A seen=()
  for family in A AAAA; do
    if [[ "$family" == A ]]; then query=ahostsv4; else query=ahostsv6; fi
    output="$("$TIMEOUT_BIN" 10s "$GETENT_BIN" "$query" "$hostname" 2>/dev/null | awk 'NF {print $1}' | sort -u)" || true
    while IFS= read -r address; do
      [[ -n "$address" ]] || continue
      [[ -n "${seen[$address]:-}" ]] && continue
      seen["$address"]=1
      total=$((total + 1))
      printf '[DNS] %s %s %s\n' "$hostname" "$family" "$address"
      if [[ -z "${expected_set[$address]:-}" ]]; then
        die "$hostname возвращает $address ($family), адрес не входит в список IP сервера. Если используется Cloudflare, проверьте, не включён ли Proxy status (оранжевая тучка)."
      fi
      found=1
    done <<< "$output"
  done
  (( total > 0 && found == 1 )) || die "DNS не вернул ни одной A/AAAA записи для $hostname"
}

printf '[DNS] Проверка всех A/AAAA записей до установки пакетов и изменения конфигурации.\n'
resolve_and_check "$domain"
resolve_and_check "$probe"
resolve_and_check "$panel"
printf '[DNS] Все обнаруженные A/AAAA записи трёх доменов входят в список IP сервера.\n'
