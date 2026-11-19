# RAS Engineering Rules

RAS is an agent-native release engineering control plane: one Go binary that serves an HTTP API, an MCP endpoint and a CLI. It changes production systems, so optimize for correctness, security, clarity and reviewability, in that order.

These rules are binding for every change, by a person or an agent. The detailed coding rules are skills:

- `.claude/skills/go-code/SKILL.md`: writing Go.
- `.claude/skills/review-change/SKILL.md`: reviewing a change before it merges.

Every Go package with code has a `README.md`. Read it before you change the package.

## Workflow

1. Every change starts with a design note: scope, behavior, files, data or API changes, and every non-obvious edge case. No code.
2. Code starts once the maintainer approves the note. If a requirement is unclear, ask. Never guess.
3. One branch and one pull request into `main` per slice, cut from `main`. The handoff report (below) is the PR description.
4. Claude reviews the PR with the `review-change` skill, then the maintainer does. Fix every finding or answer it on the PR.
5. Only the maintainer merges into `main`. Nobody pushes to `main` directly.

Prefer the smallest vertical slice that proves one useful behavior.

## Pull requests

- Keep each PR at or below 500 changed lines. Never exceed 600 without explicit approval.
- Tests, configuration and documentation count toward the limit. Lockfiles and generated code don't, but call them out.
- One behavior or contract per PR. Never mix feature work with unrelated refactors or cleanup.

## Design principles

**YAGNI comes first.** Build for today's requirement. Don't add a package, interface, option, flag, dependency or extension point until a change needs it now. Deleting unneeded code is a valid change.

SOLID, applied the Go way:

- **Single responsibility.** A package owns one noun and is named for it. A type or function does one job you can describe in one sentence without "and".
- **Open/closed.** New targets, gates and metric sources arrive as new implementations of an existing port, not as new branches inside the engine.
- **Liskov substitution.** Every implementation of a port honors its whole contract: results, errors, idempotency and timeouts. A fake that cuts corners hides bugs.
- **Interface segregation.** Ports are small (one to three methods) and declared by the package that uses them.
- **Dependency inversion.** The core depends on ports. Only `cmd/ras` knows which concrete type fills which port.

Simple beats clever. A reader must understand a function without opening other files. A little copying beats a premature shared helper.

## Architecture

Imports point one way: surfaces → core ← adapters. `cmd/ras` wires them together.

| Layer | Packages | May import | Must never import |
| --- | --- | --- | --- |
| Core | `internal/engine`, `internal/gates`, `internal/policy`, `internal/ledger`, `internal/manifest`, `internal/plan` | the standard library, `pkg/driver`, each other without cycles; `internal/manifest` and `internal/plan` also the YAML parser | `net/http`, SQL drivers, cloud or Kubernetes SDKs, surfaces, adapters, `internal/config` |
| Surfaces | `internal/server` (HTTP API), `internal/mcp`, `internal/ui` (the screen), CLI commands in `cmd/ras` | core | adapters, `internal/config` |
| Adapters | `drivers/*` (targets), `forges/*` (where code lives and pipelines run), `chats/*` (where people are told), storage and metric-provider adapters | `pkg/driver`, core types, their own SDK | surfaces, each other, `internal/config` |
| Public contract | `pkg/driver` | the standard library only | anything under `internal/` |
| Wiring | `cmd/ras`, `internal/config` | anything (`internal/config` imports nothing internal) | |

- **The core decides. Surfaces translate.** Rules live in the core. A surface decodes input, calls the core and maps the result. The API, MCP and CLI never hold business rules, so the surfaces can't disagree.
- **Agents get no special path.** An agent's action goes through the same API, the same policy check and the same ledger as a person's.
- **Adapters implement ports.** A driver moves traffic on one target. It knows nothing about waves, gates or other targets.
- **Clock, randomness and environment are injected.** Only `internal/config` reads the environment. Only `cmd/ras` and adapters read wall time. `cmd/ras/layers_test.go` enforces both, and the import table above.

## Security

RAS holds credentials that can change production. Treat every rule here as a hard requirement.

- **Deny by default.** Every API and MCP action is authenticated and checked against policy before it runs. A missing rule means no.
- **Agents never hold deploy credentials.** Credentials live with the drivers, loaded through `internal/config` from secret references. They are never returned by the API or MCP, never written to events, and never logged.
- **Validate at the edge.** Every input is bounded (body size, list length, string length) and validated before the core sees it. A service's manifest is read strictly by `internal/manifest`: a key it doesn't know is an error.
- **Every mutating action is recorded** in the ledger with its actor, its input and its result.
- **Every outbound call and every server has a timeout.**
- **Never build a shell command from input.** If a driver must run a binary, use `exec.CommandContext` with a fixed binary and an argument slice. Never use `sh -c`.
- **Use the standard library for crypto.** Never write your own.
- **Ask before adding any dependency.** Pin it, and prefer the standard library. `govulncheck` runs in CI (`make vuln`).

## Where things go

| You are adding | Put it in |
| --- | --- |
| A rule about releases, plans or steps | `internal/engine`, next to the type it guards |
| A gate or check type | `internal/gates` |
| A permission, grant or limit | `internal/policy` |
| A record of something that happened | `internal/ledger` |
| A new deployment target | `drivers/<target>/`, implementing `pkg/driver` |
| What a service says about itself | `internal/manifest` |
| What RAS reads from a repository to draft a manifest | `internal/plan` |
| A new forge | `forges/<forge>/` |
| A place people are told what happens | `chats/<chat>/` |
| An API method | the core first, then each surface that exposes it |
| A setting | `internal/config`, the root README's configuration section, and `deploy/` |
| An agent playbook for operating releases | `skills/<name>/SKILL.md` |

## Package READMEs

Every Go package with code under `cmd/`, `internal/`, `pkg/`, `drivers/`, `forges/` and `chats/` has a `README.md` of at most 60 lines. It is the context someone needs before touching the package. It is not a function list: godoc is the reference for that.

```markdown
# <package>

One or two sentences: what this package owns. Layer: <core | surface | adapter | public contract | wiring>.

## Owns
- The main types and use cases, one line each.
- Ports it declares or implements.

## Rules
- Invariants this package guarantees, and why when it isn't obvious.

## Connections
- Imports: internal packages it uses, and why.
- Used by: who calls it.
```

Add `## Gotchas` only when there is a real trap. Update the README in the same PR whenever the package's behavior, exported API, ports, rules or connections change. A new package ships with its README.

## Implementation

- Read the surrounding code first and match its patterns, naming and structure.
- Change only what the task needs. No drive-by refactors, renames or reformatting.
- Every behavior change ships with tests that prove it.
- Treat retries, partial failures and unknown outcomes of calls to other systems as normal behavior, not edge cases.
- Update the root `README.md` when configuration, commands or how to run RAS change.

## Handoff

Before handing off, `make lint` reports nothing and `make test` passes. For every change, report:

- What changed and why.
- The files changed and the line count.
- The package READMEs updated, or why none needed it.
- Tests run and their results.
- Known limitations, risks, and the next smallest PR.
