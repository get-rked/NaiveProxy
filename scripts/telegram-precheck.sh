#!/usr/bin/env bash
set -Eeuo pipefail

CURL_BIN="${CURL_BIN:-curl}"
CONNECT_TIMEOUT="${NAIVEPROXY_TELEGRAM_CONNECT_TIMEOUT:-5}"
MAX_TIME="${NAIVEPROXY_TELEGRAM_MAX_TIME:-10}"
HOSTS=(telegram.org api.telegram.org web.telegram.org t.me)
reachable=0

printf '\nПроверка исходящего HTTPS-доступа к Telegram (диагностика, не блокирует установку)\n'
for host in "${HOSTS[@]}"; do
  if ! command -v "$CURL_BIN" >/dev/null 2>&1; then
    printf '[WARN] %-20s curl недоступен\n' "$host"
    continue
  fi
  status=""
  if status="$("$CURL_BIN" --connect-timeout "$CONNECT_TIMEOUT" --max-time "$MAX_TIME" --silent --output /dev/null --write-out '%{http_code}' "https://$host/" 2>/dev/null)" && [[ "$status" =~ ^[1-5][0-9]{2}$ ]] && [[ "$status" != "000" ]]; then
    printf '[ OK ] %-20s HTTPS отвечает (HTTP %s)\n' "$host" "$status"
    reachable=$((reachable + 1))
  else
    printf '[WARN] %-20s нет успешного HTTPS-ответа\n' "$host"
  fi
done

printf 'Итог: доступно %d из %d Telegram endpoints.\n' "$reachable" "${#HOSTS[@]}"
if [[ "$reachable" -eq 0 ]]; then
  printf '[WARN] Telegram может быть недоступен из сети сервера; установка будет продолжена.\n'
elif [[ "$reachable" -lt "${#HOSTS[@]}" ]]; then
  printf '[WARN] Доступность Telegram частичная; проверьте DNS, маршрутизацию и firewall сервера.\n'
fi
exit 0
