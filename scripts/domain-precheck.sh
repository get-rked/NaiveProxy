#!/usr/bin/env bash
# Resolve every A/AAAA address returned by the system resolver and compare it
# with the explicitly supplied public addresses of this server.
set -Eeuo pipefail

GETENT_BIN="${NAIVEPROXY_GETENT_BIN:-getent}"
die() { printf '[DNS] ОШИБКА: %s\n' "$*" >&2; return 1; }
[[ $# -ge 3 ]] || die "Использование: domain-precheck.sh DOMAIN PROBE_DOMAIN 'IP1,IP2'"

expected_raw="$3"
expected_raw="${expected_raw//,/ }"
read -r -a expected <<< "$expected_raw"
(("${#expected[@]}" > 0)) || die "Не заданы ожидаемые IP сервера"

declare -A expected_set=()
for ip in "${expected[@]}"; do
  [[ "$ip" =~ ^[0-9a-fA-F:.]+$ && ( "$ip" == *.* || "$ip" == *:* ) ]] || die "Некорректный IP в списке сервера: $ip"
  expected_set["$ip"]=1
done

resolve_and_check() {
  local domain="$1" output address family found=0
  output="$(timeout 10s "$GETENT_BIN" ahosts "$domain" 2>/dev/null | awk 'NF {print $1}' | sort -u)" || true
  [[ -n "$output" ]] || die "DNS не вернул A/AAAA для $domain"
  printf '[DNS] %s — полученные записи:\n' "$domain"
  while IFS= read -r address; do
    [[ -n "$address" ]] || continue
    if [[ "$address" == *:* ]]; then family=AAAA; else family=A; fi
    printf '  %s %s\n' "$family" "$address"
    if [[ -n "${expected_set[$address]:-}" ]]; then
      found=1
    else
      die "$domain возвращает $address ($family), адрес не входит в список IP сервера. Если используется Cloudflare, проверьте, не включён ли Proxy status (оранжевая тучка)."
    fi
  done <<< "$output"
  (( found == 1 )) || die "$domain не разрешается в ожидаемый IP сервера"
}

resolve_and_check "$1"
resolve_and_check "$2"
printf '[DNS] Проверка всех полученных A/AAAA записей завершена успешно.\n'
