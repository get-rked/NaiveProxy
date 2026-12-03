#!/usr/bin/env bash
set -Eeuo pipefail

BRANCH="feature/panel-architecture-migration"
REPO_URL="https://github.com/get-rked/NaiveProxy.git"
SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd -P)"
INSTALL_ROOT="/opt/NaiveProxy"
CONFIG_DIR="$INSTALL_ROOT/config"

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

  systemctl disable --now naiveproxy-manager.service naiveproxy-caddy.service naiveproxy-panel.service naiveproxy-manager-bridge.service 2>/dev/null || true
  systemctl daemon-reload
  rm -f /etc/systemd/system/naiveproxy-manager.service /etc/systemd/system/naiveproxy-caddy.service /etc/systemd/system/naiveproxy-panel.service /etc/systemd/system/naiveproxy-manager-bridge.service
  # Remove the shared Caddy command only when it is our symlink.
  if [[ -L /usr/local/bin/caddy && "$(readlink -f /usr/local/bin/caddy 2>/dev/null || true)" == "$INSTALL_ROOT/bin/caddy" ]]; then
    rm -f /usr/local/bin/caddy
  fi
  bash "$SCRIPT_DIR/scripts/remove-fail2ban-rules.sh"
  rm -f /usr/local/bin/get-naiveproxy
  rm -rf -- "$INSTALL_ROOT" "$CONFIG_DIR" /var/backups/naiveproxy
  if id naiveproxy >/dev/null 2>&1; then userdel naiveproxy 2>/dev/null || true; fi

  echo "Удалены только файлы, службы и правила NaiveProxy."
  echo "Fail2ban, системные пакеты, Go и Node.js оставлены без изменений."
  pause
}

while true; do menu; done
