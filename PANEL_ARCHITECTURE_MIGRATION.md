# Panel architecture migration

## Source and architectural direction

The frontend and broad layered Go architecture were transplanted from `develop/core-user-manager` at source snapshot `d5d5cf16bc8aa97d8be7aeae885ba94e02188dc4`.

The reference product is not copied as a second runtime. Its standalone bearer-token authentication, SQLite proxy state, independent Caddy runtime, domain-profile CRUD, upstream publication and certificate assignment are intentionally not authoritative for this NaiveProxy installation.

## Active NaiveProxy architecture

The panel now follows an explicit delivery / application / domain separation:

- **Delivery:** `panel/routes.go`, HTTP handlers, session and CSRF middleware, and embedded React UI.
- **Application:** `panel/internal/application` owns user, client-export, connection and operation use cases. It validates manager operation contracts and returns typed results.
- **Domain contracts:** `panel/internal/domain` defines typed connection, client bundle and operation DTOs without HTTP or persistence dependencies.
- **Runtime adapter:** `panel/manager_client.go` implements the application manager port through the restricted Unix socket protocol. The protocol allowlist remains enforced in the adapter.
- **Privileged adapter:** `panel/cmd/manager-bridge` exposes only health, users, client exports, primary connection changes and operation status. Mutations call the fixed root-owned manager entrypoint using JSON on stdin.
- **System of record:** `naiveproxy-manager.sh` and its existing managed files remain authoritative for proxy settings, user credentials, Caddy configuration, client exports and transactions.

No SQLite database or second Caddy runtime is introduced into the active panel path.

## Product invariants

- Existing generated administrator base path and Argon2id credential record.
- HttpOnly, Secure, SameSite session cookie and CSRF protection.
- Panel process bound to loopback; public access only through the managed Caddy route.
- User changes only through the restricted manager bridge.
- Exactly one primary connection and one DNS name.
- HTTPS/HTTP2 and QUIC/HTTP3 changes only through the manager's validated transaction and rollback flow.
- DNS equality, Caddy validation, TLS checks, service health checks and client-bundle regeneration are performed by the root manager before a connection change succeeds.
- Client exports retain NaiveProxy and Shadowrocket formats and QR codes.

## Build and installation

The installer downloads one immutable `PANEL_SOURCE_REF`, builds the Vite UI into `panel/web/dist`, runs panel Go tests, and builds both the panel and manager-bridge binaries from that same source snapshot. It stages both binaries in the existing install/update transaction. The generated secret base path uses relative frontend asset and API URLs.

The embedded frontend is also committed to `panel/web/dist` for repository builds. CI verifies the Vite typecheck/build, isolated panel API tests, race tests, installer-pinned source archive build, shell syntax and manager regression suite.

## Completed in this migration branch

1. Transplanted the reference UI and layered source packages.
2. Adapted the UI to the NaiveProxy session API and the single-primary-connection product surface.
3. Added explicit typed domain DTOs and application use cases under `panel/internal`, with the Unix-socket manager client as the runtime port adapter.
4. Preserved the privileged root manager transaction for user and connection changes; no parallel database or runtime.
5. Wired installer compilation of frontend, panel and bridge from the same immutable source pin.
6. Added resilient operation polling across the Caddy restart window and corrected relative API routing under the secret base path.

## Remaining release validation

Before server rollout, the complete CI suite must pass on the final installer pin, followed by installation/update/rollback verification on a disposable Ubuntu server. Do not treat source compilation alone as proof of successful live server migration.
