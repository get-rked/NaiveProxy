# Forward Proxy module provenance

This directory contains the Caddy forward proxy module from
[klzgrad/forwardproxy](https://github.com/klzgrad/forwardproxy), pinned to
upstream commit:

`d62c80d3dd2c706b6b87579844d2397bddd18317`

The module remains at its upstream Go module path,
`github.com/caddyserver/forwardproxy`, so the Caddy module ID and imports
remain compatible. The installer uses xcaddy's local replacement syntax and
builds from this checked-in directory; it does not fetch the fork at build time.

The upstream Apache License 2.0 is retained in [LICENSE](LICENSE), and the
source copyright/license notices are preserved. The only production metadata
adaptation is the Caddy dependency pin in `go.mod`, aligned to the project's
Caddy core version `v2.11.4`.

The upstream test files and fixtures are retained. The vendored source should
be treated as experimental, consistent with the upstream project's warning.
