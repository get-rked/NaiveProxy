# NaiveProxy Manager

Автономный менеджер NaiveProxy для Linux. Установщик настраивает отдельный публичный домен веб-панели через Caddy reverse proxy и автоматически получает для него TLS-сертификат.

## Архитектура
- Native Linux + systemd.
- Caddy v2.11.9 с xcaddy v0.4.7 и локальным модулем github.com/caddyserver/forwardproxy.
- Go backend, React + TypeScript + Ant Design, SQLite.
- TLS через Caddy ACME; поддерживается импорт custom PEM certificate/key с проверкой SAN, срока и соответствия пары.

Важно: модуль прокси имеет экспериментальный статус. Перед использованием проверьте совместимость клиентов и не полагайтесь на него как на единственный канал для критически важных задач.

## Реализовано
- Core, SQLite migrations и проверка целостности базы.
- Один управляемый Caddy runtime с несколькими доменными профилями; Caddyfile generator, validate и reload.
- Self-SNI доменные профили с проверкой DNS A/AAAA и ожидаемых IP.
- Два отдельных статических сайта-заглушки: обычные HTTPS-запросы к домену подключения показывают первый сайт, probe-домен обслуживает второй; CONNECT разрешён только на домене подключения.
- TLS Manager: Caddy ACME и импорт PEM certificate/key с проверкой SAN, срока действия и соответствия пары.
- User Manager: CRUD, Argon2id, AES-256-GCM ciphertext, редактирование срока действия, traffic limits, завершение активных туннелей при достижении лимита и защищённая генерация персональных NaiveProxy-ссылок.
- HTTP API с логином, паролем и сессионной HttpOnly-cookie; web UI.
- CLI с вводом пароля без отображения символов.
- Зашифрованные резервные копии базы, master key, сертификатов, Caddy state, Caddyfile и traffic log; аутентификация блоков и безопасное восстановление с предварительной копией.
- systemd hardening и Fail2ban filters.
- CI: проверка Bash-синтаксиса, ShellCheck, Fail2ban filters и установка в одноразовой Ubuntu/systemd-среде.

## Установка

Интерактивный установщик запрашивает ровно два DNS-имени: домен подключения и отдельный probe-домен. Обе записи A/AAAA должны указывать на публичные IP сервера. Веб-панель публикуется на первом домене подключения по случайному BasePath вида `/p-<48 hex-символов>`; третий DNS-домен не нужен. BasePath генерируется криптографически стойким генератором, сохраняется в `/etc/naiveproxy/manager.env` и не меняется при обновлении. Caddy автоматически получает TLS-сертификат для домена подключения. Порты TCP 80 и 443 должны быть доступны извне; API и административный endpoint Caddy остаются привязаны к loopback. При установке и обновлении скрипт добавляет разрешающие правила для TCP 80/443 и UDP 443 в уже активный UFW или firewalld и проверяет их. Неактивный firewall автоматически не включается, чтобы не заблокировать SSH и другие сервисы; неизвестные правила nftables/iptables не перезаписываются. Если активного UFW/firewalld нет, установщик выводит предупреждение. Правила облачного firewall/security group у провайдера нужно настроить отдельно. TCP 8787 и TCP 2019 наружу не открываются.

Для неинтерактивной установки задайте `NAIVEPROXY_DOMAIN` и `NAIVEPROXY_PROBE_DOMAIN`: установщик автоматически определит публичные IPv4/IPv6 адреса сервера через внешние IP-check сервисы. Если сервер находится за NAT или исходящий IP отличается от входящего адреса, можно явно задать `NAIVEPROXY_SERVER_IPS` (через запятую или пробел). `NAIVEPROXY_PANEL_BASE_PATH` можно не задавать: установщик создаст и сохранит случайное значение автоматически. Для повторной установки можно передать ранее сохранённый BasePath.

## Carrier modes

Each domain profile can expose one of the native NaïveProxy transports:

