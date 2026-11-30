# drivers/hosts/router

The program on each machine of a hosts target that owns port 80: it sends each request to the service its hostname leads to, on a port of the machine itself. Layer: adapter.

## Owns
- `Router`: `New` takes the routes file, `Load` reads it when it changed, `ServeHTTP` answers by hostname, `Run` serves until its context ends.

## Rules
- Routes come only from the file the agent writes (`hosts.RoutesFile`): `hosts.Routes`, the target's edge and a list of `hosts.Route`. A file of the shape before there was an edge (a bare list) is refused, so an old file is never read as a new one and an internal route never as a public one.
- An internal route answers only from inside: a request from the edge (by its TCP source, an IPv4 address written as IPv6 included), or one carrying `Forwarded`, `X-Forwarded-For`, `X-Real-Ip` or `CF-Connecting-Ip`, gets the same 404 as an unknown name. Headers take access away, never grant it: anyone can write one, nobody can fake where a connection comes from. Public names answer from anywhere. A route with no hostname takes every request: the stage's one way in when its target names no domain.
- A route leads only to `127.0.0.1:<port>`. Nothing in the file can send a request to another machine.
- A file that can't be read whole, or names a hostname or port that isn't one, is refused and the routes before it stay: a half-written file never takes a site down. A file not there yet means no routes.
- A request for a name with no route gets a plain 404 that names no service. Names match lower-cased, with any port dropped.
- The router's own answers, that 404 and the 502 for a service that doesn't answer, carry `X-Ras-Router` (`hosts.RouterAnswer`), so the agent's probe can tell them from the service's.
- The service is told who asked (`X-Forwarded-For`) and the name asked for (`Host`). `X-Forwarded-Proto` is passed on when an edge in front set it (HTTPS ends there), else it is `http`.
- Streamed answers and websockets pass through: each piece is flushed at once, and the server has no read or write deadline, only `ReadHeaderTimeout` and `IdleTimeout`. Reaching a service has a 5 second dial timeout and 5 minutes for its first answer; one that doesn't answer is a 502 for that name only. While waiting for its port, it says so once a minute.
- `Routes.Relays` join each service's platform port to the port of the slot that runs it, byte for byte (gRPC, Redis, anything): a relay per port and address, started and stopped as the routes change. A relay listens on loopback and on `Routes.Gateway`, where the machine's containers reach it, never on every address; a gateway that isn't one address of the machine refuses the whole file. A move changes where new connections go; ones already joined finish where they are, and a relay that stops never waits for them. Reaching the slot has a 5 second timeout, and none after.
- Each request routed by name is counted by the port it went to, so by version (`traffic`): failed when the service answered 5xx or not at all, and the time until it began to answer. The last 60 seconds are kept a second at a time, at most 512 timings a second per port. With `Router.Traffic` set (`hosts.TrafficFile`, in the runtime folder systemd gives the router's user), the minute's counts are written there every second. A websocket (the proxy takes the connection over, with no status for the router to see) counts as a request with no failure and no timing: how long a socket stays open is no latency. Relayed connections and 404s for no route are not counted.
- While another program holds the port, as a container published on 80 before there was a router does until its next release, `Run` waits for it, trying every second.
- The routes file is read every second; an unchanged one isn't parsed again.

## Connections
- Imports: `drivers/hosts`, for `Route`.
- Used by: `cmd/ras`, which runs it as `ras router` under `ras-router.service`.

## Gotchas
- It speaks plain HTTP. HTTPS stays at the team's edge in front of the machines.
