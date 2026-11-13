# pkg/driver

The contract between RAS and a deployment target: the ports a driver implements and the values that cross them. Layer: public contract.

## Owns
- `Driver`: `Apply` sets a workload's traffic split.
- `Meter`: `Sample` reads what one version of a workload served over a window.
- `Preparer` (optional): `Prepare` turns a build RAS holds into a version on the target.
- `Inventory` (optional): `Hosts` lists the machines of a target that is made of machines.
- `Workload`, `Split`, `Spec`, `Sample`, `Artifact`, `Options`, `Host`, `HostService`: the values those ports take and return.
- `*Pending` and `*Rejected`: the two errors of `Apply` that RAS treats specially.

## Rules
- An empty `Split`, with no `Stable`, means the workload should not run. It is what RAS sends when a first version failed. A target that can't stop a workload returns `*Kept` and leaves the version there.
- `Jobs` is the port for targets that can run a job beside a workload: a migration before a version starts, a test after it has. `Run` is asked again on every tick with the same `Job.ID` and must run the job once: nil when it has finished, `*Pending` while it runs, `*Rejected` with what the job said when it failed. A job runs once for the target, not once for each machine of it.
- A `Split` says how each of its two versions runs, in `StableSpec` and `CandidateSpec`, for a target that has to be told: one made of machines. A `Spec` is what the version's manifest says, with the port of each machine the platform gave the service. A zero `Spec` says nothing, and the target runs the version the way it was set up to. A version and the way it runs are never stated apart.
- A `Spec` carries the version's environment. A `Setting` is a value, or names another service of the platform (`Peer`, with the port the platform gave it): only the target writes that address, because only it knows how its workloads reach each other. `Secrets` are entries the target fills in itself, each known by a `Key` under the spec's `Owner`: versions with the same owner that name the same key get the same value, and RAS never sees one. A secret with `Generate` may be made by the target; any other must already be there, and the target rejects a version where it is missing. A `Secret` with a `Form` is a part of a larger value: the target writes the secret where `SecretPlaceholder` is. `Trier` is for targets that can put a workload under load where it runs and measure it (`Trial`, `Measure`).
- A `Job` carries the `Spec` of the version it belongs to, so a migration runs with the settings its service will. Its `Command`, when set, is what its image is started with: a job that is the service's own image, run another way.
- `Spec.Data` is a folder that must outlive every version. A target keeps one copy of it and must refuse, with `*Rejected`, to run such a workload in two places at once. `Spec.Command` replaces the image's own command.
- `Spec.Expect` is a text the health page must show. `Setting.Form` is how a peer's address is written, with `Placeholder` where it goes; `Setting.Written` applies it, so every target writes addresses the same way.
- A `Spec` with `Port` 0 is a workload that answers on no port: a target publishes nothing for it and judges it by whether it stays up. `Spec.Alias` is a second name the workloads of the same `Owner` reach it by. `Told` is true for any spec that carries the port the platform gave the service. `Spec.Public` makes the workload the target's way in from outside: port 80 of each machine, or a cluster's load balancer. RAS gives it to one service of a target.
- `Split.RunsNothing` is how a driver tells the empty split, now that a split can't be compared with `==`.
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
- The engine finds `Preparer`, `Inventory` and `Jobs` by type assertion on the value in its `Drivers` map, so that same value must implement them.
- A stage's last step arrives as `Split{Stable: old, Candidate: new, Weight: 100}`. The engine does not follow it with `Split{Stable: new}`. That form comes only from a first deploy, a rollback or `Reassert`.
- A `Sample` with zero `Requests` means no data. The engine ignores such a baseline and keeps holding on such a candidate.
