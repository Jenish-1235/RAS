# drivers/cloudflare

Releases to Cloudflare Workers: it uploads a build as a Worker version, moves traffic between versions, and reads each version's numbers. Layer: adapter.

## Owns
- `Driver`: the Workers of one Cloudflare account. It implements `driver.Driver`, `driver.Meter` and `driver.Preparer`.
- `Apply`: creates a deployment that names the versions and their percentages. The same version on both sides of a split is one version with all the traffic.
- `Sample`: one query to the GraphQL Analytics API (`workersInvocationsAdaptive`) for requests, errors and p95 wall time.
- `Prepare`: uploads a packed build and its static assets as a new version, without deploying it.
- `Pack`: turns a wrangler project (its config and the bundle in `dist`) into the archive `Prepare` reads. `ras release` runs it in a pipeline.
- `manifest` (`worker.json`): the first entry of the archive. It holds every setting `Prepare` sends.

## Rules
- A build is untrusted until it is read: `Prepare` refuses a binding kind `Pack` never writes, so a hand-made archive can't reach something through RAS's account token.
- A workload's service is the Worker's script name. A version is a Workers version ID.
- `Apply` sends one version at 100% when there is no candidate or the weight is 0 or 100, and two versions otherwise. It returns nil or a plain error, never `*driver.Pending` or `*driver.Rejected`.
- Every call has a timeout: 15 seconds, or two minutes for a call that carries a bundle or assets. An answer is read up to 1 MiB.
- The API token goes in the `Authorization` header only. No error holds it.
- Query values travel as GraphQL variables, never as query text.
- `Prepare` reads the archive as untrusted: at most 256 MiB unpacked and 101,000 entries, regular files only, names that stay inside the archive, and only the entries `Pack` writes.
- `Prepare` sends `keep_bindings` for secrets, so secrets set on the Worker carry into the new version.
- `Options.Env` replaces or adds `plain_text` variables. Overriding a binding of another type is an error.
- `Pack` supports the wrangler settings its doc comment lists and refuses a config with any other. A setting RAS doesn't send must stop the pack, never vanish from the Worker.
- `Pack` writes no times or owners and sorts its entries, so the same build packs to the same bytes.

## Connections
- Imports: `pkg/driver` only.
- Used by: `cmd/ras`, which builds a `Driver` for each `cloudflare-workers` target and calls `Pack` from `ras release`.

## Gotchas
- A Worker can't be taken down by a release. For an empty split `Apply` returns `*driver.Kept`, and a first version that failed stays deployed until the next release replaces it.
- `settle` sets a Worker's workers.dev address, cron schedules and logging only while the Worker has no deployment. Later builds leave them as they are, so change them on Cloudflare.
- `ErrorRate` counts invocations the runtime marked as failed, such as an uncaught exception. A 5xx response the Worker's own code returns is not counted.
- Cloudflare's numbers arrive late and are sampled. A short window can give a zero `Sample` for a version that is serving, and that is not an error.
- `Sample` returns an error for a window that is not positive.
- `Prepare` holds the whole build in memory. Preparing the same build twice makes two versions.
- `assetHash` is cut from a SHA-256, not the BLAKE3 wrangler uses. Cloudflare only checks whether it has seen the name, so it must change whenever the bytes or the extension do.
