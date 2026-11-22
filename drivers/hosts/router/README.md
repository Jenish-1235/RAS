# drivers/hosts/router

The program on each machine of a hosts target that owns port 80: it sends each request to the service its hostname leads to, on a port of the machine itself. Layer: adapter.

## Owns
- `Router`: `New` takes the routes file, `Load` reads it when it changed, `ServeHTTP` answers by hostname, `Run` serves until its context ends.

## Rules
- Routes come only from the file the agent writes (`hosts.RoutesFile`), a list of `hosts.Route`. A route with no hostname takes every request: the stage's one way in when its target names no domain.
- A route leads only to `127.0.0.1:<port>`. Nothing in the file can send a request to another machine.
- A file that can't be read whole, or names a hostname or port that isn't one, is refused and the routes before it stay: a half-written file never takes a site down. A file not there yet means no routes.
- A request for a name with no route gets a plain 404 that names no service. Names match lower-cased, with any port dropped.
- The router's own answers, that 404 and the 502 for a service that doesn't answer, carry `X-Ras-Router` (`hosts.RouterAnswer`), so the agent's probe can tell them from the service's.
- The service is told who asked (`X-Forwarded-For`) and the name asked for (`Host`). `X-Forwarded-Proto` is passed on when an edge in front set it (HTTPS ends there), else it is `http`.
- Streamed answers and websockets pass through: each piece is flushed at once, and the server has no read or write deadline, only `ReadHeaderTimeout` and `IdleTimeout`. Reaching a service has a 5 second dial timeout and 5 minutes for its first answer; one that doesn't answer is a 502 for that name only. While waiting for its port, it says so once a minute.
- While another program holds the port, as a container published on 80 before there was a router does until its next release, `Run` waits for it, trying every second.
- The routes file is read every second; an unchanged one isn't parsed again.

## Connections
- Imports: `drivers/hosts`, for `Route`.
- Used by: `cmd/ras`, which runs it as `ras router` under `ras-router.service`.

## Gotchas
- It speaks plain HTTP. HTTPS stays at the team's edge in front of the machines.
