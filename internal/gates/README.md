# internal/gates

Judges a new version's numbers against a stage's checks. Layer: core.

## Owns
- `Check`: a limit on one metric. `Max` is absolute and `MaxIncreasePercent` is relative to the version being replaced.
- `Result`: one check's verdict with the numbers behind it.
- `Evaluate`: judges a candidate `driver.Sample` against every check, with the stable version's sample when there is one.
- `Passed` and `Failure`: whether every check passed, and the failed ones as a clause of a sentence.
- `Label` and `Format`: a metric's name and its value with a unit, as they read in a sentence.
- The metric names `ErrorRate` and `P95Latency`.

## Rules
- Every function is pure: no state, no clock, no I/O.
- With both limits set and a stable sample, the lower limit applies.
- A relative limit is never below `IgnoreBelow`, so a stable value of zero can't make the limit zero. A check with `MaxIncreasePercent` must have an `IgnoreBelow` (`Validate`): without one, a single error against a version with none would end a release.
- A candidate value below `IgnoreBelow` passes, whatever the limits.
- A check with only `MaxIncreasePercent` and no stable sample has `NoLimit` set and passes.
- `Result.Limit` is the limit that was applied, so a surface shows the number that decided.
- `Check.Validate` refuses an unknown metric and a check with neither limit.

## Connections
- Imports: `pkg/driver`, for `Sample`.
- Used by: `internal/engine`, which keeps checks in `StageSpec`, sets the default checks, calls `Evaluate` during a hold and records the results.

## Gotchas
- `Evaluate` does not look at `Sample.Requests`. Whether there is enough traffic to trust a verdict is the engine's decision (`MinRequests`).
- A new metric needs a constant, a case in `value`, `Label` and `Format`, and a place in `Check.Validate`.
