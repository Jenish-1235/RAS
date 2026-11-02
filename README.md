# RAS

**Release Any System** is an open-source, agent-native release engineering control plane.

Agents plan, deploy and roll out software through RAS. A deterministic engine carries out each release, enforces the permissions people grant each agent, and records every step. Engineers see what's running where and step in when a decision needs a person.

> Status: pre-alpha. The design is being defined. Nothing here is ready to run in production.

## Three surfaces, one API

| Surface | For | Entry point |
|---|---|---|
| Dashboard | Engineers: what's running, approvals, agent permissions | `ras server`, then open http://localhost:8080 |
| MCP | Agents: plan, apply, promote, roll back, watch | `ras mcp` (stdio), or the server's MCP endpoint |
| CLI | People and CI: init, plan, apply, status | `ras` |

## Repository layout

| Path | Contents |
|---|---|
| `api/` | Protobuf API (ConnectRPC) shared by every surface |
| `cmd/ras/` | The single `ras` binary |
| `internal/` | Engine, gates, policy, ledger, MCP, server |
| `pkg/driver/` | Public contract for deployment drivers |
| `drivers/` | Built-in drivers |
| `web/` | React + Vite dashboard, embedded into the binary |
| `skills/` | Agent playbooks in `SKILL.md` format |
| `templates/` | GitLab CI/CD components and example specs |
| `schemas/` | JSON Schema for `release.ras.yaml` |
| `deploy/` | Running `ras server` yourself |
| `bench/` | Agent benchmark: raw tools vs RAS |
| `docs/` | Design documents and guides |

## Development

Requires Go 1.26+, Node 24+ and pnpm 10+. Read [AGENTS.md](AGENTS.md) before contributing: its rules bind every change, by a person or an agent.

```sh
make build        # dashboard + single binary at bin/ras
make lint         # golangci-lint, govulncheck, TypeScript type check
make test         # Go tests with the race detector
./bin/ras server  # http://localhost:8080
```

For hot reload, run `make dev-server` and `make dev-web` in two terminals, then open http://localhost:5173.

## License

[Apache-2.0](LICENSE)
