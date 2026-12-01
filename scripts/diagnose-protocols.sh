#!/usr/bin/env bash
set -Eeuo pipefail

DOMAIN="${1:-}"
if [[ -z "$DOMAIN" ]]; then read -r -p "Домен NaiveProxy: " DOMAIN; fi
[[ "$DOMAIN" =~ ^[A-Za-z0-9.-]+$ ]] || { echo "Некорректный домен" >&2; exit 2; }
read -r -p "Логин прокси: " USERNAME
read -r -s -p "Пароль прокси: " PASSWORD
printf '\n'

command -v openssl >/dev/null 2>&1 || { echo "Не найден openssl" >&2; exit 2; }
command -v curl >/dev/null 2>&1 || { echo "Не найден curl" >&2; exit 2; }
curl --help all 2>/dev/null | grep -q -- '--proxy-http2' || {
  echo "Установленная версия curl не поддерживает --proxy-http2. Обновите curl и повторите проверку." >&2
  exit 2
}

echo "[1/2] Проверка TLS ALPN h2 на $DOMAIN:443"
ALPN_OUTPUT="$(timeout 10 openssl s_client -connect "$DOMAIN:443" -servername "$DOMAIN" -alpn h2 </dev/null 2>&1 || true)"
if grep -q 'ALPN protocol: h2' <<<"$ALPN_OUTPUT"; then
  echo "OK: сервер согласовал HTTP/2 (ALPN h2)"
else
  echo "FAIL: сервер не согласовал HTTP/2"
  grep -E 'ALPN|Protocol|alert|error' <<<"$ALPN_OUTPUT" || true
  exit 1
fi

echo "[2/3] Проверка одиночного HTTP/2 CONNECT с аутентификацией"
if curl --silent --show-error --fail --connect-timeout 8 --max-time 25 \
  --proxy-http2 --proxy "https://$DOMAIN:443" --proxy-basic \
  --proxy-user "$USERNAME:$PASSWORD" --http1.1 \
  https://example.com/ -o /dev/null -w 'HTTP target status: %{http_code}\n'; then
  echo "OK: одиночный HTTP/2 CONNECT прошёл успешно"
else
  echo "FAIL: одиночный HTTP/2 CONNECT не прошёл. Проверьте DNS, firewall TCP/443, сертификат и учётные данные." >&2
  exit 1
fi

echo "[3/3] Проверка нескольких одновременных HTTP/2 CONNECT к разным сайтам"
if curl --silent --show-error --fail --connect-timeout 8 --max-time 45 \
  --parallel --parallel-immediate --parallel-max 3 \
  --proxy-http2 --proxy "https://$DOMAIN:443" --proxy-basic \
  --proxy-user "$USERNAME:$PASSWORD" \
  --output /dev/null --write-out 'example.com: %{http_code}\n' https://example.com/ \
  --output /dev/null --write-out '2ip.io: %{http_code}\n' https://2ip.io/ \
  --output /dev/null --write-out 'cloudflare.com: %{http_code}\n' https://www.cloudflare.com/; then
  echo "OK: все одновременные HTTP/2 CONNECT-туннели работают"
else
  echo "FAIL: параллельные CONNECT-запросы не прошли. Сохраните полный вывод для диагностики." >&2
  exit 1
fi
