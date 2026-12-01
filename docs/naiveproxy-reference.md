# NaiveProxy reference migration

## Reference implementation

The transport reference for this branch is the NaiveProxy wizard in
[RustForNew/xray-server-wizard](https://github.com/RustForNew/xray-server-wizard/tree/main/NaiveProxy).
Its pinned forward-proxy implementation is
[klzgrad/forwardproxy at d62c80d3dd2c706b6b87579844d2397bddd18317](https://github.com/klzgrad/forwardproxy/tree/d62c80d3dd2c706b6b87579844d2397bddd18317).

The reference wizard builds Caddy with the forwardproxy module and validates
its generated Caddyfile before applying it. This project keeps its existing
management plane instead of replacing it with a second standalone wizard:

- Go API and React management panel;
- SQLite user/domain/TLS state;
- per-user credentials, expiry and traffic quotas;
- multi-domain SNI profiles and certificate assignment;
- Shadowrocket and NaiveProxy/sing-box link and QR generation;
- encrypted backups and the existing systemd deployment.

## Transport behavior being aligned

The local forwardproxy fork retains project-specific ACL, traffic-accounting,
quota and UDP-over-TCP extensions. Its ordinary CONNECT data path is being
aligned with the reference implementation:

1. HTTP/2 and HTTP/3 CONNECT is acknowledged and flushed before the target
   connection is dialed (NaiveProxy fast-open behavior).
2. Client-to-target and target-to-client streams are independent. Completion
   of the response direction must not prematurely close the upload direction
   or block the handler waiting for an unrelated half-close.
3. NaiveProxy padding negotiation and framing remain enabled around the
   bidirectional stream.

The project ACL defaults remain fail-closed for private, loopback, link-local,
CGNAT, metadata, documentation and multicast destinations. The default target
ports remain TCP 80 and 443. Project-specific UDP-over-TCP handling continues
to apply the same destination ACL checks.

## Validation policy for this branch

GitHub Actions are intentionally not used for per-commit checks on this
branch. Changes should first receive focused local syntax/unit/integration
checks. A single consolidated GitHub Actions run should be requested only
after the migration reaches a coherent checkpoint and the maintainer approves
the run.
