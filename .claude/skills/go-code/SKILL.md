---
name: go-code
description: How to write Go in RAS. Use before writing, changing or reviewing any .go file in this repository.
---

# Writing Go in RAS

Follow Effective Go and Go Code Review Comments. `make lint` (golangci-lint with the rules in `.golangci.yml`) is final. Read `AGENTS.md` first: its architecture and security rules apply to every line here.

## Structure

- Imports point one way: surfaces → core ← adapters. The core never imports `net/http`, SQL drivers, or cloud or Kubernetes SDKs.
- Packages are short singular nouns named for what they own (`engine`, `policy`, `ledger`). No `util`, `common`, `helpers`, `base` or `types` packages.
- No package-level mutable state and no `init()`. Pass dependencies, including the `*slog.Logger`, through constructors.
- Only `internal/config` reads the environment. Services take `now func() time.Time` and an `io.Reader` for randomness. Only `cmd/ras` and adapters read wall time.

### Files inside a package

- `<package>.go`: the package doc comment, the main types and their pure rules.
- `service.go`: the `Service`, its constructor, its use cases and the ports they need.
- `errors.go`: sentinel errors (`ErrNotFound`) and error types (`GateFailedError`).
- One file per sub-concept once the main file grows, named for it (`plan.go`, `wave.go`).
- Tests sit next to the file they test (`plan_test.go`).

## Simplicity

- No abstraction with a single caller. No helper that wraps one or two lines. No defensive check for an impossible state. No option or flag for something that doesn't exist yet.
- An interface is declared by the package that uses it and has one to three methods. Inside the core, add one only once a second implementation exists (a test fake counts). A port to anything outside the process (store, driver, metrics source) is always an interface.
- Return concrete types. Accept interfaces.
- Prefer early returns to nested `if`/`else`. Keep functions short enough to read in one screen.

## Errors

- Handle each error exactly once: return it with context (`fmt.Errorf("plan wave %s: %w", name, err)`), or log it where it is handled. Never both.
- Compare with `errors.Is` and `errors.As`, never `==` or string matching.
- Ignore an error only when nothing can be done about it, and say why in a comment.
- No `panic` outside startup.
- Error messages a person will read say what went wrong and what to do about it.

## Context, concurrency and I/O

- `ctx context.Context` is the first parameter of anything that does I/O or can block, and is never stored in a struct.
- Every call to another system has a timeout. Every server sets read, write and idle timeouts.
- Every goroutine has an owner that can stop it and wait for it to finish.
- Every write to the store or to a target is safe to repeat. Retries and redelivery happen, and a repeat returns the first result.

## Security

- Bound every input: `http.MaxBytesReader` on request bodies, limits on list and string lengths.
- SQL is always parameterized.
- Never log or return credentials, tokens, kubeconfigs or secret values. Redact them in errors.
- Run external binaries only with `exec.CommandContext`, a fixed binary and an argument slice.
- Use `crypto/rand` for anything security-related, never `math/rand`.
- `gosec` findings are fixed, not suppressed. A `//nolint:gosec` needs a comment explaining why the code is safe.

## Naming and comments

- Names reveal intent: `PromoteWave`, not `Process`; `canaryWeight`, not `w`. Booleans read as questions: `isPaused`, `canPromote`.
- Exported identifiers have doc comments that start with the name.
- No comments that restate the code. Comment why: a rule, an invariant or an outside constraint.

## Tests

- Test behavior through what callers use: exported functions, or HTTP handlers through `httptest`.
- Use table-driven tests when cases share a shape, and name each case after the behavior it proves.
- Replace dependencies with small hand-written fakes. No mocking frameworks.
- Never `time.Sleep` to wait for something: inject the clock.
- A bug fix includes a test that fails without the fix.
- `make test` runs with `-race`.
