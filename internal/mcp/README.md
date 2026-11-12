# internal/mcp

The surface agents use: the Model Context Protocol over HTTP, one JSON-RPC request per POST. It holds no rules and no credentials. Layer: surface.

## Owns
- `Handler`: `New` builds it and `ServeHTTP` answers one request.
- `tools`: the table of tools. Each entry has a name, a description, an input schema and a `run` function that calls the engine.
- The tools: `ras_status`, `ras_rehearse`, `ras_release_brief`, `ras_release_start`, `ras_release_review`, `ras_drill`, `ras_release_pause`, `ras_release_resume`, `ras_release_rollback`.
- `brief`: gathers what a reviewer needs about one release into one page of text.

## Rules
- A tool refuses an argument it doesn't take, as the API refuses a field it doesn't know: a misspelled `version` would otherwise act on the newest one.
- Every tool calls the same engine as the HTTP API, as the caller's own identity. Policy and the ledger treat an agent like anyone else.
- The caller is identified by the `actor` function given to `New`. A request it doesn't recognise gets 401.
- The methods are `initialize`, `ping`, `tools/list` and `tools/call`. A request without an `id` is a notification and gets 202.
- A request body is read up to 64 KB (`maxBody`).
- A refusal is a tool result with `isError` set, not a JSON-RPC error, so the agent can read it and change course.
- There is no tool to approve, skip a wait, change a grant, push a version or adopt one.
- The clock is injected as `now`.

## Connections
- Imports: `internal/engine` (every tool calls it) and `internal/policy` (`Actor`).
- Used by: `cmd/ras`, which mounts it at `POST /mcp` with `server.Actor` as the `actor` function.

## Gotchas
- `schema` marks every property it lists as required, and all arguments are strings. `ras_rehearse` writes its own schema, because its `version` is optional.
- One POST is one request. There are no batches, sessions or streams.
- Any actor with a token can call a tool, not only agents. Policy decides by the actor's kind.
- Only an `*engine.Error` is shown to the caller, as the sentence it carries. Any other error is RAS's own trouble and is answered with a fixed message.
