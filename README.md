# NaiveProxy Manager

Автономный менеджер NaiveProxy для Linux.

## Принятая архитектура
- Развёртывание: native Linux + systemd.
- Runtime: Caddy с модулем `github.com/caddyserver/forwardproxy`.
- Backend: Go; frontend: React + TypeScript + Ant Design; DB: SQLite.
- TLS: автоматическое управление Caddy/ACME.
- Self-SNI и дополнительные экземпляры будут реализованы следующими этапами.

> Важно: upstream-модуль Caddy forwardproxy помечен авторами как экспериментальный. Не используйте его как единственный канал связи для задач, где отказ или обнаружение могут угрожать безопасности. Перед реальным развёртыванием обязательно проверяйте совместимость конкретных клиентов и сетей.

## Реализовано
- Core: приложение Go, SQLite, миграция схемы.
- User Manager core: CRUD сервис, Argon2id, CLI-команды, тесты.
- Caddy runtime core: безопасная генерация Caddyfile, команды validate/reload.
- Web UI shell: начальная React-панель.
- CI: Go vet, Go tests, race detector, Go build, frontend typecheck/build и сборка Caddy с forwardproxy для проверки конфигурации.

## В разработке
- Persistent Instance Manager и systemd units.
- TLS/Self-SNI manager.
- Traffic accounting.
- Authenticated HTTP API и полноценный User Manager UI.
- Security hardening, backup/restore и installer.

## Разработка
```sh
go test ./...
go test -race ./...
go vet ./...
go build ./cmd/npmgr
cd frontend && npm install && npm run typecheck && npm run build
```

## Безопасность
- Пароли пользователей хешируются Argon2id.
- SQL-запросы параметризованы.
- Caddyfile генерируется только после проверки доменов, портов и credentials.
- Caddy admin API привязывается к loopback.
- Не передавайте production-пароли через аргументы командной строки.
