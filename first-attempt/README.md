# RAS

Release Any System. RAS is the release step. A pipeline builds, runs one command, and is done:

```sh
ras release -service links
```

RAS takes the build, uploads it to where it runs, gives it to a few users, watches its numbers against the version it replaces, and either carries on to everyone or takes it back out, with nobody awake. People and AI agents use it through the same door, and everything either of them does is on the record.

One Go binary. No dependencies beyond the standard library and no database. It releases to **Cloudflare Workers** and to **bare metal and VMs**, as systemd units or as Docker containers.

## See what it makes of your repository

```sh
go run ./cmd/ras plan -dir /path/to/a/repository
```

RAS reads the repository and says what its pipeline should run and why, with the file behind each step. It needs no settings, no token and no running RAS, and it changes nothing. What it can't tell, it says. A repository that holds several services, each in a folder with its own Dockerfile, is listed one line per service, and its pipeline checks, builds and releases only the services a push changed.

## What it does

| | |
| --- | --- |
| **The whole release step** | The pipeline hands RAS a build and holds no credential for the target. RAS uploads it, including the first release of something that doesn't exist yet. |
| **Progressive rollout** | Traffic moves in steps and holds at each. On Workers a step is a share of requests; on hosts, a share of machines. |
| **Checks that decide** | The new version's error rate and p95 latency, against a limit or against the version it replaces. A failed check rolls back by itself. With too little traffic to judge, RAS waits; it never guesses. |
| **SLOs** | Each service is measured against its objective. When its error budget is spent, every stage of the next release needs a person. |
| **Drills** | RAS makes a broken copy of the running build and releases it on purpose. If the path catches it, the path is proven. No pipeline involved. |
| **Rehearsal** | The real engine plays a release on a copy of the ledger with a clock that jumps: how long if healthy, how far if broken. Touches nothing. |
| **Agents with grants** | An agent acts as itself over MCP, only within a grant, only until it expires, always with a reason. It can pause, object and drill. It can never approve, skip a wait or change grants. |
| **One sentence** | Every release says what it is doing, why, and what comes next. The CLI and agents read the same sentence. |
| **A ledger you can check** | Every event carries the hash of the one before. All state is the ledger replayed, so restarts are safe and any past moment can be shown exactly. |

## The least you have to say

A service needs a name and where it runs. Steps (10%, 50%, 100%, five minutes each) and checks (not noticeably worse than what it replaces) have defaults.

```json
{ "name": "links", "path": [{ "name": "production", "target": "cloudflare" }] }
```

Say more when you want more: `steps`, `checks`, `approval`, `soakSeconds`, an `slo`, or a `drill`. `ras.example.json` shows each.

## Run it for real

```sh
make build cli                    # ./ras, and dist/ras-* for pipelines and hosts
./ras token                       # once per person, agent, pipeline and host
cp ras.example.json ras.json      # put the hashes in, describe your services
./ras serve -config ras.json
```

Put it behind TLS. `deploy/aws` is a working example: one small EC2 instance, a certificate from Caddy, no SSH, and the target's credential read from Parameter Store at boot.

### Cloudflare Workers

```json
{ "name": "cloudflare", "kind": "cloudflare-workers", "accountId": "…", "tokenEnv": "CLOUDFLARE_API_TOKEN" }
```

The service name is the Worker's name. The pipeline builds as usual (`wrangler deploy --dry-run --outdir dist`), then:

```yaml
release:
  script:
    - curl -fsSL "$RAS_URL/cli/ras-linux-amd64" -o /usr/local/bin/ras && chmod +x /usr/local/bin/ras
    - ras release -service links
```

`ras release` reads `wrangler.jsonc` and `dist/`, and RAS does the upload. It supports KV, R2, D1 and service bindings, variables, static assets, cron schedules and version metadata. It refuses, by name, any setting it can't carry (Durable Objects, queues, routes), so nothing is dropped silently; such a Worker can still be uploaded with wrangler and pushed with `ras version push -ref`.

