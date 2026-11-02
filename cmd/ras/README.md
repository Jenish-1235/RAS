# ras

The single RAS binary. It wires the core, the adapters and the surfaces together and is the only place that knows which concrete type fills which port. Layer: wiring.

## Owns
- `ras server`: runs the control plane (API, MCP endpoint, dashboard).
- `ras mcp`: local MCP server over stdio for agents. Not implemented yet.
- `ras version`: prints the build version.

## Rules
- Builds the `*slog.Logger` and the signal-aware context, then passes them down. Nothing below `cmd` creates its own.
- Exits non-zero on any error and prints it to stderr once.

## Connections
- Imports: `internal/server` to serve, `internal/version` for build info, `web` for the embedded dashboard.
- Used by: people, CI jobs and agents running the binary.
