# internal/manifest

Reads the file in which a service says what it is: `ras.yaml`, in the service's folder. RAS follows that file and guesses nothing. Layer: core.

## Owns
- `Manifest`: one service as its repository describes it: its name, how it is built (`Build`) or the ready-made image it is (`Image`), what must pass first (`Checks`), where it answers (`Listens`), what is run to its end for a release (`Jobs`), the environment it runs with (`Settings`), what its image is started with (`Command`) and the folder it keeps for good (`Data`).
- `Parse(raw)`: reads one manifest and checks it. `Manifest.Write()`: the same manifest as the file it is read from.
- `Located`: a manifest and the folder it was found in. `Dockerfile()`, `Context()` and `JobDockerfile(job)` are its paths from the repository's root.
- `Find(repo fs.FS)`: every service of a repository: each folder that holds a manifest.
- `Located.TouchedBy(changed)`: whether a change to those files changed the service.

## Rules
- A manifest names no machine, host path or container flag. `Listens.Port` is the port inside the container; which port of a machine a service gets is the platform's business. Each kind of target turns the manifest into its own terms.
- A key the manifest doesn't know is an error, and so is a value that can't be followed. The error names the key, such as `listens.port`. In a file people review, a misspelt key must not pass as nothing.
- Paths in a manifest are relative to its folder and may point anywhere in the repository, so a Dockerfile can stay where it is. A path outside the repository, or one that isn't there, is refused.
- `Find` fails for the whole repository when one manifest can't be followed, with the file named. Two manifests may not describe the same service.
- A folder without a manifest is not a service, whatever else it holds.
- A change touches a service when it is to a file in the service's folder or in the folder its build reads, or to one of its own Dockerfiles, wherever it is kept. A service built from the whole repository is touched by every change. When what changed can't be told (`changed` is nil), every service is touched.
- `Before` and `After` are the two moments of a stage a job can run at: before the new version takes traffic, or once it takes all of it. A job's `On` lists the stages that run it; left out, every stage does.
- A `Setting` is one of three kinds: a plain value, which may be written as itself (`LOG_LEVEL: info`); `{from: NAME}`, the address of a service or of something the platform provides; or `{secret: NAME}`, a value the machine keeps under that name and which never enters the repository or RAS. `generate: true` lets the machine make the secret; without it a person provides it. Naming two kinds at once is refused, and so is `secret: true`, which names nothing. A secret that is only a part of the value, as a password is of a database's address, says the whole value under `as` with `{secret}` once; the machine that keeps the secret writes it in.
- A job is an image of its own (`dockerfile`) or the service's own image started another way (`command`), never both. A job runs at a moment of every stage's release (`when: before` or `after`) or on a schedule (`every: 24h`, between a minute and 30 days), never both. `Job.Interval` is that pace. `Trial` is a load test RAS drives at every new version on the stages it names (`rate`, `for`, `on`, `slower`, `errors`, `path`); it needs a port. `slower` and `errors` left out are the defaults; 0 means none.
- Names (of the service, its checks, jobs, stages and aliases) are lower-case letters, digits and dashes, and don't end in a dash: they become image and container names. A check isn't called `build`, `pin` or `release`, the names of the jobs the pipeline gives the service itself. A health or load-test path is at most 200 characters, as RAS takes it with a version, so a manifest that passes here is never refused there.
- A service is built here or is an image someone else made, never both. A ready-made image has nothing in the repository but its manifest, and no jobs.
- `Listens.Expect` is a text the health page must show, for a service whose address could answer with something else. `Setting.As` writes an address in the form a program needs, with `{address}` once: `redis://{address}`. `Release: on-request` makes every build wait to be asked for. `Listens.Public` makes the service a way in from outside, which needs a port. `Listens.Internal` makes it reachable by name only from inside, never with `Public`, and on a port. `Listens.Host` is its name under each stage's domain (letters, digits and dashes), and goes only with `Public` or `Internal`.
- A service that answers on no port, such as a worker, leaves `listens` out. `Needs` names services that must be live before it starts, for one that takes nobody's address. `Alias` is a second name the services of its repository reach it by: the name their code already uses, such as `db`.
- `Data` is a folder inside the container, written in full. What it holds outlives every release, rollback and retirement, and lives on one machine.
- Names of services, checks and jobs are lower-case letters, digits and dashes, at most 31 characters: they become job names, image names and container names.
- The package is pure: it reads an `fs.FS` and runs nothing. A manifest that isn't a file (a link to a device, a pipe) is refused, and none is read past its size limit.

## Connections
- Imports: `go.yaml.in/yaml/v3`, RAS's one dependency, pinned in `go.mod`. People edit this file by hand and comment it, which JSON doesn't allow.
- Used by: `internal/plan` (drafts a manifest for a service that has none), `forges/gitlab` (`Render` writes the pipeline a manifest describes) and `cmd/ras` (`ras plan`, `ras attach`).

## Gotchas
- Hidden folders, `node_modules`, `vendor`, `third_party` and `testdata` are not searched, and nothing deeper than six folders is.
- A manifest larger than 64 KB is refused.
- A service with no `Health` path is healthy when it takes a connection, which is all that can be asked of one that doesn't speak HTTP.