- \`https\` — TLS over TCP, using HTTP/2.
- \`quic\` — QUIC over UDP, using HTTP/3.
- \`both\` — the panel lets the user choose either connection URI.

Caddy is configured with HTTP/1.1, HTTP/2 and HTTP/3 support. The server must allow inbound TCP 80/443 and UDP 443. The selected mode controls the URI generated for that profile; it does not create a separate listener or firewall policy for each profile.

## Client link formats

The user connection dialog provides separate exports for different client parsers:

- **NaiveProxy / sing-box** — the native `naive+https://` or `naive+quic://` URI. The QR code in this mode contains that exact URI. The sing-box JSON export is generated separately from the same connection credentials.
- **Shadowrocket** — the app's native HTTPS-proxy share URI: `https://<base64url(username:password@host:443)>?remarks=<username>`. Credentials are URL-safe Base64 encoded without padding. This export is available only for HTTPS / HTTP/2 profiles; it is not the `naive+https://` URI and it is not a sing-box JSON document. The QR code contains the Shadowrocket URI.

Do not scan a sing-box JSON QR code as if it were a Shadowrocket server link, or import the NaiveProxy URI into Shadowrocket's subscription parser. Select the matching client format before copying or scanning.

## UDP application traffic

The generated sing-box profile enables SagerNet UDP-over-TCP protocol v2 for the Naive outbound. The forward-proxy handler recognizes the reserved `sp.v2.udp-over-tcp.arpa:0` CONNECT target and relays framed UDP datagrams after authenticating the outer NaiveProxy connection. Each UDP destination is checked against the proxy ACL; private, loopback, link-local and other reserved ranges remain blocked. UDP destination ports are not restricted to the proxy's TCP CONNECT port list.

Use sing-box 1.13.0 or newer with Naive outbound UDP-over-TCP support. This is UDP carried inside the authenticated Naive stream, not native UDP application proxying over QUIC. The `quic` carrier setting still selects HTTP/3 for the Naive connection itself. UDP-over-TCP adds framing and head-of-line blocking compared with native UDP, so latency-sensitive applications may perform worse.

## Public upstreams

The manager can publish a local HTTP application under its own public hostname without changing the NaïveProxy transport:

