# NaiveProxy

## Documentation

- [Local GeoIP and ASN databases](docs/geoip.md) — setup of the offline GeoLite2 City/ASN databases and automatic updates.

## CLI управления

После установки `sudo naiveproxy-manager` открывает интерактивное меню. Те же действия доступны без TTY; полный список — `naiveproxy-manager --help`.

```bash
sudo naiveproxy-manager users list --json
sudo naiveproxy-manager users show alice
sudo naiveproxy-manager users add alice --limit-gb 100 --expires 2027-01-01T00:00:00Z
sudo naiveproxy-manager users update alice --limit-gb 200
sudo naiveproxy-manager users disable alice
sudo naiveproxy-manager users enable alice
sudo naiveproxy-manager users rename alice bob
sudo naiveproxy-manager users password bob
sudo naiveproxy-manager users reset-traffic bob --yes
sudo naiveproxy-manager users delete bob --yes
sudo naiveproxy-manager panel domains
sudo naiveproxy-manager panel show
sudo naiveproxy-manager panel set-domains --proxy proxy.example.com --probe probe.example.com --yes
sudo naiveproxy-manager panel rotate-basepath --yes
sudo naiveproxy-manager panel reset-admin --yes
sudo naiveproxy-manager status
sudo naiveproxy-manager diagnose
sudo naiveproxy-manager cleanup
sudo naiveproxy-manager uninstall --yes
```

Команды создания и смены пароля генерируют пароль по умолчанию. Для собственного пароля передайте одну строку через stdin с флагом `--password-stdin`; не передавайте пароль в аргументах или истории команд. Вывод `panel show` и сгенерированные пароли содержат секреты. Изменение срока/лимита/статуса сохраняет неуказанные поля. `--expires none` и `--limit-gb 0` снимают ограничения. Лимиты измеряются в ГиБ. Удаление сохраняет резервные копии; при внешних изменениях файлов оно остановится, если не указан явный `--accept-drift`. Незавершённые транзакции требуют интерактивного восстановления. Healthcheck возвращает ненулевой код при сбое.

## Расширенные возможности панели

- Историческая статистика выключена по умолчанию (в том числе после перехода со старой версии). В «Система → Настройки» можно включить сбор, установить срок хранения от 1 до 90 дней (по умолчанию 7), посмотреть размер общей базы SQLite и очистить историю. При включённом сборе данные агрегируются по 15 минут; старые суммарные счётчики не превращаются в историю задним числом. Просроченная история удаляется автоматически независимо от состояния сбора; освободившиеся страницы переиспользуются SQLite, существенный объём свободного пространства периодически возвращается файловой системе. Ручная очистка запускает уплотнение базы. Журнал, уведомления и текущие лимиты/счётчики не удаляются этой операцией.
- TOTP выключен по умолчанию. Включение подтверждается кодом из аутентификатора, аварийное отключение доступно только root: `sudo naiveproxy-manager panel reset-totp --yes`.
- Журнал не содержит паролей, QR, токенов подписок и истории посещённых сайтов.
- Центр обновлений только отображает версии и проверяет наличие обновлений. Установка доступна исключительно root через CLI: `sudo naiveproxy-manager update --check` и `sudo naiveproxy-manager update --yes`. Используется ветка установленного менеджера (main или рабочая ветка), понижение версии запрещено. Обновление запускает фиксированный системный установщик в отдельной службе с резервной копией и откатом. Для неизвестной установленной версии сначала требуется обычное обновление установщиком.
- Уведомления локальные, без внешнего сервиса.

База исторической статистики и локального журнала размещается отдельно в `/opt/NaiveProxy/history/history.sqlite`: откат конфигурации не заменяет открытую SQLite-базу и не стирает накопленную историю. Конфигурационные архивы не включают эту базу; полное удаление установки удаляет её. При первом переходе со старой версии Caddy может быть пересобран один раз, чтобы достоверно определить ревизию forwardproxy.
