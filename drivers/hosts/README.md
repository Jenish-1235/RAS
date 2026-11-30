# drivers/hosts

Releases to a group of machines, bare metal or VMs. Each host runs `ras agent`, which calls in. RAS never connects to a host. Layer: adapter.

## Owns
- `Fleet`: the hosts of one target. It implements `driver.Driver`, `driver.Meter`, `driver.Preparer` and `driver.Inventory`.
- `Fleet.Sync`: takes one host's `Report` and returns its `Orders`.
- `Report`, `Status`, `Orders`, `Order`, `Run`: what a host and RAS say to each other, as JSON.
- `Network`: the start of the name of the Docker network a service that runs from its manifest joins. Each owner has one (`ras-<owner>`), so the services of one repository reach each other by the names their code uses and no other repository's service answers to them. Addresses RAS writes go through the machine, not the network, so services of different repositories still reach each other.
- `JoinScript(ras)`: what a machine runs to join. It fetches the `ras` program from RAS, checks it against the checksum RAS publishes, and hands over to `ras join` with the one-time code.
- `Container`: how a service's image runs on a host. `IsImage`: whether a version is an image pinned by its digest.
- `Handler`: the HTTP endpoint agents sync with. `Builds`: the endpoint they fetch builds from.
- `Pack`: turns a folder into the `.tar.gz` a host unpacks. `ras release` runs it in a pipeline.

## Rules
- A job that ended is remembered for ten minutes (`keepEnded`) before it may be forgotten to make room: the engine reads how it ended within seconds, and a job forgotten too soon would be run again.
- A version whose split says how it runs (`driver.Spec`) needs no setting up: it runs as a container on its owner's network, its own port published on the port the platform gave the service, with its health asked there, over HTTP when it names a path. One that is the way in from outside (`Spec.Public`) is ordered with `Container.Public`, and answers on port 80 of each machine too, through the machine's router: `Route` and `RoutesFile` are what the agent writes and the router reads. Its `Spec.Host` becomes `Container.Host`, the name the router answers it by. `Spec.Internal` becomes `Container.Internal`. Neither is part of the order's `Revision`, so a stage that gains a domain starts no container again. `Relay` and `SlotPort` are a service's two slots on a machine: loopback ports `30000 + 2×(platform − 20000) + slot`, below 32768 where Linux takes ports for outgoing connections, or 0 beyond them. `Routes.Gateway` is where the machine's containers reach it, where the relays listen besides loopback. `Traffic` and `TrafficFile` are what the router counted, by port, for the agent. `Fleet.Edge`, set by the wiring from the target's settings, goes to every host in `Orders.Edge`, for its router. One that answers on no port publishes none and has no health address. During a release each host runs its version the way that version says. A version that says nothing runs as the target's `services` in the settings say.
- Each order names the way its version is to be run (`Order.Revision`, a hash of the `Run`). A host counts as switched only when it reports that version run that way, and a host's failure counts against a split only when it tried it that way. So a version that is the same image as the one before, with other settings or another command, is rolled out, checked and rolled back like any other.
- What the newest version said is kept as how the service runs, so a host told to run nothing still knows it has a container to stop.
- A version's settings become its container's environment. The address of another service is `Machine` (`ras-host`, the machine the container runs on) and that service's port: every service of a target runs on each of its machines, and no release changes a service's port. Its secrets go to the host by name and owner only.
- A job runs with its version's settings (`driver.Job.Spec`), and with no port, no data and no start command but its own (`driver.Job.Command`, for a job that is the service's own image run another way): a job is its own program and must not write beside a running store. A job whose version says nothing runs as the settings describe the service.
- A service whose version keeps data (`Spec.Data`), or has a secret each machine makes for itself, is tied to one machine (`Run.keptOnOne`). `Apply` rejects it while the target has more than one machine online, saying which of the two it is, and a machine that joins later is never given a copy. It can always be told to run nothing.
- `Run.Health` is the address the agent probes: an HTTP URL, healthy when it answers below 400, or `tcp://host:port` for a service that doesn't speak HTTP, healthy when it takes a connection.
- A split's weight is a share of the online hosts, rounded up, and at least one host when the weight is above zero.
- Hosts that already have the new version keep it. A step from 25% to 50% adds hosts and never swaps them.
- An empty split orders every host to stop the service. A host counts as done only when it reports the state `Stopped`, so a version RAS gave up on can't come back when a host or its agent restarts.
- A host is online when it synced in the last 15 seconds (`offlineAfter`). An offline host doesn't count in `Apply` or `Sample`.
- `Apply` returns `*driver.Pending` until every online host reports its assigned version as `Running`, and `*driver.Rejected` when a host reports it couldn't run a version it was being moved forward to: the candidate, or the first version there. No online host, or a service missing from `runs`, is a plain error.
- A version on this target is `<url>#sha256=<hex>`: where to fetch it and what it must hash to.
- A service whose `Run` has a `Container` takes an image instead: `<registry>/<name>@sha256:<hex>`. A tag is refused, because it can point at something else after it was tested. The host pulls the image with its own registry login, which RAS never sees.
- A container's settings and secrets live in `Container.EnvFile`, a file on the host. They never pass through RAS.
- `Container.Network` names a Docker network that already exists on the host. The agent joins it and never creates it.
- `Fleet.Run` implements `driver.Jobs`. It gives the job to one online host as a `JobOrder`, with the service's settings file, folders and network and no ports, and waits for that host's `JobStatus`. No other host is given it: hosts usually share what a job changes, and two migrations at once collide.
- A job that has finished is never ordered again under the same ID, and only the host a job was given to is believed about it. A failed job is `*driver.Rejected` with the host and the last line the job printed.
- `Prepare` uploads nothing. It returns `<publicURL>/artifacts/<sha256>#sha256=<sha256>`, and the hosts pull. It refuses a folder for a container service and says to release it with `-image`.
- `Handler` and `Builds` answer only a request that `identify` accepts. A report is read up to 256 KB.
- `Pack` takes plain files and folders only. It sets fixed times and modes, so the same files pack to the same bytes.
- The clock is injected through `New`.

