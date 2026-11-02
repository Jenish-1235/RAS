# server

The HTTP server: health check and the embedded dashboard today; the API and MCP endpoint will mount here. Layer: surface.

## Owns
- `Run`: serves until the context is cancelled, then shuts down with its own deadline.
- Routing, including the dashboard's fallback to `index.html` for client-side routes.

## Rules
- Every server timeout is set (read header, read, write, idle). A slow client can't hold a connection open.
- Every response carries the security headers in `headers.go`. The Content Security Policy allows only the dashboard's own bundled files, so an outside script, style or font is blocked by design.
- HSTS is not set here. RAS serves plain HTTP behind a TLS terminator, and the terminator sets it.
- Holds no business rules. Handlers translate requests into core calls and results into responses.
- If the binary was built without the dashboard, `/` explains how to build it instead of failing.

## Connections
- Imports: `internal/version` to log the build version.
- Used by: `cmd/ras` (`ras server`).
