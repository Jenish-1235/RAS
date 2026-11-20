# cmd/ras

The `ras` binary. It wires the engine to its drivers and surfaces, and it is also the command line and the host agent's entry point. Layer: wiring.

## Owns
- `run`: picks the command. `serve`, `token`, `agent`, `plan`, `attach`, `init`, `join` and `ledger verify` run here. The rest go to `client`.
- `serveFile`: builds the drivers, meters, ledger, build store, engine, server and MCP handler from a `config.File`.
- `serve`: runs the HTTP server, the `Tick` loop (every second) and the `Observe` loop (every two minutes) until the context ends.
- `tell` and `announce`: with a `chat` in the settings, a third loop hands the engine's `News` to `chats/slack` every two seconds, in order. A message that can't be sent is tried again, unless the chat refused it for good (`slack.Refused`), which is passed over so the news after it is still told; news older than an hour, or recorded before this start, is not sent.
- `client`: the CLI against a running RAS over its HTTP API (`status`, `release`, `drill`, `retire`, `version push`, `adopt`, `rehearse`).
- `runClusterAgent`: `ras agent -cluster`, the agent as a pod. The first time it joins with the code in `RAS_JOIN_CODE`, makes its own token and keeps it in a Secret beside itself.
- `runAgent`: `ras agent`. It picks a `Runner`, gives the agent `agent.Docker` for container services and runs `agent.Agent`.
- `runPlan`: `ras plan`. It lists the services the repository describes (`manifest.Find`) and, for a service with no manifest, shows the one RAS would write (`plan.Drafts`). `-write` writes those drafts, making their folders, never replaces a file and never writes outside the checkout. `-pipeline gitlab` writes the pipeline the manifests describe with `gitlab.Render`.
- `runAttach`: `ras attach`. In a checkout, it reads the manifests, asks RAS which GitLab it takes pipelines from (`GET /api/forge`), finds the project there with the person's own token, names the services to RAS at `POST /api/attachments` (with `-reason` when an agent attaches under a grant) and points the project's pipeline at RAS with `gitlab.Projects`.
- `forge`: turns the settings' `forge` into what checks a pipeline's token and the actors the projects named there act as. A project that isn't named is looked up among the attached services (`engine.BuiltFrom`).
- `token`: prints a new token and the SHA-256 that goes in the settings file.
- `client.pull`: `ras ledger pull FILE`. It takes the whole ledger from a running RAS, checks that every event follows the one before it, refuses a copy that doesn't continue the file it would replace (`ledger.Continues`: shorter, or another history), and only then replaces the file. A copy that doesn't replace it is removed.
- `runInit`: `ras init`, once on the server machine. It writes `/etc/ras/ras.json` (a group of machines and a stage for each name given, the GitLab, the first person by the hash of a new token), offers its own program under `/var/lib/ras-server/cli`, and starts `ras.service` as a user systemd makes for it. A machine that has the settings file is left alone. With `-token-file` the token goes to a new root-only file instead of the screen, so an agent that sets RAS up never sees it; a file already there is never overwritten. RAS's address and the GitLab's must be HTTPS: machines pipe RAS's join script into a root shell, and RAS trusts what GitLab's keys sign.
- `serve` lets the requests under way finish when it stops, for as long as the longest takes (`drainTime`, a build's upload); the systemd unit waits as long.
- `runJoin`: `ras join URL CODE`, on a machine. It makes the machine's token, sends RAS its hash with the code, keeps the token in `/etc/ras/agent.env` (mode 600) and starts `ras-agent.service`. `ras host add` asks RAS for the code and prints the line that runs this.

## Rules
- This is the only package that knows which concrete type fills which port. A new target kind is a new case in `serveFile`.
- `client` decides nothing. It sends what was typed and prints the answer.
- `ras release` packs with `cloudflare.Pack` or `hosts.Pack`, by the format the API reports for the service. With `-image` it packs nothing and hands RAS the image, which must be pinned by its digest, and each `-part NAME=IMAGE` goes with it as one of the version's parts.
- Routes added to the server's mux here: `GET /` and `GET /ui/` (the screen, `internal/ui`), `POST /mcp`, `POST /agent/sync`, `GET /artifacts/{sha256}`, `GET /cli/` when `cli` is set, `GET /join.sh` when `cli` and `publicUrl` are, and `GET /forge/gitlab/pipeline.yml` when `forge` is set.
- A pipeline is believed only when its ID token checks out, its project's ID is in the forge's `projects` or is the origin of an attached service, and its branch is protected (`attached`). The project's path is never matched: another project can take a path, never an ID. Its actor is `gitlab:project-<id>`, of kind `ci`, tied to that project's services. A project without an ID or without services stops `ras serve` at startup.
- `ras plan -pipeline gitlab` writes jobs only for the services that are due. On a run that may release, a service RAS takes from the project is due when its files changed since the commit RAS last took a build of it from (`ServiceView.Commit` in `/api/state`), and always when RAS never took one. So a service whose last pipeline failed is built again by the next push, whatever that push changed, and a pipeline run again for a commit RAS already has does nothing. Any other service, and every service on a run that may not release, is due when the push or merge request changed it. `changed` asks git for the files between two commits; a commit the clone doesn't hold, a first push, or no git at all means the service is treated as changed.
- `ras plan` and `ras plan -write` need no token and no running RAS. `ras plan -pipeline gitlab` is refused for a repository with no manifest: RAS guesses nothing in a pipeline. It asks RAS which services it takes from the project only on a run that may release, and writes a release job for no other.
- `ras attach` tells RAS before it touches GitLab, so a refusal by RAS changes nothing anywhere. `GITLAB_TOKEN` goes only to the GitLab RAS names at `GET /api/forge`, never to wherever `origin` points: origin only says which project it is, and must be a project on that GitLab (`gitlab.ProjectOn`), or nothing is sent. The refusal never repeats origin's address, which may hold a password. It says only which services there are and which project builds them. RAS answers with the port it gave each one.
- A repository that describes no service yet gets a merge request (`gitlab.Projects.Propose`, branch `ras/describe-services`) with a drafted manifest for each service RAS can build, its guesses and what it couldn't tell. Nothing is attached and the project's pipeline is left alone until that is merged, so the project's own pipeline keeps working meanwhile. In a repository that already describes some services, folders without a manifest are only named, and `-draft` opens the merge request for them.
- When standard input is a terminal (`terminal`), a person is first asked each drafted question that has choices or takes a value such as a health path, choices first, once even when several drafts share it (`settle`); Enter leaves it for the merge request, a wrong answer is asked again once. Each answer is written into the drafts by `plan.Choice.Apply` and listed in the merge request with the RAS actor's name. Nothing is sent until the last answer, so stopping partway changes nothing, and nobody is asked when a merge request is already open. Without a terminal (a pipeline, an agent) every question goes into the merge request, as before.
- `ras release -wait` follows the release until it ends, is paused, or waits for a person to approve (the core's `Explanation.Needs`): from then the pipeline's part is done and its job ends well.
- `ras init` takes its settings, and the token's file, away again when RAS can't be started, so it can be run again: left there, they would hold the hash of a token nobody was shown.
- `ras release -image` reads the service's manifest under `-dir`, as of the commit being built, and sends with the version where it listens and which of its parts are jobs before or after traffic. A manifest that can't be followed stops the release there.
- A machine is not a `policy.Actor`. Its token only identifies it on `/agent/sync` and `/artifacts/`, through `engine.Machine`, whether the settings name it or it joined.
- The HTTP server has header, read, write and idle timeouts. Each tick has a 5 minute deadline, because a tick can include uploading a build to a target that has never run the service, and each `Observe` one minute.
- After a start, `Reassert` runs every ten ticks until it has returned nil once.
- A token is `ras_` plus 24 bytes from `crypto/rand`, in hex. RAS keeps only its SHA-256.

## Connections
- Imports: `internal/config` for settings and the environment, every other internal package except `internal/gates`, all four driver packages, `forges/gitlab`, `chats/slack` and `pkg/driver`, to wire them.
- Used by: people, pipelines and hosts, as the `ras` binary.

## Gotchas
- The tick's deadline covers one whole tick: the `Reassert` before it, every driver call of every release, and an upload at a stage's start.
- `client.call` waits up to 5 minutes, because `POST /api/versions` uploads the build to targets before it answers.
- `ras ledger verify FILE` reads the file without creating it and prints the last event's hash, which is the only way to tell that events were cut from the end.
- `GET /cli/` and `GET /forge/gitlab/pipeline.yml` need no token. Neither holds anything secret.
- The tests cover `ras plan`, `ras attach`, `ras release -image` and how a pipeline is matched to its project. `serve`, the rest of the forge wiring and the agent command are covered only by the packages they call and by the lab.
- An actor whose `kind` isn't person, agent, ci or host, and a Cloudflare target without a token, stop `ras serve` at startup with a message that names them.
