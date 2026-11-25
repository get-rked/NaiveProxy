# NaiveProxy Manager

Автономный менеджер NaiveProxy для Linux. Установщик настраивает отдельный публичный домен веб-панели через Caddy reverse proxy и автоматически получает для него TLS-сертификат.

## Архитектура
- Native Linux + systemd.
- Caddy v2.11.9 с xcaddy v0.4.7 и локальным модулем github.com/caddyserver/forwardproxy.
- Go backend, React + TypeScript + Ant Design, SQLite.
- TLS через Caddy ACME; поддерживается импорт custom PEM certificate/key с проверкой SAN, срока и соответствия пары.

Важно: upstream forwardproxy помечен авторами как экспериментальный. Проверяйте совместимость клиентов и не полагайтесь на него как на единственный канал для критически важных задач.

## Реализовано
- Core, SQLite migrations и проверка целостности базы.
- Один управляемый Caddy runtime с несколькими доменными профилями; Caddyfile generator, validate и reload.
- Self-SNI доменные профили с проверкой DNS A/AAAA и ожидаемых IP.
- Два отдельных статических сайта-заглушки: обычные HTTPS-запросы к домену подключения показывают первый сайт, probe-домен обслуживает второй; CONNECT разрешён только на домене подключения.
- TLS Manager: Caddy ACME и импорт PEM certificate/key с проверкой SAN, срока действия и соответствия пары.
- User Manager: CRUD, Argon2id, AES-256-GCM ciphertext, редактирование срока действия, traffic limits, завершение активных туннелей при достижении лимита и защищённая генерация персональных NaiveProxy-ссылок.
- HTTP API с Bearer token и web UI.
- CLI с вводом пароля без отображения символов.
- Зашифрованные резервные копии базы, master key, сертификатов, Caddy state, Caddyfile и traffic log; аутентификация блоков и безопасное восстановление с предварительной копией.
- systemd hardening и Fail2ban filters.
- CI: Go vet, unit tests, race, build, frontend typecheck/build, custom Caddy plugin build, HTTP/1.1 и HTTP/2 CONNECT smoke tests, installer smoke test в Ubuntu/systemd контейнере, Caddyfile validation, ShellCheck и Fail2ban regex checks.

## Установка

Интерактивный установщик запрашивает три DNS-имени: домен подключения, probe-домен и отдельный домен веб-панели. Все три должны иметь A/AAAA-записи на публичные IP сервера. Установщик проверяет DNS до установки пакетов, записывает домен панели в `/etc/naiveproxy/manager.env` и публикует панель по HTTPS через Caddy. Caddy автоматически получает TLS-сертификат для панели. Порты TCP 80 и 443 должны быть доступны извне; API и административный endpoint Caddy остаются привязаны к loopback.

Для неинтерактивной установки задайте `NAIVEPROXY_DOMAIN`, `NAIVEPROXY_PROBE_DOMAIN`, `NAIVEPROXY_PANEL_DOMAIN` и `NAIVEPROXY_SERVER_IPS`.

## Carrier modes

Each domain profile can expose one of the native NaïveProxy transports:

