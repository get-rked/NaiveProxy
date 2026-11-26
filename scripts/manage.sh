#!/usr/bin/env bash
set -Eeuo pipefail

BRANCH="develop/core-user-manager"
REPO_URL="https://github.com/get-rked/NaiveProxy.git"
SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd -P)"
INSTALL_ROOT="/opt/naiveproxy"
CONFIG_DIR="/etc/naiveproxy"

[[ "${EUID}" -eq 0 ]] || { echo "Запустите от root: sudo bash install.sh"; exit 1; }

pause(){ read -r -p "Нажмите Enter для продолжения..." _; }
menu(){
  clear 2>/dev/null || true
  echo "========================================"
  echo "       NaiveProxy — управление"
  echo "========================================"
  echo "1) Установить / обновить NaiveProxy"
  echo "2) Удалить NaiveProxy и все его данные"
  echo "0) Выход"
  echo
  read -r -p "Выберите действие: " choice
  case "$choice" in
    1) update ;;
    2) uninstall ;;
    0) exit 0 ;;
    *) echo "Неверный пункт"; pause ;;
  esac
}
update(){
  local source="$SCRIPT_DIR"
  if [[ ! -f "$source/install.sh" || ! -d "$source/.git" ]]; then
    source="$(mktemp -d /tmp/naiveproxy-update.XXXXXX)"
    echo "Загрузка актуальной ветки $BRANCH..."
    git clone --depth 1 --branch "$BRANCH" "$REPO_URL" "$source" || { rm -rf "$source"; echo "Не удалось загрузить репозиторий"; pause; return; }
  else
    echo "Обновление checkout из origin/$BRANCH..."
    git -C "$source" fetch origin "$BRANCH" || { echo "Не удалось получить обновления"; pause; return; }
    git -C "$source" checkout "$BRANCH" >/dev/null 2>&1 || true
    git -C "$source" reset --hard "origin/$BRANCH" || { echo "Не удалось обновить checkout"; pause; return; }
  fi
  echo "Запуск транзакционного установщика. Данные и настройки будут сохранены."
  local status=0
  if NAIVEPROXY_MENU_BYPASS=1 bash "$source/install.sh"; then status=0; else status=$?; fi
  [[ "$source" != "$SCRIPT_DIR" ]] && rm -rf "$source"
  echo
  [[ "$status" -eq 0 ]] && echo "Обновление завершено." || echo "Обновление завершилось с ошибкой (код $status)."
  pause
}
uninstall(){
  echo
  echo "ВНИМАНИЕ: будут удалены база пользователей, пароли, сертификаты,"
  echo "резервные копии, конфигурации, сайты и службы NaiveProxy."
  echo "Операцию нельзя отменить."
  read -r -p 'Для подтверждения введите DELETE: ' confirmation
  [[ "$confirmation" == "DELETE" ]] || { echo "Удаление отменено."; pause; return; }

  systemctl disable --now naiveproxy-manager.service naiveproxy-caddy.service 2>/dev/null || true
  systemctl daemon-reload
  rm -f /etc/systemd/system/naiveproxy-manager.service /etc/systemd/system/naiveproxy-caddy.service
  rm -f /usr/local/bin/caddy
  rm -f /etc/fail2ban/filter.d/naiveproxy-auth.conf /etc/fail2ban/filter.d/naiveproxy-admin.conf /etc/fail2ban/jail.d/naiveproxy.local
  if command -v fail2ban-client >/dev/null 2>&1; then
    systemctl restart fail2ban.service 2>/dev/null || true
  fi
  rm -rf -- "$INSTALL_ROOT" "$CONFIG_DIR" /var/backups/naiveproxy
  if id naiveproxy >/dev/null 2>&1; then userdel naiveproxy 2>/dev/null || true; fi

  echo
  read -r -p "Удалить также общие пакеты сборки и Fail2ban (если они больше не нужны другим приложениям)? [y/N]: " purge
  if [[ "$purge" =~ ^[YyДд]$ ]]; then
    export DEBIAN_FRONTEND=noninteractive
    apt-get purge -y fail2ban build-essential pkg-config libsqlite3-dev || true
    apt-get autoremove -y || true
    apt-get clean
    read -r -p "Удалить также Go из /usr/local/go и системный Node.js (могут использоваться другими приложениями)? [y/N]: " toolchains
    if [[ "$toolchains" =~ ^[YyДд]$ ]]; then
      rm -rf /usr/local/go
      apt-get purge -y nodejs || true
      apt-get autoremove -y || true
    fi
  else
    echo "Общие системные пакеты, Go и Node.js сохранены, чтобы не повредить другие приложения."
  fi
  echo "NaiveProxy и его настройки удалены."
  pause
}

while true; do menu; done
