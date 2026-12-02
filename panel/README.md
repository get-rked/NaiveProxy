# NaiveProxy management panel

The panel is a separate Go process and must remain bound to loopback. It reads only a sanitized status snapshot in its state directory; it cannot read proxy settings, user credentials, or the Caddyfile. Caddy is the only public entry point and forwards requests through the secret base path over HTTPS.

## Build and run locally

```sh
cd panel
go mod tidy
go test ./...
go build -o ../build/naiveproxy-panel .
```

Create the first administrator once:

```sh
sudo ./build/naiveproxy-panel -init-admin -auth-file /opt/NaiveProxy/panel-data/auth/panel-auth.json
```

The command writes an Argon2id password hash and a random base path, then prints the initial login, password, and base path as JSON. Treat the output as a one-time secret. The password itself is not stored. Do not run initialization again over an existing auth file.

Run the service only on loopback:

```sh
sudo ./build/naiveproxy-panel -listen 127.0.0.1:8787 -status-file /opt/NaiveProxy/panel-data/panel-status.json -auth-file /opt/NaiveProxy/panel-data/auth/panel-auth.json
```

The installer runs the process as a dedicated `naiveproxy-panel` account. Caddy is the only public entry point; never expose this listener directly to the Internet.

## Security behaviour

- Argon2id password hashing with a random salt.
- Random, in-memory 12-hour sessions; session cookies are HttpOnly, Secure, and SameSite=Strict.
- CSRF token required for logout and credential changes.
- Login attempt throttling by client IP.
- Authenticated dashboard and status API; only the login page and its static assets are public.
- Admin login and password can be changed from the dashboard. Credential rotation invalidates all existing sessions.
- The panel reads only the generated `panel-status.json` summary. Its service account cannot read raw settings, the proxy user list, Caddyfile credentials, or TLS private keys.
