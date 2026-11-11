# cmd/ras

The `ras` binary. It wires the engine to its drivers and surfaces, and it is also the command line and the host agent's entry point. Layer: wiring.

## Owns
- `run`: picks the command. `serve`, `token`, `agent`, `plan`, `attach` and `ledger verify` run here. The rest go to `client`.
- `serveFile`: builds the drivers, meters, ledger, build store, engine, server and MCP handler from a `config.File`.
- `serve`: runs the HTTP server, the `Tick` loop (every second) and the `Observe` loop (every two minutes) until the context ends.
- `client`: the CLI against a running RAS over its HTTP API (`status`, `release`, `drill`, `retire`, `version push`, `adopt`, `rehearse`).
- `runAgent`: `ras agent`. It picks a `Runner`, gives the agent `agent.Docker` for container services and runs `agent.Agent`.
- `runPlan`: `ras plan`. It lists the services the repository describes (`manifest.Find`) and, for a service with no manifest, shows the one RAS would write (`plan.Drafts`). `-write` writes those drafts and never replaces a file. `-pipeline gitlab` writes the pipeline the manifests describe with `gitlab.Render`.
- `runAttach`: `ras attach`. In a checkout, it reads the manifests, finds the project on GitLab with the person's own token, hands the services to RAS at `POST /api/attachments` and points the project's pipeline at RAS with `gitlab.Projects`.
- `forge`: turns the settings' `forge` into what checks a pipeline's token and the actors the projects named there act as. A project that isn't named is looked up among the attached services (`engine.BuiltFrom`).
- `token`: prints a new token and the SHA-256 that goes in the settings file.

## Rules
- This is the only package that knows which concrete type fills which port. A new target kind is a new case in `serveFile`.
- `client` decides nothing. It sends what was typed and prints the answer.
- `ras release` packs with `cloudflare.Pack` or `hosts.Pack`, by the format the API reports for the service. With `-image` it packs nothing and hands RAS the image, which must be pinned by its digest, and each `-part NAME=IMAGE` goes with it as one of the version's parts.
- Routes added to the server's mux here: `POST /mcp`, `POST /agent/sync`, `GET /artifacts/{sha256}`, `GET /cli/` when `cli` is set, and `GET /forge/gitlab/pipeline.yml` when `forge` is set.
- A pipeline is believed only when its ID token checks out, its project's ID is in the forge's `projects` or is the origin of an attached service, and its branch is protected (`attached`). The project's path is never matched: another project can take a path, never an ID. Its actor is `gitlab:project-<id>`, of kind `ci`, tied to that project's services. A project without an ID or without services stops `ras serve` at startup.
- `ras plan -pipeline gitlab` writes jobs only for the services a push changed. `changed` asks git for the files between the commit before the push and this one; a first push, a clone too shallow to hold that commit, or no git at all means every service is treated as changed.
- `ras plan` and `ras plan -write` need no token and no running RAS. `ras plan -pipeline gitlab` is refused for a repository with no manifest: RAS guesses nothing in a pipeline. It asks RAS which services it takes from the project only on a run that may release, and writes a release job for no other.
- `ras attach` tells RAS before it touches GitLab, so a refusal by RAS changes nothing anywhere. `GITLAB_TOKEN` goes to GitLab only. A repository with no manifest is refused with how to draft one. A service is left out, with the reason printed, when it listens on a port another service of the repository listens on, or has a job after traffic: both wait for the platform to give each service its own port and for the engine to read the manifest itself.
- Until then, how an attached service runs is written here as a `hosts.Run`: the manifest's port published under the same number and probed, over HTTP when the manifest names a health path. A job the manifest marks `before` runs before each stage's traffic.
- An actor of kind `host` is not a `policy.Actor`. Its token only identifies it on `/agent/sync` and `/artifacts/`.
- The HTTP server has header, read, write and idle timeouts. Each tick has a 5 minute deadline, because a tick can include uploading a build to a target that has never run the service, and each `Observe` one minute.
- After a start, `Reassert` runs every ten ticks until it has returned nil once.
- A token is `ras_` plus 24 bytes from `crypto/rand`, in hex. RAS keeps only its SHA-256.

## Connections
- Imports: `internal/config` for settings and the environment, every other internal package except `internal/gates`, all four driver packages, `forges/gitlab` and `pkg/driver`, to wire them.
- Used by: people, pipelines and hosts, as the `ras` binary.

## Gotchas
- The tick's deadline covers one whole tick: the `Reassert` before it, every driver call of every release, and an upload at a stage's start.
- `client.call` waits up to 5 minutes, because `POST /api/versions` uploads the build to targets before it answers.
- `ras ledger verify FILE` reads the file without creating it and prints the last event's hash, which is the only way to tell that events were cut from the end.
- `GET /cli/` and `GET /forge/gitlab/pipeline.yml` need no token. Neither holds anything secret.
- The tests cover `ras plan`, `ras attach`, `ras release -image` and how a pipeline is matched to its project. `serve`, the rest of the forge wiring and the agent command are covered only by the packages they call and by the lab.
- An actor whose `kind` isn't person, agent, ci or host, and a Cloudflare target without a token, stop `ras serve` at startup with a message that names them.
