#!/usr/bin/env bash
set -Eeuo pipefail

MANAGE_FIREWALL="${NAIVEPROXY_MANAGE_FIREWALL:-1}"
OPEN_HTTP_PORT="${NAIVEPROXY_OPEN_HTTP_PORT:-1}"
log(){ printf '[NaiveProxy firewall] %s\n' "$*"; }
warn(){ printf '[NaiveProxy firewall] ВНИМАНИЕ: %s\n' "$*" >&2; }

need_root(){
  if [[ "${EUID}" -ne 0 ]]; then
    warn "настройка firewall пропущена: требуются права root"
    return 1
  fi
}

configure_ufw(){
  local status
  status="$(ufw status 2>&1)" || {
    warn "не удалось прочитать состояние UFW: $status"
    return 1
  }
  if ! grep -q '^Status: active$' <<<"$status"; then
    warn "UFW установлен, но не активен. Правила не применены; firewall не включался автоматически, чтобы не нарушить доступ к другим службам."
    return 2
  fi

  if [[ "$OPEN_HTTP_PORT" == "1" ]]; then ufw allow 80/tcp comment 'NaiveProxy ACME HTTP'; fi
  ufw allow 443/tcp comment 'NaiveProxy HTTPS HTTP2'
  ufw allow 443/udp comment 'NaiveProxy QUIC HTTP3'

  if [[ "$OPEN_HTTP_PORT" == "1" ]]; then ufw status | grep -Eq '80/tcp[[:space:]]+ALLOW' || return 1; fi
  ufw status | grep -Eq '443/tcp[[:space:]]+ALLOW' || return 1
  ufw status | grep -Eq '443/udp[[:space:]]+ALLOW' || return 1
  log "правила UFW добавлены и проверены (TCP 80/443, UDP 443)"
}

configure_firewalld(){
  systemctl is-active --quiet firewalld || return 2
  command -v firewall-cmd >/dev/null 2>&1 || {
    warn "firewalld активен, но firewall-cmd не найден"
    return 1
  }

  if [[ "$OPEN_HTTP_PORT" == "1" ]]; then firewall-cmd --permanent --add-port=80/tcp; fi
  firewall-cmd --permanent --add-port=443/tcp
  firewall-cmd --permanent --add-port=443/udp
  firewall-cmd --reload

  if [[ "$OPEN_HTTP_PORT" == "1" ]]; then firewall-cmd --query-port=80/tcp >/dev/null; fi
  firewall-cmd --query-port=443/tcp >/dev/null
  firewall-cmd --query-port=443/udp >/dev/null
  log "правила firewalld добавлены и проверены (TCP 80/443, UDP 443)"
}

main(){
  need_root || return 0
  [[ "$MANAGE_FIREWALL" == "1" ]] || { log "настройка firewall отключена настройками установки"; return 0; }
  [[ "$OPEN_HTTP_PORT" == "0" || "$OPEN_HTTP_PORT" == "1" ]] || { warn "некорректный NAIVEPROXY_OPEN_HTTP_PORT"; return 1; }
  local configured=0 result=0
  if command -v ufw >/dev/null 2>&1; then
    configure_ufw || result=$?
    [[ "$result" -eq 0 ]] && configured=1
    [[ "$result" -eq 1 ]] && warn "не удалось корректно настроить UFW"
  fi

  result=0
  if command -v firewall-cmd >/dev/null 2>&1 && systemctl is-active --quiet firewalld; then
    configure_firewalld || result=$?
    [[ "$result" -eq 0 ]] && configured=1
    [[ "$result" -eq 1 ]] && warn "не удалось корректно настроить firewalld"
  fi

  if [[ "$configured" -eq 0 ]]; then
    warn "не найден активный поддерживаемый firewall (UFW/firewalld). Автоматически включать или заменять неизвестные правила nftables/iptables небезопасно."
    warn "нужны входящие разрешения: TCP 80, TCP 443 и UDP 443. TCP 8787 и TCP 2019 наружу не открывайте."
  fi
}

main "$@"
