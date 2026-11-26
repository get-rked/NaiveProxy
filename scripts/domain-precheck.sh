#!/usr/bin/env bash
# Resolve A and AAAA independently so IPv6 results are not hidden by
# AI_ADDRCONFIG on hosts without a configured IPv6 interface.
set -Eeuo pipefail

GETENT_BIN="${NAIVEPROXY_GETENT_BIN:-getent}"
TIMEOUT_BIN="${NAIVEPROXY_TIMEOUT_BIN:-timeout}"

die() { printf '[DNS] ОШИБКА: %s\n' "$*" >&2; exit 1; }

[[ $# -eq 3 ]] || die "Использование: domain-precheck.sh DOMAIN PROBE_DOMAIN 'IP1,IP2'"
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
[[ "$domain" != "$probe" ]] || die "Домен подключения и probe-домен должны различаться"

expected_raw="${3//,/ }"
read -r -a expected <<< "$expected_raw"
(("${#expected[@]}" > 0)) || die "Не заданы ожидаемые IP сервера"

declare -A expected_set=()
normalize_ip() {
  local ip="${1,,}"
  if [[ "$ip" =~ ^::ffff:([0-9]{1,3}(\.[0-9]{1,3}){3})$ ]]; then
    ip="${BASH_REMATCH[1]}"
  fi
  printf '%s' "$ip"
}

for raw_ip in "${expected[@]}"; do
  ip="$(normalize_ip "$raw_ip")"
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
  local hostname="$1" family query output address raw_address record_family found=0 total=0
  declare -A seen=()
  for family in A AAAA; do
    if [[ "$family" == A ]]; then query=ahostsv4; else query=ahostsv6; fi
    printf '[DNS] Запрос %s для %s...\n' "$family" "$hostname"
    output="$("$TIMEOUT_BIN" 10s "$GETENT_BIN" "$query" "$hostname" 2>/dev/null | awk 'NF {print $1}' | sort -u)" || true
    while IFS= read -r raw_address; do
      [[ -n "$raw_address" ]] || continue
      address="$(normalize_ip "$raw_address")"
      [[ -n "${seen[$address]:-}" ]] && continue
      seen["$address"]=1
      total=$((total + 1))
      record_family="$family"
      [[ "$address" == "$raw_address" ]] || record_family="A (IPv4-mapped AAAA)"
      printf '[DNS] %s %s %s\n' "$hostname" "$record_family" "$address"
      if [[ -z "${expected_set[$address]:-}" ]]; then
        die "$hostname возвращает $address ($record_family), адрес не входит в список IP сервера. Если используется Cloudflare, проверьте, не включён ли Proxy status (оранжевая тучка)."
      fi
      found=1
    done <<< "$output"
  done
  (( total > 0 && found == 1 )) || die "DNS не вернул ни одной A/AAAA записи для $hostname"
}

printf '[DNS] Проверка всех A/AAAA записей до установки пакетов и изменения конфигурации.\n'
resolve_and_check "$domain"
resolve_and_check "$probe"
printf '[DNS] Все обнаруженные A/AAAA записи двух доменов входят в список IP сервера.\n'
