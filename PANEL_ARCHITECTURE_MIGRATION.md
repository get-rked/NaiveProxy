# Panel architecture migration

## Goal

Adapt the layered architecture from `develop/core-user-manager` to the current NaiveProxy runtime without importing the other branch's proxy lifecycle or replacing the current installer, Caddy build, forwardproxy module, configuration format, or privileged manager bridge.

## Compatibility boundaries

The current branch remains authoritative for:
- Caddy and embedded forwardproxy build and runtime configuration;
- the single primary proxy connection and its HTTPS/HTTP2 or HTTP3 transport setting;
- the existing installer state, generated administrator base path, and encrypted-at-rest administrator credentials;
- the Unix-socket manager bridge and its allow-listed operations;
- client link and QR generation.

The reference branch contributes architectural patterns, not drop-in runtime code:
- explicit application/service boundaries;
- typed domain models and request/response DTOs;
- isolated persistence and configuration adapters;
- API handlers that delegate to services;
- frontend API client, typed models, reusable layout, and page-level components.

## Implemented structure

```text
panel/
  auth.go               # current session, CSRF and credential implementation (preserved)
  routes.go             # HTTP routing and middleware composition
  services.go           # use cases backed by the existing manager bridge
  manager_client.go     # adapter around the existing Unix-socket bridge client
  connection_diagnostics.go # TLS diagnostics use case
  web/                  # embedded frontend distribution and login assets
frontend/src/
  app/                  # application shell, navigation and route selection
  api/                  # same-origin API client, CSRF and operation polling
  features/
    overview/
    users/
    connections/
    settings/
  shared/                # typed models and reusable UI components
```

The target is incremental: no second database or parallel proxy configuration is introduced merely to imitate the reference branch. Persistence remains with the existing installer/configuration and manager bridge until a separately reviewed migration can preserve existing installations.

## API mapping

| Reference architecture | Current NaiveProxy adapter |
| --- | --- |
| `/api/v1/users` service operations | authenticated `/api/users` and manager bridge `users.*` |
| domain profile CRUD | one primary connection via `/api/connections` and `connection.update` |
| Caddy runtime manager | existing installed Caddy service and manager bridge |
| TLS certificate inventory/assignment | current connection TLS diagnostics; no second certificate store |
| bearer-token API authentication | existing HttpOnly session cookie + CSRF protection |
| SQLite-backed state | current installer-owned state and bridge-managed files |

## Migration sequence

1. Establish typed frontend API contracts against the current endpoints and split the frontend into app shell, API client, feature pages, and shared components.
2. Extract current HTTP handlers into API routing/DTO files without changing paths, auth middleware, or bridge operation names.
3. Add typed service/use-case adapters that validate operation contracts and call the existing manager bridge. Keep privileged operations behind the bridge.
4. Split TLS diagnostics, embedded page handlers, shared response models, route registration, and security middleware into focused files while preserving endpoint behavior.\n5. Port only reference-branch capabilities that have a direct equivalent in the current single-connection product.
6. Add compatibility and regression tests, then run one consolidated CI validation.

## Explicit non-goals

- Do not merge `develop/core-user-manager` wholesale.
- Do not introduce multi-domain profiles, public upstreams, custom certificate assignment, traffic quotas, or SQLite migrations unless the product requirements are deliberately changed.
- Do not bypass the manager bridge or move privileged file/systemd/Caddy operations into the unprivileged panel process.
- Do not change administrator credentials, base path, existing users, or proxy transport as part of the architecture migration.

## Installer and update integration

The installer pins the panel release to immutable source commit `7bfcc68697232710d03d783c77e27fe8308fb0df`. Both interactive installation/update and non-interactive manifest application build the panel and manager bridge from that exact snapshot, run the Go tests, and replace the binaries inside the existing installation transaction.

The panel authentication state is deliberately not regenerated during an update. The existing auth file (administrator login/password hash, sessions' signing state and secret base path) is copied into the candidate unchanged; the transaction snapshots the panel state and restores it on failure. Proxy settings, users, Caddy configuration, certificate storage, and client exports remain under the existing installer transaction and are not migrated to a second store.

Configuration-only changes made through the manager continue to stage the already installed panel binaries; they do not trigger a needless panel rebuild. The dedicated install/update paths are the paths that advance the pinned panel release.
