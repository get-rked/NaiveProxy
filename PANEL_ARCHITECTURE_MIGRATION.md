# Panel architecture migration

## Direction

The panel from `develop/core-user-manager` is the new UI and architecture baseline. Its frontend and layered Go application packages have been transplanted into this branch as a whole. NaiveProxy-specific runtime, installation, security and connection behavior are then adapted to that baseline; the old panel implementation is not the design source.

## Transplanted source

Reference snapshot: `d5d5cf16bc8aa97d8be7aeae885ba94e02188dc4`.

Transferred in the initial migration commit:
- original React/Ant Design application and styling;
- Go API and application composition;
- typed user, domain, TLS, traffic, backup and upstream service packages;
- persistence, secret-store and Caddy application layers;
- the reference build and module metadata.

## NaiveProxy integration boundaries

The active product remains NaiveProxy. The integrated panel must use:
- the existing administrator base path and generated administrator credentials;
- HttpOnly session cookie authentication and CSRF protection;
- the privileged Unix-socket manager bridge for user and connection mutations;
- the existing Caddy/forwardproxy runtime and installer-owned configuration;
- one primary connection, with selectable HTTPS/HTTP2 or QUIC/HTTP3 transport;
- one DNS name for the primary connection and live TLS diagnostics;
- the existing NaiveProxy and Shadowrocket link/QR export behavior.

The reference branch's bearer-token authentication and SQLite-backed proxy state are not retained as runtime authorities. Its service boundaries and UI organization are the starting point; runtime adapters must preserve the NaiveProxy manager bridge and installed state.

## Current integration status

1. Reference frontend and Go architecture copied into the migration branch.
2. Reference UI adapted to the NaiveProxy session API and the single-connection product surface.
3. Remaining: wire the installer to build and embed the transplanted frontend; complete backend service-boundary adaptation; verify install/update transaction behavior and run consolidated regression checks.

Do not switch the installer source pin until the adapted frontend and embedded panel build have passed CI.