- \`https\` — TLS over TCP, using HTTP/2.
- \`quic\` — QUIC over UDP, using HTTP/3.
- \`both\` — the panel lets the user choose either connection URI.

Caddy is configured with HTTP/1.1, HTTP/2 and HTTP/3 support. The server must allow inbound TCP 80/443 and UDP 443. The selected mode controls the URI generated for that profile; it does not create a separate listener or firewall policy for each profile.

## Public upstreams

The manager can publish a local HTTP application under its own public hostname without changing the NaïveProxy transport:

- \`npmgr upstream-scan\` discovers local listening TCP ports and checks HTTP responses.
- \`npmgr upstream-add -hostname app.example.com -expected-ips 203.0.113.10\` opens a numbered port selector; enter \`r\` to rescan. You can pass \`-port 3000\` to select a port non-interactively.
- \`npmgr upstream-list\` lists configured routes.
- \`npmgr upstream-delete -id <ID>\` removes a route.

The public hostname must resolve through all A/AAAA records to the server IPs. Caddy then serves HTTPS and reverse-proxies requests to \`127.0.0.1:<port>\`. Only local HTTP listeners are eligible; the manager does not expose arbitrary remote hosts.

## API
Токен должен быть не короче 32 символов. API по умолчанию слушает loopback.
~~~sh
export NAIVEPROXY_ADMIN_TOKEN="$(openssl rand -hex 32)"
go run ./cmd/npmgr -db ./data/manager.db serve -listen 127.0.0.1:8787
~~~
Публично не выставляйте API напрямую.

## CLI
~~~sh
go run ./cmd/npmgr -db ./data/manager.db init-db
go run ./cmd/npmgr -db ./data/manager.db user-create -username alice
go run ./cmd/npmgr -db ./data/manager.db user-list
go run ./cmd/npmgr -db ./data/manager.db traffic-process
go run ./cmd/npmgr -db ./data/manager.db backup
go run ./cmd/npmgr -db ./data/manager.db backup-list
go run ./cmd/npmgr -db ./data/manager.db backup-delete -name naiveproxy-YYYYMMDD-HHMMSS.tar.gz.enc
# restore только после остановки naiveproxy-manager и naiveproxy-caddy
go run ./cmd/npmgr -db ./data/manager.db restore -file ./data/backups/backup.tar.gz.enc
~~~

## Проверки
~~~sh
go mod tidy
go vet ./...
go test ./...
go test -race ./...
go build ./cmd/npmgr
cd frontend && npm install && npm run typecheck && npm run build
~~~

## Резервные копии

Панель позволяет создавать и удалять архивы. В зашифрованный архив входят SQLite snapshot, master key, сертификаты, Caddy state, Caddyfile и traffic log. Отдельный ключ шифрования хранится в `/etc/naiveproxy/backup.key` и не входит в архив. Перед восстановлением команда проверяет архив, запрещает traversal/symlink entries, проверяет SQLite integrity и автоматически создаёт pre-restore backup, если текущая база и ключ доступны. Восстановление отказывается работать, пока запущен основной manager process; перед запуском команды остановите оба systemd-сервиса.

Новые архивы `.tar.gz.enc` шифруются AES-256-GCM блоками с аутентификацией каждого блока. Отдельный ключ находится в `/etc/naiveproxy/backup.key` (root:naiveproxy, 0640) и не включается в архив. Обязательно скопируйте этот файл в отдельное защищённое хранилище: без него зашифрованные резервные копии восстановить нельзя. Старые незашифрованные `.tar.gz` остаются доступны для совместимого восстановления.

## Безопасность
- Argon2id для хеширования паролей.
- AES-256-GCM для хранения proxy credentials.
- Ключ шифрования 32 байта, права 0600; при небезопасных правах приложение отказывается его использовать.
- Каталог данных ограничивается правами 0700.
- Административный API требует Bearer token.
- Caddy admin API привязывается к loopback.


## Service hardening

- Caddy and Manager run as the dedicated `naiveproxy` account.
- Manager API binds to `127.0.0.1:8787` and is never exposed directly. In the standard installer flow, Caddy publishes the web panel on the separate `NAIVEPROXY_PANEL_DOMAIN` over HTTPS; SSH tunneling is only a fallback when domain setup is intentionally skipped.
- Caddy admin API binds to `127.0.0.1:2019`.
- systemd units use filesystem, device, capability and privilege restrictions.
- Optional Fail2ban filters monitor failed proxy and admin authentication attempts.


## Установка для первого тестирования

Репозиторий приватный: клонируйте его с настроенным SSH-ключом или GitHub token. Установщик собирает локальный checkout, поэтому повторная авторизация GitHub от root не требуется.

На чистом Ubuntu/Debian сервере с systemd и свободными TCP 80/443 и UDP 443:

```sh
git clone --branch develop/core-user-manager https://github.com/get-rked/NaiveProxy.git
cd NaiveProxy
sudo bash install.sh
```

Установщик собирает Go backend, Caddy с локальным forwardproxy и web UI, устанавливает systemd units и Fail2ban. В стандартном режиме он запрашивает отдельный домен веб-панели, проверяет его DNS A/AAAA вместе с доменами подключения и probe, сохраняет домен в конфигурации Caddy и публикует панель с автоматическим HTTPS-сертификатом. Backend/API остаётся доступен только на `127.0.0.1:8787`; наружу публикуется только web UI через Caddy. Первая тестовая версия использует один Caddy-процесс с несколькими доменными профилями; управление несколькими независимыми Caddy-процессами пока не входит в эту сборку. SSH port forwarding нужен только если установка запущена с `NAIVEPROXY_SKIP_DOMAIN_SETUP=1`:

```sh
ssh -L 8787:127.0.0.1:8787 USER@SERVER
```

Откройте `http://127.0.0.1:8787` и используйте административный токен, показанный установщиком. После входа добавьте домен подключения, отдельный probe-домен, проверьте сертификат и создайте пользователя. До установки пакетов установщик запрашивает домен подключения, отдельный probe-домен и публичные IP сервера, затем проверяет все полученные DNS A/AAAA адреса и сообщает о несовпадениях (в том числе при включённом Cloudflare Proxy). Для двух доменов автоматически создаются отдельные статические сайты-заглушки; домен подключения принимает CONNECT, probe-домен обслуживает второй сайт. Перед тестированием реального клиента убедитесь, что TCP 80/443 и UDP 443 доступны, а DNS A/AAAA записи доменов указывают на нужный сервер.
