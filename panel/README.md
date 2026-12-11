# NaiveProxy management panel

The panel is a separate Go process and must remain bound to loopback. It reads only a sanitized status snapshot in its state directory; it cannot read proxy settings, user credentials, or the Caddyfile. Caddy is the only public entry point and forwards requests through the secret base path over HTTPS.

## Build and run locally

```sh
cd panel
go mod tidy
go test ./...
mkdir -p "$HOME/.local/state/naiveproxy-panel/auth"
chmod 0700 "$HOME/.local/state/naiveproxy-panel/auth"
go build -o ../build/naiveproxy-panel .
../build/naiveproxy-panel -init-admin -auth-file "$HOME/.local/state/naiveproxy-panel/auth/panel-auth.json"
../build/naiveproxy-panel -listen 127.0.0.1:8787 -status-file "$HOME/.local/state/naiveproxy-panel/panel-status.json" -auth-file "$HOME/.local/state/naiveproxy-panel/auth/panel-auth.json"
```

The initialization command writes an Argon2id password hash and a random base path, then prints the initial login, password, and base path as JSON. Treat the output as a one-time secret. The password is never stored in plaintext. When the installer provisions a root-only recovery key, the auth record also contains RSA-OAEP/SHA-256 ciphertext, recoverable only with the private key. Existing hash-only accounts remain unchanged until the next password rotation. Do not run initialization again over an existing auth file.

The production installer creates the dedicated naiveproxy-panel account, state directories, permissions, systemd unit, and Caddy route. Caddy is the only public entry point; never expose this listener directly to the Internet.

## Security behaviour

- Argon2id password hashing with a random salt and bounded concurrent hash work.
- Random, in-memory 12-hour sessions; session cookies are HttpOnly, Secure, and SameSite=Strict, scoped to the secret base path.
- CSRF token required for logout and credential changes.
- Login attempt throttling by the client IP explicitly forwarded by the managed Caddy route.
- Authenticated dashboard and status API; only the login page and its static assets are public.
- Admin login and password can be changed from the dashboard. Credential rotation invalidates all existing sessions.
- The panel reads only the generated panel-status.json summary. Its service account cannot read raw settings, the proxy user list, Caddyfile credentials, or TLS private keys.
