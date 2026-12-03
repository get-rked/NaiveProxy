# Миграция архитектуры панели

## Целевая схема

- Frontend: React/Vite из `frontend/`.
- Backend/API: единый Go manager `cmd/npmgr` и `internal/api`.
- Состояние: SQLite в `/opt/NaiveProxy/data/manager.db`.
- Proxy runtime: уже установленный Caddy с forwardproxy; отдельный Caddy и второй runtime не создаются.
- Публичный маршрут панели: существующий Caddy listener и случайный BasePath формата `p-<48 hex>`.
- Авторизация: Bearer-токен; на диске хранится только SHA-256 verifier, сам токен показывается один раз.

## Перенос существующей установки

При первой миграции установщик переносит `config/settings.json` и `config/users.tsv` в SQLite атомарно:

1. Проверяет структуру и значения legacy settings.
2. Проверяет DNS домена прокси и probe-домена относительно адресов сервера.
3. Создаёт доменный профиль и индексы доменных имён.
4. Импортирует пользователей, создавая Argon2id-хеши паролей и зашифрованные секреты для выдачи клиентских ссылок.
5. Сохраняет исходные legacy-файлы как резервную точку миграции.

После успешного импорта SQLite становится источником истины. Обновление не перезаписывает базу, пользователей или Caddyfile из устаревших TSV/JSON. Изменения панели применяются через тот же установленный Caddy и его loopback admin endpoint.

## Установщик и безопасность

- Используется существующий `naiveproxy-manager.sh`; чужие каталоги `install.sh`, `scripts/`, `systemd/`, `fail2ban/` и `sites/` не импортируются.
- Старые standalone panel и manager bridge удалены из репозитория и перестают использоваться при успешной миграции.
- Панель работает локально на `127.0.0.1:8787`; наружу она доступна только через Caddy и секретный BasePath.
- BasePath хранится в root-only файле, а не в world-readable systemd unit.
- Bearer-токен не сохраняется в открытом виде; в root-only файле хранится SHA-256 verifier.
- SQLite хранит Argon2id password hashes и зашифрованные клиентские секреты.
- Обновление использует существующий transaction snapshot и rollback установщика.
- Caddy config доступен на чтение только сервисной группе; SQLite и ключи остаются недоступны процессу Caddy.

## Проверка перед серверным применением

Ветка подготовлена для сборки и проверки, но успешность live-миграции нельзя считать доказанной до проверки на отдельном тестовом сервере. Обязательны:

1. `bash -n naiveproxy-manager.sh`.
2. `go test ./...` и сборка `./cmd/npmgr` с CGO.
3. Type-check и production build frontend.
4. Проверка миграции существующих `settings.json`/ `users.tsv`, повторного обновления без перезаписи SQLite и rollback при ошибке.
5. Проверка TLS, HTTP/2, HTTP/3, CONNECT, panel BasePath и выдачи клиентских ссылок на Ubuntu.

CI build verification оставлен ручным, чтобы не расходовать GitHub Actions на каждый промежуточный commit.