- \`npmgr upstream-scan\` discovers local listening TCP ports and checks HTTP responses.
- \`npmgr upstream-add -hostname app.example.com -expected-ips 203.0.113.10\` opens a numbered port selector; enter \`r\` to rescan. You can pass \`-port 3000\` to select a port non-interactively.
- \`npmgr upstream-list\` lists configured routes.
- \`npmgr upstream-delete -id <ID>\` removes a route.

The public hostname must resolve through all A/AAAA records to the server IPs. Caddy then serves HTTPS and reverse-proxies requests to \`127.0.0.1:<port>\`. Only local HTTP listeners are eligible; the manager does not expose arbitrary remote hosts.

## API
Административная панель использует логин и пароль, созданные установщиком. API по умолчанию слушает loopback; после входа сервер выдаёт временную сессию в HttpOnly, Secure, SameSite=Strict cookie на 12 часов. Сессии сбрасываются при перезапуске менеджера. Публично не выставляйте API напрямую.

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

## Проверка установщика

В проекте оставлены только проверки, необходимые для сопровождения установщика и проверки установки на чистой системе. Старые модульные и транспортные тесты удалены.

~~~sh
bash -n install.sh scripts/manage.sh scripts/ci-install-smoke.sh scripts/install-transaction.sh scripts/domain-precheck.sh scripts/detect-server-ips.sh scripts/configure-firewall.sh scripts/build-caddy.sh scripts/remove-fail2ban-rules.sh scripts/diagnose-protocols.sh
shellcheck install.sh scripts/manage.sh scripts/ci-install-smoke.sh scripts/install-transaction.sh scripts/domain-precheck.sh scripts/detect-server-ips.sh scripts/configure-firewall.sh scripts/build-caddy.sh scripts/remove-fail2ban-rules.sh scripts/diagnose-protocols.sh
bash scripts/ci-install-smoke.sh
~~~

## Резервные копии

Панель позволяет создавать и удалять архивы. В зашифрованный архив входят SQLite snapshot, master key, сертификаты, Caddy state, Caddyfile и traffic log. Отдельный ключ шифрования хранится в `/etc/naiveproxy/backup.key` и не входит в архив. Перед восстановлением команда проверяет архив, запрещает traversal/symlink entries, проверяет SQLite integrity и автоматически создаёт pre-restore backup, если текущая база и ключ доступны. Восстановление отказывается работать, пока запущен основной manager process; перед запуском команды остановите оба systemd-сервиса.

Новые архивы `.tar.gz.enc` шифруются AES-256-GCM блоками с аутентификацией каждого блока. Отдельный ключ находится в `/etc/naiveproxy/backup.key` (root:naiveproxy, 0640) и не включается в архив. Обязательно скопируйте этот файл в отдельное защищённое хранилище: без него зашифрованные резервные копии восстановить нельзя. Старые незашифрованные `.tar.gz` остаются доступны для совместимого восстановления.

## Безопасность
- Argon2id для хеширования паролей.
- AES-256-GCM для хранения proxy credentials.
- Ключ шифрования 32 байта, права 0600; при небезопасных правах приложение отказывается его использовать.
- Каталог данных ограничивается правами 0700.
- Административный API требует действующую сессию; пароль панели хранится в root-only `/etc/naiveproxy/manager.env`.
- Caddy admin API привязывается к loopback.


## Service hardening

- Caddy and Manager run as the dedicated `naiveproxy` account.
- Manager API binds to `127.0.0.1:8787` and is never exposed directly. Caddy publishes the web panel on the connection hostname under a generated secret BasePath over HTTPS; CONNECT requests on the same hostname continue to the forward proxy.
- Caddy admin API binds to `127.0.0.1:2019`.
- systemd units use filesystem, device, capability and privilege restrictions.
- Optional Fail2ban filters monitor failed proxy and admin authentication attempts.


## Установка для первого тестирования

Репозиторий приватный. Для установки через `curl` нужен GitHub Personal Access Token (fine-grained token с правом Contents: read для этого репозитория). Не вставляйте токен непосредственно в URL или командную строку.

На чистом Ubuntu/Debian сервере с systemd и свободными TCP 80/443 и UDP 443 выполните:

```bash
read -rsp "GitHub token: " GITHUB_TOKEN; echo
export GITHUB_TOKEN
set -o pipefail
curl -fsSL --config <(printf 'header = "Authorization: Bearer %s"\\n' "$GITHUB_TOKEN") \
  -H 'Accept: application/vnd.github.raw' \
  'https://api.github.com/repos/get-rked/NaiveProxy/contents/install.sh?ref=rewrite/bash-wizard-panel' \
  | sudo --preserve-env=GITHUB_TOKEN bash
unset GITHUB_TOKEN
```

Команда загружает bootstrap-скрипт через GitHub API, а он сам получает остальные исходники по HTTPS. Токен передаётся Git через временный askpass-helper, не записывается в URL или Git config и удаляется после клонирования. Создайте токен с минимальным доступом только на чтение Contents; после установки его можно отозвать.

Сборка, бинарные файлы, web UI, кэш Caddy и данные размещаются в `/opt/NaiveProxy/`; конфигурация служб и секреты остаются в стандартном `/etc/naiveproxy/`. После установки команда `sudo get-naiveproxy` открывает главное меню из двух пунктов: `Установка / обновление` и `Выход`. Команда `sudo get-naiveproxy --services` открывает меню обслуживания: пользователи, диагностика, резервные копии, восстановление и удаление. Удаление требует явного подтверждения `DELETE`; системные пакеты, Go и Node.js остаются нетронутыми.

Установщик собирает Go backend, Caddy с локальным forwardproxy и web UI, устанавливает systemd units и Fail2ban. В стандартном режиме он запрашивает только домен подключения и probe-домен, проверяет DNS A/AAAA обоих имён и публикует панель на домене подключения под случайным BasePath с автоматическим HTTPS-сертификатом.

```sh
ssh -L 8787:127.0.0.1:8787 USER@SERVER
```

Откройте URL веб-панели, показанный установщиком (домен подключения + секретный BasePath), и используйте логин и пароль панели, показанные установщиком. Пароль показывается при первой установке; при обновлении существующие учётные данные сохраняются.
