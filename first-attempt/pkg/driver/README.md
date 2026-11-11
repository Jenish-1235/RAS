# pkg/driver

The contract between RAS and a deployment target: the ports a driver implements and the values that cross them. Layer: public contract.

## Owns
- `Driver`: `Apply` sets a workload's traffic split.
- `Meter`: `Sample` reads what one version of a workload served over a window.
- `Preparer` (optional): `Prepare` turns a build RAS holds into a version on the target.
- `Inventory` (optional): `Hosts` lists the machines of a target that is made of machines.
- `Configurer` (optional): `Configure` tells a target how a service runs there, for a target that has to be told, such as a group of hosts.
- `Workload`, `Split`, `Sample`, `Artifact`, `Options`, `Host`, `HostService`: the values those ports take and return.
- `*Pending` and `*Rejected`: the two errors of `Apply` that RAS treats specially.

## Rules
- An empty `Split`, with no `Stable`, means the workload should not run. It is what RAS sends when a first version failed. A target that can't stop a workload returns `*Kept` and leaves the version there.
- `Jobs` is the port for targets that can run a job beside a workload: a migration before a version starts, a test after it has. `Run` is asked again on every tick with the same `Job.ID` and must run the job once: nil when it has finished, `*Pending` while it runs, `*Rejected` with what the job said when it failed. A job runs once for the target, not once for each machine of it.
- `Configure` takes the description in the target's own words, as JSON, and replaces what it was told before. A description it can't follow is refused with what is wrong, and then nothing has changed. RAS calls it when a service is attached and again for every service after a start.
- It imports the standard library only, and nothing under `internal/`.
- `Apply` states the split that should exist. Calling it twice with the same split is the same as calling it once, because RAS retries after a timeout or a crash.
- `Apply` has four answers: nil (the target serves the split), `*Pending` (still moving to it), `*Rejected` (the new version doesn't work there), and any other error (unknown, worth retrying).
- `Prepare` serves the version to nobody. The one exception is a workload that doesn't exist yet, which may be created already running it.
- `Prepare` may be called twice for one artifact and may make two versions.
- `Artifact.Open` returns the bytes from the start and may be called more than once.
- Versions in `Split` and `Sample` are the target's own identifiers, not RAS tags.
- An empty `version` in `Sample` means the whole workload. `ErrorRate` is a percent and `P95` is milliseconds.
- A driver knows one kind of target. It knows nothing about stages, checks or other targets.

## Connections
- Imports: none.
- Used by: `internal/engine` (calls the ports), `internal/gates` (reads `Sample`), `drivers/cloudflare`, `drivers/hosts` and `drivers/simulator` (implement the ports), `cmd/ras` (fills the engine's maps of drivers and meters).

## Gotchas
- The engine finds `Preparer`, `Inventory`, `Jobs` and `Configurer` by type assertion on the value in its `Drivers` map, so that same value must implement them.
- A stage's last step arrives as `Split{Stable: old, Candidate: new, Weight: 100}`. The engine does not follow it with `Split{Stable: new}`. That form comes only from a first deploy, a rollback or `Reassert`.
- A `Sample` with zero `Requests` means no data. The engine ignores such a baseline and keeps holding on such a candidate.
