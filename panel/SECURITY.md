# Panel security requirements

## Current storage and SQL-injection posture

The panel currently uses Go's standard library and reads the existing JSON and TSV configuration files. It does not open a SQL database, execute SQL statements, or interpolate user-controlled values into queries. Consequently, there is no SQL execution surface in this milestone; adding a database solely for the panel is intentionally avoided.

The API test suite includes SQL-injection-shaped input (for example, a quote, statement terminator, and `DROP TABLE`) and verifies that it remains inert data. It also verifies that credentials and the `privacy.probe_secret` field are not disclosed.

## Mandatory rules if a database is introduced

Any future SQL-backed feature MUST:

1. Use parameterized statements / prepared statements for every value (`?`, `$1`, or the driver's equivalent); never concatenate or format untrusted values into SQL.
2. Never accept table names, column names, sort expressions, or SQL fragments directly from a request. Map any selectable identifier through a strict server-side allowlist.
3. Use least-privilege database credentials and transactions for multi-step writes.
4. Add tests for quote, comment, boolean, UNION, stacked-statement, and encoding payloads against every query-backed endpoint.
5. Keep schema migrations separate from request handling and review the selected driver's security and maintenance status.

Escaping or filtering input is not a substitute for parameterization.

## Other safeguards

- Bind the HTTP listener only to loopback until authentication and CSRF protections are implemented.
- Do not expose credentials, client links, private keys, or probe secrets in API responses or logs.
- Keep output encoded as JSON and render API values with DOM `textContent`, not `innerHTML`.
