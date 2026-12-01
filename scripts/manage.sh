#!/usr/bin/env bash
set -Eeuo pipefail
BRANCH="${NAIVEPROXY_BRANCH:-rewrite/bash-wizard-panel}"
REPO_URL="${NAIVEPROXY_REPO_URL:-https://github.com/get-rked/NaiveProxy.git}"
INSTALL_ROOT=/opt/NaiveProxy
CONFIG_DIR=/etc/naiveproxy
DATA_DIR="$INSTALL_ROOT/data"
BIN_DIR="$INSTALL_ROOT/bin"
pause(){ read -r -p "Enter — продолжить..." _; }
need_root(){ [[ $EUID -eq 0 ]] || { echo "Запустите: sudo get-naiveproxy" >&2; exit 1; }; }
menu(){
  clear 2>/dev/null || true
  printf '%s\n' '========================================' '       NaiveProxy — управление' '========================================' '1) Установка / обновление' '2) Выход'
  read -r -p "> " choice
  case "$choice" in
    1) update ;;
    2) exit 0 ;;
    *) echo "Введите 1 или 2"; pause ;;
  esac
}
update(){
  local source="$INSTALL_ROOT/installer" status=0
  if [[ -d "$source/.git" ]]; then
    if ! git -C "$source" fetch --depth 1 origin "$BRANCH"; then
      echo "Не удалось получить обновление"
      pause
      return
    fi
    if ! git -C "$source" reset --hard FETCH_HEAD; then
      echo "Не удалось применить обновление"
      pause
      return
    fi
  else
    rm -rf -- "$source"
    mkdir -p "$(dirname "$source")"
    git clone --depth 1 --branch "$BRANCH" "$REPO_URL" "$source" || { echo "Не удалось загрузить исходники"; pause; return; }
  fi
  NAIVEPROXY_BRANCH="$BRANCH" bash "$source/install.sh" || status=$?
  if [[ $status -eq 0 ]]; then
    install -d -o root -g root -m 0755 /usr/local/lib/naiveproxy
    install -o root -g root -m 0755 "$source/scripts/manage.sh" /usr/local/lib/naiveproxy/manage.sh
  fi
  echo
  if [[ $status -eq 0 ]]; then echo "Установка / обновление завершены"; else echo "Установщик завершился с кодом $status"; fi
  pause
}
user_menu(){
  local choice
  while true; do
    clear 2>/dev/null || true
    echo "NaiveProxy — пользователи"
    echo "1) Список пользователей"
    echo "2) Создать пользователя"
    echo "3) Включить / отключить пользователя"
    echo "4) Сменить пароль"
    echo "5) Удалить пользователя"
    echo "0) Назад"
    read -r -p "> " choice
    case "$choice" in
      1) "$BIN_DIR/npmgr" -db "$DATA_DIR/manager.db" user-list; pause ;;
      2)
        read -r -p "Логин: " username
        read -r -s -p "Пароль: " password; echo
        "$BIN_DIR/npmgr" -db "$DATA_DIR/manager.db" user-create -username "$username" <<<"$password"; unset password; pause ;;
      3)
        "$BIN_DIR/npmgr" -db "$DATA_DIR/manager.db" user-list
        read -r -p "ID пользователя: " id
        read -r -p "Действие (enable/disable): " action
        case "$action" in enable) "$BIN_DIR/npmgr" -db "$DATA_DIR/manager.db" user-enable -id "$id";; disable) "$BIN_DIR/npmgr" -db "$DATA_DIR/manager.db" user-disable -id "$id";; *) echo "Неверное действие";; esac
        pause ;;
      4)
        "$BIN_DIR/npmgr" -db "$DATA_DIR/manager.db" user-list
        read -r -p "ID пользователя: " id
        read -r -s -p "Новый пароль: " password; echo
        "$BIN_DIR/npmgr" -db "$DATA_DIR/manager.db" user-password -id "$id" <<<"$password"; unset password; pause ;;
      5)
        "$BIN_DIR/npmgr" -db "$DATA_DIR/manager.db" user-list
        read -r -p "ID пользователя для удаления: " id
        read -r -p "Введите DELETE для подтверждения: " confirmation
        [[ "$confirmation" == DELETE ]] && "$BIN_DIR/npmgr" -db "$DATA_DIR/manager.db" user-delete -id "$id" || true
        pause ;;
      0) return ;;
      *) echo "Неверный пункт"; pause ;;
    esac
  done
}
diagnostics(){
  echo "Статус служб:"
  systemctl --no-pager --full status naiveproxy-caddy.service naiveproxy-manager.service || true
  echo
  echo "Протоколы и слушатели:"
  "$BIN_DIR/diagnose-protocols" || true
  pause
}
service_menu(){
  local choice
  while true; do
    clear 2>/dev/null || true
    echo "NaiveProxy — обслуживание"
    echo "1) Пользователи"
    echo "2) Диагностика"
    echo "3) Резервная копия"
    echo "4) Список резервных копий"
    echo "5) Восстановление резервной копии"
    echo "6) Удалить NaiveProxy"
    echo "0) Назад"
    read -r -p "> " choice
    case "$choice" in
      1) user_menu ;;
      2) diagnostics ;;
      3) "$BIN_DIR/npmgr" -db "$DATA_DIR/manager.db" backup; pause ;;
      4) "$BIN_DIR/npmgr" -db "$DATA_DIR/manager.db" backup-list; pause ;;
      5)
        "$BIN_DIR/npmgr" -db "$DATA_DIR/manager.db" backup-list
        read -r -p "Имя файла backup: " file
        systemctl stop naiveproxy-manager.service naiveproxy-caddy.service
        restore_status=0
        "$BIN_DIR/npmgr" -db "$DATA_DIR/manager.db" restore -file "$DATA_DIR/backups/$file" || restore_status=$?
        systemctl start naiveproxy-caddy.service naiveproxy-manager.service
        if [[ $restore_status -ne 0 ]]; then
          echo "Восстановление не выполнено (код $restore_status); службы повторно запущены."
        else
          echo "Резервная копия восстановлена; службы запущены."
        fi
        pause ;;
      6) uninstall ;;
      0) return ;;
      *) echo "Неверный пункт"; pause ;;
    esac
  done
}
uninstall(){
  echo "Будут удалены база данных, пользователи, ключи, сертификаты и конфигурация."
  read -r -p "Для подтверждения введите DELETE: " confirmation
  [[ "$confirmation" == DELETE ]] || { echo "Отменено"; pause; return; }
  systemctl disable --now naiveproxy-manager.service naiveproxy-caddy.service 2>/dev/null || true
  systemctl daemon-reload
  rm -f /etc/systemd/system/naiveproxy-manager.service /etc/systemd/system/naiveproxy-caddy.service
  if [[ -L /usr/local/bin/caddy && "$(readlink -f /usr/local/bin/caddy)" == "$BIN_DIR/caddy" ]]; then rm -f /usr/local/bin/caddy; fi
  rm -f /usr/local/bin/get-naiveproxy
  bash "/usr/local/lib/naiveproxy/remove-fail2ban-rules.sh" 2>/dev/null || true
  rm -f /usr/local/lib/naiveproxy/manage.sh
  rmdir /usr/local/lib/naiveproxy 2>/dev/null || true
  rm -rf -- "$INSTALL_ROOT" "$CONFIG_DIR" /var/backups/naiveproxy
  if [[ -L /opt/naiveproxy && "$(readlink -f /opt/naiveproxy 2>/dev/null || true)" == "$INSTALL_ROOT" ]]; then rm -f /opt/naiveproxy; fi
  id naiveproxy >/dev/null 2>&1 && userdel naiveproxy 2>/dev/null || true
  echo "NaiveProxy удалён; системные пакеты и Go/Node.js оставлены."
  pause
}
need_root
case "${1:-}" in
  --services) service_menu ;;
  --install) update ;;
  --help|-h) echo "Использование: get-naiveproxy [--services|--install]" ;;
  "") if [[ ! -x "$BIN_DIR/npmgr" ]]; then update; else while true; do menu; done; fi ;;
  *) echo "Неизвестный параметр: $1" >&2; exit 2 ;;
esac
