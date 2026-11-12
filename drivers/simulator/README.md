# drivers/simulator

A target that exists only in memory. It splits pretend traffic and reports each version's numbers, for the demo and for tests. Layer: adapter.

## Owns
- `Target`: one simulated platform. It implements `driver.Driver`, `driver.Meter` and `driver.Preparer`.
- `Behavior`: reads a version's error rate and p95 from its name.
- `SetDown`, `SetIncident` and `Split`: controls for tests and the demo. They make every call fail, make a share of a workload's requests fail, and show what a workload serves.

## Rules
- A version's behavior is written in its name: `sim:err=7.5,p95=310` fails 7.5% of requests with a p95 of 310 ms. Any other name is healthy: 0.2% and 80 ms.
- `Prepare` reads the first 256 bytes of the build the same way, applies the overrides `err` and `p95` from `Options.Env`, and returns a name of the form `sim:v=<tag>,err=…,p95=…`: the tag first, so it can't override how the build behaves.
- `Sample` has no clock. Requests are `requestsPerSecond` times the window times the version's share of the split. A workload that runs nothing serves nothing.
- A reading varies by up to 10% either way. The variation depends only on the version and the request count, so the same inputs always read the same.
- An incident adds its percent to the error rate of every version of the workload.
- `Apply` returns nil, or an error while the target is down. It never returns `*driver.Pending` or `*driver.Rejected`.
- Nothing is kept outside the process.

## Connections
- Imports: `pkg/driver` only.
- Used by: `cmd/ras` (targets of kind `simulator`, and the demo, which also calls `Behavior` and `SetIncident`) and the tests of `internal/engine`, `internal/server` and `internal/mcp`.

## Gotchas
- A version that is not in the workload's split gets a share of zero, so its `Sample` has no requests.
- `Behavior` skips a setting it can't read and keeps the healthy default for it.
- `Prepare` fails on an override that is not a number, and ignores a numeric override with any other name.
