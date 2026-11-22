# internal/server

The HTTP surface: the JSON API. It holds no rules. Layer: surface.

## Owns
- `Server`: `New` builds it and `Routes` returns a mux with the API. The caller may add more routes.
- `Server.Actor`: identifies the caller from its bearer token. `cmd/ras` passes it to the MCP handler too.
- `Server.Write` and `Server.Fail`: a JSON answer, and the API's one error shape, `{"error": {"code", "message"}}`.
- Reads: `GET /api/checks` (what RAS needs around it, each `ok`, `not yet` or `fix` with a sentence and what to do, from `Server.Checks`, which the wiring fills; not found without it), `GET /api/forge` (the address of the GitLab RAS takes pipelines from, `Server.Forge`, to any caller it knows; not found when there is none), `GET /api/state`, `/api/events` (all, or one release's with `?release=`, or one actor's with `?actor=`), `/api/ledger/verify`, `/api/services/{name}/format`. `?at=` on the first two replays a past moment. `GET /api/ledger` streams the whole ledger, one event to a line, to whoever policy lets read it (a person): a copy of it is the backup. `/api/events` leaves out what each event holds for anyone else.
- Writes: `POST /api/artifacts`, `/api/versions`, `/api/adoptions`, `/api/retirements`, `/api/attachments`, `/api/hosts`, `/api/drills`, `/api/releases`, `/api/releases/{id}/{action}`, `/api/rehearsals`, `/api/grants`, and `DELETE /api/grants/{id}`.
- The port it declares: `Builds` (`Put`), where an uploaded build goes.

## Rules
- `POST /agent/join` is the one write that needs no token: a machine that joins has none yet. It is authorized by a one-time code a person asked for at `POST /api/hosts`. The code is in that answer and nowhere else; RAS keeps its SHA-256. `Codes`, injected by the wiring, makes the code, so this package reads no randomness itself.
- A handler authenticates the caller, bounds and decodes the input, calls the engine and maps the result. What an actor may do is decided in the engine.
- Every `/api/` route needs a bearer token whose SHA-256 is a key of the `actors` map. The server never holds a token.
- A token that is no actor's is handed to `Server.Pipelines`, when it is set: a pipeline proving itself with an ID token from the forge. The reason it returns for a refusal is shown to the caller, so it must only describe a token that was genuine. Every other unknown caller is told nothing but to send a valid token.
- A JSON body is read up to 64 KB (`maxBody`), and a field the endpoint doesn't know is refused.
- A build is read up to 512 MB (`maxBuild`), with its own ten minute read deadline.
- An `*engine.Error` maps by `Kind`: `Denied` to 403, `NotFound` to 404, `Invalid` to 400. Any other error is logged and answered as 500 with a fixed message.
- Every JSON answer is sent with `Cache-Control: no-store`.
- The clock is injected as `now`.

## Connections
- Imports: `internal/engine` (every handler calls it) and `internal/policy` (`Actor`, `Action`, `Grant`).
- Used by: `cmd/ras`, which builds it, adds the MCP, host and forge routes to its mux, and serves it.

## Gotchas
- `upload` is not wrapped by `handle`. It authenticates and asks `engine.AllowUpload` itself, and it must keep doing both. A build over the limit is answered 400; any other failure of the store is RAS's own, answered 500 with its details kept in the log.
- A stored build is not a ledger event. The version push that names it is.
- `GET /healthz` needs no token. Nothing but the API is served here: the screen people watch RAS on is `internal/ui`, mounted by `cmd/ras`.
- The read routes and `POST /api/rehearsals` check the token only, so any actor with a token can read everything.
- `decode` skips a request with no body and leaves the input at its zero value.
- `act` is the only place that knows the action names in `/api/releases/{id}/{action}`: `approve`, `pause`, `resume`, `rollback`, `skip-wait`, `review`. A review says `go`, true or false; one that says neither is refused, as MCP refuses it.
- How long a grant may last is policy's rule: `grant` only reads `hours` or `permanent` into a `policy.Grant`.
