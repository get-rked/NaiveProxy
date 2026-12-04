# NaiveProxy

NaiveProxy is installed and maintained by `naiveproxy-manager.sh`. The installer continues to own Caddy/forwardproxy builds, systemd setup, firewall rules, TLS bootstrap, backups and transactional update/rollback.

## Web panel

The React panel is served by the unified Go manager in `cmd/npmgr`. Its API and application services live under `internal/`; SQLite is the source of truth for users, domain profiles, traffic accounting, TLS assignments and upstreams.

On first installation, the installer passes the initial configuration and accounts to the Go manager through short-lived, permission-restricted files. The manager validates and writes them to SQLite in one transaction. No persistent `settings.json` or `users.tsv` files are created. Every subsequent update uses SQLite as its only source of truth.

The manager re-renders the existing NaiveProxy Caddy configuration and controls the already-installed Caddy service. It does not install a second proxy runtime. The panel API binds to loopback and is published through the existing Caddy listener under a random `p-<48 hex chars>` path. The administrative bearer token is shown once; only its SHA-256 verifier is stored on disk.

## Development

- `make test` — Go tests
- `make build` — build `cmd/npmgr`
- `make frontend-check` — type-check and build the React interface
- `make check` — formatting, vet, tests and build

The installer pins an immutable source commit for reproducible manager and frontend builds. GitHub Actions build verification is manual to avoid spending CI minutes on every intermediate change.
