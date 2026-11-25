# NaiveProxy Manager

Автономный менеджер NaiveProxy для Linux.

## Архитектура
- Native Linux + systemd.
- Caddy с модулем github.com/caddyserver/forwardproxy.
- Go backend, React + TypeScript + Ant Design, SQLite.
- TLS через Caddy ACME; поддерживается импорт custom PEM certificate/key с проверкой SAN, срока и соответствия пары.

Важно: upstream forwardproxy помечен авторами как экспериментальный. Проверяйте совместимость клиентов и не полагайтесь на него как на единственный канал для критически важных задач.

## Реализовано
- Core и SQLite migrations.
- Caddyfile generator, Caddy validate/reload.
- User Manager: CRUD, Argon2id, AES-256-GCM ciphertext, expiry, traffic limits.
- HTTP API с Bearer token.
- CLI с вводом пароля без отображения символов.
- CI: Go vet, tests, race, build, frontend build, Caddy plugin build и Caddyfile validation.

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
~~~

## Проверки
~~~sh
go vet ./...
go test ./...
go test -race ./...
go build ./cmd/npmgr
cd frontend && npm install && npm run typecheck && npm run build
~~~

## Безопасность
- Argon2id для хеширования паролей.
- AES-256-GCM для хранения proxy credentials.
- Ключ шифрования 32 байта, права 0600; при небезопасных правах приложение отказывается его использовать.
- Каталог данных ограничивается правами 0700.
- Административный API требует Bearer token.
- Caddy admin API привязывается к loopback.


## Service hardening

- Caddy and Manager run as the dedicated `naiveproxy` account.
- API binds to `127.0.0.1:8787`; use an SSH tunnel for remote panel access.
- Caddy admin API binds to `127.0.0.1:2019`.
- systemd units use filesystem, device, capability and privilege restrictions.
- Optional Fail2ban filters monitor failed proxy and admin authentication attempts.


## Установка для первого тестирования

На чистом Ubuntu/Debian сервере с systemd и свободными TCP 80/443 и UDP 443:

```sh
git clone --branch develop/core-user-manager https://github.com/get-rked/NaiveProxy.git
cd NaiveProxy
sudo bash install.sh
```

Установщик собирает Go backend, Caddy с локальным forwardproxy, web UI, устанавливает systemd units и Fail2ban. Панель слушает только loopback; для удалённого доступа используйте SSH port forwarding:

```sh
ssh -L 8787:127.0.0.1:8787 USER@SERVER
```

Откройте `http://127.0.0.1:8787` и используйте административный токен, показанный установщиком. После входа добавьте домен подключения, отдельный probe-домен и пользователя.
