# internal/engine

Owns releases: a service's path, the state of each release, and the rules for moving it forward or back. Layer: core.

## Owns
- `Service`, `StageSpec`, `Step`: a service and its path. A service is fixed, from the settings, or attached while RAS runs. `withDefaults` fills in what was left out.
- `Origin`: the forge project a service is built from. `BuiltFrom` lists a project's services, which is what its pipelines may hand over.
- `Version`: one immutable build, held by RAS (`Artifact`) or named by the target (`Ref`, `Refs`). `Parts` is what else was built with it, by name, such as a migration's image.
- `Release`, `Stage`: one version moving along a path. The stage specs are copied into the release when it starts.
- Commands: `PushVersion`, `Adopt`, `StartRelease`, `Drill`, `Approve`, `Pause`, `Resume`, `Rollback`, `SkipWait`, `Review`, `Retire`, `Attach`, `Invite`, `Join`, `Grant`, `Revoke`.
- `Tick` moves releases. `Observe` measures services against their `Objective`. `Reassert` tells targets their split again after a start.
- Reads: `Snapshot` (a `View`, now or at a past moment), `Events`, `Ledger`, `VerifyLedger`, `Format`, `Rehearse`. A service in a `View` carries the commit its newest version was built from, which is what a pipeline measures the next push against.
- `Explanation`: the one sentence about a release that every surface shows. `News` lists the events people are told as they happen (a release started, waiting for approval, paused, rolling back, rolled back, completed), after a given one; `Recorded` is the last event's number.
- `Error` with a `Kind` (`Invalid`, `Denied`, `NotFound`): a refusal each surface maps to its own answer.
- Ports it declares: `Ledger` (`Append`, `Events`) and `Builds` (`Has`, `Open`).
- Ports it calls: `driver.Driver`, `driver.Meter`, and `driver.Preparer`, `driver.Jobs` and `driver.Inventory` when a driver has them.