A Worker that is already live comes under RAS with `ras adopt -service links -tag 1.0.0 -ref <its version ID>`.

A service is taken down with `ras retire -service links -reason "..."`: every target on its path is told to run nothing, and its next release is a first release again. What its jobs changed, such as a database, is left as it is. A Worker can't be taken down by RAS; delete it at Cloudflare.

### Bare metal and VMs

```json
{ "name": "vms", "kind": "hosts",
  "services": { "hello": { "unit": "hello.service", "health": "http://127.0.0.1:8080/api/health" } } }
```

Each host is an actor of kind `host` with its own token. On the host:

```sh
RAS_URL=https://ras.example.com RAS_AGENT_TOKEN=… ras agent -dir /var/lib/ras
```

`ras release -service hello -dir ./build` packs the folder and hands it to RAS. Hosts fetch it from RAS, refuse it if its SHA-256 differs, unpack it, switch a symlink and restart the unit. RAS never connects to a host and holds no host credential. Old releases stay on disk, so going back is instant.

A service can run as a Docker container instead. Its entry in the target's services has a `container` (`publish`, `envFile`, `volumes`) in place of a `unit`, and the pipeline hands RAS the image it pushed, pinned by its digest:

```sh
ras release -service hello -image registry.example.com/hello@sha256:…
```

The host pulls the image with its own registry login, replaces the container named `ras-hello` and checks its health. The service's settings and secrets stay in `envFile` on the host.

A stage's steps are done in order, and a step is either a traffic weight or a job that is run to its end: `"steps": [{"run": "migrate"}, {"weight": 50, "holdSeconds": 60}, {"weight": 100, "holdSeconds": 60}]`. A job is one of the version's parts. A `Dockerfile.migrate` beside the service's Dockerfile is built as the part `migrate` and handed over with the service (`-part migrate=<image>`), and a job after a traffic step is a test of the new version. One host of the stage runs the job, once, with the service's settings. If it fails the release rolls back, and a version that came without the part is refused at hand-over. Going back never reruns a job and never undoes it, so a migration must suit both the old version and the new one.

### No pipeline to write

RAS reads a repository and works out its checks and its build. Run it anywhere to see what it understood, with the file behind each step:

```sh
ras plan
```

With a forge in the settings, RAS serves one pipeline for every project at `/forge/gitlab/pipeline.yml`. A project whose CI/CD configuration file is that address needs no pipeline file: each run reads the code, writes its own pipeline and runs it. `ras attach` sets it for you. Python, Node and Go are understood, and the build is the image a `Dockerfile` at the root describes.

### Attach a repository in one step

Say once which stages a service goes through, in RAS's settings:

```json
"path": [{ "name": "staging", "target": "staging" },
         { "name": "production", "target": "vms", "approval": true }]
```

Then, in a checkout of any repository on your GitLab:

```sh
export RAS_URL=https://ras.example.com RAS_TOKEN=…   # yours, as a person
export GITLAB_TOKEN=…                                # yours: api scope, Maintainer on the project
ras attach
```

RAS reads the checkout, and every folder with a Dockerfile becomes a service, named after its folder. A repository that is one service is named after its project, or `-service NAME`. Each service takes the path above, with the port its Dockerfile exposes published and probed, and a `Dockerfile.migrate` beside it run as a job before each stage's traffic. The project's pipeline becomes RAS's, so the next push to the default branch is checked, built and released. Nothing is written to the repository, RAS isn't restarted, and your GitLab token goes to GitLab only.

What no file shows, the repository says once in `.ras.json`, in the service's folder: `{"run": {"container": {"publish": ["80:8080"], "envFile": "/etc/shop/shop.env"}, "health": "http://127.0.0.1/healthz"}}`. `ras attach` prints each service it left out and what it needs: one with no Dockerfile, one that exposes no port, or several that expose the same one. Run it again whenever the repository gains a service.

Attaching is recorded in the ledger like every other change, and only a person can do it. Services in the settings file still work and can't be attached over.

### Pipelines without a stored secret

