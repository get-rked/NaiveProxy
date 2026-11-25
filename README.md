# NaiveProxy Manager

Автономный менеджер NaiveProxy для Linux.

## Архитектура
- Instances: hybrid — Primary и дополнительные изолированные экземпляры.
- Routing/TLS: Caddy, без обязательного Nginx.
- Deployment: native Linux + systemd.
- Backend: Go. Frontend: React + TypeScript + Ant Design. Database: SQLite.

## Статус
| Модуль | Состояние |
|---|---|
| Core / SQLite | Начальная реализация |
| CLI | Начальная реализация |
| Web UI shell | Начальная реализация |
| Naive-compatible runtime | Не реализован |
| Instance Manager | Не реализован |
| User Manager | Начальная реализация |

## Требования
Go 1.23+, Node.js 22+, npm.

## Разработка
```sh
go test ./...
go vet ./...
go build ./cmd/npmgr
cd frontend && npm install && npm run typecheck && npm run build
```

## CLI
```sh
go run ./cmd/npmgr -db ./data/manager.db init-db
go run ./cmd/npmgr -db ./data/manager.db user-create -username alice -password 'use-a-long-unique-password'
go run ./cmd/npmgr -db ./data/manager.db user-list
```

Не используйте пароль в аргументах командной строки на рабочем сервере: они могут быть видны в списке процессов и истории shell. До production-использования будет добавлен защищённый интерактивный ввод.

## Безопасность
- Пароли хешируются Argon2id.
- SQL-запросы параметризованы.
- SQLite WAL и foreign keys включены.
- Пароли не возвращаются в списках пользователей.
- Runtime и публичные endpoint пока не входят в этот каркас.

Лицензия: см. LICENSE.