## Connections
- Imports: `pkg/driver` only.
- Used by: `cmd/ras` (builds a `Fleet` per `hosts` target, mounts `Handler` and `Builds`, calls `Pack`) and `drivers/hosts/agent` (the wire types and `Run`).

## Gotchas
- `ClusterManifest` is what a person applies to a Kubernetes cluster to join it (`GET /cluster.yaml`): a namespace, a service account with only the rights the agent uses (it reads Secrets by name and can't list them), and the agent, which fetches the ras program from RAS and checks it. The one-time code is given to it as the Secret `ras-join`.
- `Try` hands a load test to one host as a job with no image (`JobOrder.Trial`): the host asks the service on its own address and reports a `driver.Measure`. A host whose agent is older ends it without one, which is refused.
- An empty split for a service the target was never told how to run, and that no host says it has, is already served: `Apply` returns nil. That is a first release replaced or rolled back before its version started anywhere.
- Hosts, reports, assignments and splits are kept in memory. After a restart `Sync` returns no orders until the engine's `Reassert` calls `Apply` again.
- A host that joins, or comes back after being offline, missed the `Apply` that would have assigned it. `Sync` gives it the candidate when the split is at 100%, the stable version when there is no candidate, and otherwise keeps it on the old version until the next `Apply` counts it in.
- `Sample` ignores `window`. Its numbers are each agent's health probes over the last minute, not user traffic, and `P95` is the highest p95 of any host.
- `Prepare` refuses `Options.Env`, so `ras drill` can't break a build here. A drill needs a broken build pushed with `-drill`.
- `Builds` gives any build to any host of any target.
- A host that can't go back to a version it is restored to stays `Pending`. Nothing is rejected on the way back, because a rollback has nowhere else to go and retries.
- A container service can't be drilled yet: a drill reuses a build RAS holds, and RAS doesn't hold an image.
- A job is its host's for good once that host has been sent it, so it never runs on two hosts at once. If the host goes quiet before it was sent it, the job goes to the next online host; after, RAS waits for that host to come back and say how it ended (`Pending`: "went quiet while running it"). Every order after the first says `Again`, so an agent that started again looks for the job and never starts it a second time.
- Jobs are kept in memory, at most 256 of them. After a restart of RAS a job that was running is ordered again.