## Rules
- A stage's `Steps` are done in order, and a `Step` is one of two kinds: a job run to its end (`Run`), or a traffic weight the stage moves to and holds at. A job can come before any traffic moves (a migration) or after (a test of the new version).
- A job with `Every` is no step of a release: `Tick` has each stage it names run it against the version live there, that many seconds apart, on the clock (run n is due n intervals after the epoch). Runs never overlap, each end is recorded (`job.ran`, `job.failed`), a failed run waits for the next one due, and one that could never run is refused at hand-over. A version's `Trial` adds a load-test step after the traffic of each stage it names: the target drives it (`driver.Trier`), the engine judges the measure against its limits and the last version that passed on that stage, records it (`TrialRun`, in the step's event) and rolls back a regression. A view carries a service's last 40.
- A job step asks the stage's target, through `driver.Jobs`, to run the version's part of that name. It is asked on every tick under one ID, so the job runs once. A job that fails ends the release like a failed check does, and what the job changed stays: going back restores the version, never the database.
- A service that names no path takes the platform's (`Config.Path`). With `Stages` it takes only the stages of that path it names, as the platform describes them: a service that keeps data names the stages that have one machine.
- A version brings how it runs with it, from its manifest: where it listens (`Listens`) and its `Jobs`. Each job is one of its parts, run before a stage moves any traffic (a migration) or once the stage has all of it (`After`: a test of the new version), on every stage or only on those it names (`On`: a load test belongs on staging). A release's stages are its service's path with those jobs around each stage's steps, fixed when the release starts. So a changed port, a new migration or a new test is released, and rolled back, with the code. A pushed and an adopted version are held to the same checks (`wellFormed`): a job's name is a name, so none can pose as RAS's own "load test" step, and nothing a version holds can stop the engine later. A target that can no longer run a job, a load test or an upload, because the settings changed under a release, pauses that release for a person.
- `Attach` records each service as a `service.attached` event, as it was given: its gaps are filled when it is read, so a new platform path reaches every service that takes it at the next start. Attaching again replaces the description; when the description differs, that is `policy.Change`, which only a person may do. A service in the settings, or one built from another project, can't be attached over. Every service is checked before any is attached.
- `Attach` gives each service a port of its own on the platform's machines (`Service.Port`, from 20000), recorded with it and kept for good. Whatever port a caller sends is ignored.
- A machine joins a target made of machines with an `Invite`: a person's permission for one machine, good once and for 15 minutes. `Join` takes the SHA-256 of the invite's code and of a token the machine made itself. The ledger holds only those hashes, never a code or a token. `Machine` finds a machine by its token's hash, among those the settings name and those that joined.
- Every split the engine sends says how its versions run (`driver.Spec`): what the version says about where it listens, on its service's port. It says nothing for a version that came without that or a service with no port, whose target was set up by hand.
- A version's `Settings` are its environment. An entry that is the address of something (`From`) is resolved per stage: what the stage's target provides (`Config.Provides`) is written into the spec, and another service is handed to the target with the port the platform gave it. A version is refused at hand-over when some stage of the path can give no address for an entry, so a release never finds that out at production. A secret is passed on by name only. Its owner is the project the service is built from, or the service itself when no project builds it, so the services of one repository share secrets and no other can reach them. A secret's `As` is the whole value it is a part of, with `{secret}` once; it travels with the secret's name, and RAS never sees the value.
- A stage of a release doesn't start until every service the version needs is live on that stage's target: those it takes an address from, and those it names in `Needs`. The release says what it waits for. So one push that brings a store, a bridge and an app starts them in that order. A version that would close a circle of services needing each other is refused at hand-over. A service may take its own address, which waits for nobody.
- A version's `Alias` is unique among the services built from one project: a second service asking for the same name is refused, because the two would each get half of what was meant for the other.
- A version marked `OnRequest` is taken and not released: it waits, shown as waiting, until a person or an agent with a grant starts it. A service set to release by hand in the settings behaves the same for every version.
- A version is refused when it is handed over, not at a stage, if a job of its release has no part of that name, would run on a target that can't run jobs, or names a stage its service doesn't go through.
- A version that keeps data, or has a secret each machine makes for itself, is tied to one machine. It is refused when it is handed over if some stage of its path has more than one machine online (`driver.Inventory`), so nothing is switched and then switched back. The target refuses it too, for a machine that joins later.
- A path whose job steps can't work is refused at startup: a target that can't run jobs, a job that is also a weight, or traffic steps that don't end at 100.
- State changes only in `(*state).apply`. A command validates, then calls `emit`, which appends one event and applies it. `fold` replays events into a fresh state.
- Every command asks `policy.Decide` through `allow`. A refusal is recorded as `action.denied`. `Ledger` is asked the same way (`policy.LedgerRead`); `Events` gives what each event holds only to who may read the whole ledger. `Attach` asks once for each service, so an agent attaches the services a grant names or none; a grant to attach may name services that don't exist yet.
- The engine never reads the clock: every method takes `now`. A tag is pushed once per service, and versions never change.
- Starting a release supersedes any release of the same service that is progressing or paused. A new stage waits while the service has a rollback under way.
- A stage with nothing live goes straight to 100%: `apply` drops every traffic step but the last and keeps its jobs.
- A step is first judged after a quarter of its hold. A failed check rolls back only when the new version served `MinRequests` (50 when unset). Too little traffic or an unreadable meter keeps the step holding.
- `SkipWait` ends a soak or hold early. A failing check still rolls back, but a skipped hold passes with too little traffic to judge.
- `Apply` answers decide the move: `*driver.Pending` waits up to `applyTimeout` and then pauses, `*driver.Rejected` rolls back, any other error pauses after `maxApplyFailures` in a row. A rollback retries on every tick and never pauses.
- A drill is refused while a release of the service is under way. One that passes every check is rolled back and recorded as `Proof{Caught: false}`; one a person stops, or that a push replaces, records no proof.
- A release that is not a drill and starts while the service's error budget is `Spent` gets an approval on every stage. The reason is recorded in `Release.Guard`. A release that stands ready before a stage that needs approval records `gate.waiting` once, so people can be told and the wait measured.
- `Rehearse` runs a second engine on a copy of the events with pretend targets. It records nothing and touches no target.
- A past `Snapshot` replays the events up to that moment and leaves out actions, readings, health and targets.

## Connections
- Imports: `internal/policy` (who may act, actors, grants), `internal/gates` (checks and verdicts), `internal/ledger` (`Event`, `Memory` for rehearsals, `Verify`), `pkg/driver` (the ports).
- Used by: `internal/server` and `internal/mcp`, which call it, and `cmd/ras`, which builds it and runs `Tick`, `Observe` and `Reassert`.

## Gotchas
- An attached service that no longer fits the settings (its target is gone, or the platform has no path) stops `New`, with the service named. Put the setting back to start.
- `Retire` tells every target on a service's path to run nothing and records each as stopped once it has been told, not once it has stopped. Retiring again tells them again. A target that answers `*driver.Kept` stays live.
- A job that is running when its release is rolled back or paused keeps running on its host to its end. Nothing waits for it.
- Rolling back a first version sends its target an empty split, so the target stops being told to run it. A target that answers `*driver.Kept` keeps the version, and the ledger says so.
- `Tick` holds the lock across `Apply`, `Sample` and the upload at a stage's start. A slow target delays every command and read for up to its timeout.
- `latest`, `trouble`, `failures`, `applying`, `judged`, `trend` and `health` live in memory and are not replayed. After a restart `health` is empty until the first `Observe`.
- `Tick` has nobody to return an error to. When `emit` can't write the ledger, the release's sentence says so, and nothing moves until it can.
- `StartRelease`, `PushVersion` and `Drill` return a copy of the release as it started; read `Snapshot` for where it is now. A step with checks needs a hold: `New` refuses `holdSeconds: 0` there, because there would be nothing to measure.
