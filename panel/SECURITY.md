# Panel security requirements

## Authentication and secret handling

- Administrator authentication uses Argon2id hashes with independent random salts. The installer provisions a 3072-bit RSA public key for OAEP/SHA-256 password recovery; the private key is root-owned, mode 0600, in the configuration directory. Only explicit root CLI recovery can decrypt the ciphertext, which is verified against the current Argon2id hash. No HTTP endpoint exposes it. Existing hash-only accounts cannot be recovered until rotated. Protect backups containing the key and ciphertext as credentials.
- The auth file must be a regular, non-symlink file and must not be world-readable. Production installation stores it in a dedicated auth subdirectory owned by the unprivileged panel service account (directory mode 0700, file mode 0600). The sanitized status snapshot is separate, root-owned, and readable only by the panel group.
- The random base path is routing obscurity only; it is not an authentication factor. Every dashboard and API route still requires a valid session.
- Session cookies are HttpOnly, Secure, and SameSite=Strict. Session IDs and CSRF tokens are generated from cryptographic randomness. Mutating requests require the CSRF header.
- Login attempts are throttled per client IP, and concurrent Argon2id operations are bounded to protect memory. The panel trusts only `X-Real-IP`, which the managed Caddy route explicitly overwrites from the connection address; arbitrary `X-Forwarded-For` values are ignored.
- Password changes require the current password, rotate the Argon2id salt/hash, and invalidate all sessions.
- Never log passwords, hashes, session identifiers, CSRF tokens, client links, private keys, or probe secrets.

## Current storage and SQL-injection posture

The panel uses Go's standard library for HTTP and JSON and reads only the generated `panel-status.json` summary. The panel service account cannot read `settings.json`, `users.tsv`, the Caddyfile, or TLS private keys. It does not open a SQL database or execute SQL statements. Adding a database solely for this panel is intentionally avoided.

Any future SQL-backed feature MUST use parameterized statements for every value, strict allowlists for identifiers, least-privilege credentials, transactions for multi-step writes, and injection tests for every query-backed endpoint.

## Other safeguards

- Bind the HTTP listener only to loopback. Caddy is the only public entry point.
- Use DOM `textContent`, not `innerHTML`, for API-provided values.
- Keep response bodies and request bodies bounded, set security headers, and avoid returning full configuration files.
- Keep panel API and UI changes separate from NaiveProxy transport logic.
