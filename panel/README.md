# Local read-only panel API

This first panel milestone is deliberately separate from the NaiveProxy data plane.

## Build and run

```sh
cd panel
go test ./...
mkdir -p ../build
go build -o ../build/naiveproxy-panel .
sudo ../build/naiveproxy-panel -listen 127.0.0.1:8787 -config-dir /opt/NaiveProxy/config
```

The listener rejects non-loopback addresses. The API currently exposes only:

- `GET /api/health`: process health.
- `GET /api/status`: domain, probe domain, transport flag, configured user count, and the Caddy service state.

No usernames, passwords, client links, private keys, or configuration file contents are returned. The endpoint does not modify files or restart services. Do not publish this API through a reverse proxy yet; authentication and CSRF protection are a later milestone.