With GitLab, a pipeline needs no RAS token. Name your GitLab in the settings. An attached project's pipelines may release the services attached from it; `projects` does the same for services in the settings file:

```json
"forge": { "kind": "gitlab", "url": "https://gitlab.example.com",
           "projects": [{ "id": "42", "path": "platform/links", "services": ["links"] }] }
```

The release job asks GitLab for an ID token made out to RAS:

```yaml
release:
  id_tokens:
    RAS_ID_TOKEN: { aud: https://ras.example.com }
  script:
    - ras release -service links -image "$IMAGE"
```

GitLab signs a short-lived statement of which project and branch the job runs for, and RAS checks the signature against the keys GitLab publishes. A project is known by its ID, never by its path: a path can be freed and taken by another project. A job on a branch GitLab doesn't protect is refused, and so is a project releasing a service that isn't its own. Nothing is copied into GitLab's variables, so there is nothing there to leak or rotate.

### Agents

Point an MCP client at `https://your-ras/mcp` with the agent's token. `skills/release-reviewer/SKILL.md` is the playbook for reviewing a release.

## How it's built

```
pipeline ── ras release ─┐
people ───── ras ────────┴─▶ HTTP API ─┐
agents ───────────── MCP ──────────────┼─▶ engine ─▶ policy   who may do this?
                                       │      │  ─▶ gates    is the new version healthy?
                                       │      │  ─▶ ledger   write it down, then it's true
                                       │      ▼
                                       │   driver ports: Apply(split) · Run(job) · Prepare(build) · Sample(version)
                                       │      ▼
                                       └─ cmd/ras wires:  cloudflare · hosts · simulator
                                                               ▲
                                            `ras agent` on each host calls in; RAS never calls out to a host
```

Every package has a `README.md`. Three ideas carry most of the weight:

- **A driver states what should be true** ("10% on the new version"), not what to do. Stating it twice is harmless, so RAS can retry after a timeout or a crash without knowing whether the first call landed.
- **Apply has four answers.** Done; still getting there; this version doesn't work here (roll back now); and unknown (retry, then pause for a person). One contract fits an API call that takes a second and a fleet that takes minutes.
- **State changes in one function.** Commands validate and write events; `apply` is the only code that changes state. A restart, a rehearsal and a look at last Tuesday are all the same replay.

## What is proven and what isn't

| | |
| --- | --- |
| Engine, policy, ledger, SLOs, reviews, drills, rehearsal, API, MCP, CLI | Covered by tests (`make test`). |
| Cloudflare Workers | **Run for real**: a GitLab pipeline handed builds to RAS on EC2, RAS uploaded and released them 10% → 50% → 100% with Cloudflare's own deployment list matching at each step, rolled back a deliberately slow build at 10%, and passed a drill started by an agent over MCP. A first release of a new Worker was also run for real. |
| Hosts, as Docker containers | **Run for real** on four machines behind a self-hosted GitLab: a repository with no pipeline file was linted, tested with a database beside it, built into two images and released through staging, canary and production, with its migration run once per stage. A failing migration stopped a release at staging with the old version untouched, and a broken build was rolled back by itself. |
| Hosts, as systemd units and plain processes | Tested with real downloads, digests, unpacking and symlink switches against pretend services. **Not yet run on real machines.** |
| A host switching versions | The old container stops before the new one is ready, so one host fails requests for under a second on a healthy release, and for as long as the health check takes on a broken one. |
| Judging on hosts | The numbers are each host's health probes, not user traffic. |
| Cloudflare numbers | Arrive a minute or two late, so holds on Workers should be minutes. The error count is uncaught exceptions, not 5xx responses a Worker returns on purpose; the p95 check is what catches a slow build. |
| Cron schedules, logging and the workers.dev address | Set when RAS first releases a Worker and left alone after, so a changed schedule has to be changed on Cloudflare. |
| Left out for now | A dashboard, freeze windows, several targets per stage, GitLab notes and statuses, several services in one repository, sign-in beyond tokens, clean-up of old builds and images. |
