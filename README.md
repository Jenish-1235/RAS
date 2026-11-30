# RAS

Release Any System. RAS is the release step. A pipeline builds, runs one command, and is done:

```sh
ras release -service links
```

RAS takes the build, uploads it to where it runs, gives it to a few users, watches its numbers against the version it replaces, and either carries on to everyone or takes it back out, with nobody awake. People and AI agents use it through the same door, and everything either of them does is on the record.

One Go binary and no database. Its one dependency beyond the standard library is a YAML parser, for the file a service describes itself in. It releases to **Cloudflare Workers**, to **bare metal and VMs** as systemd units or Docker containers, and to **Kubernetes** (tried on k3s).

The guide, from what RAS is to a running server, is in [`docs/`](docs/README.md).

## See what it makes of your repository

```sh
curl -fsSL https://ras.devcat.site/install.sh | sh   # or: make build, in a checkout
ras plan -dir /path/to/a/repository
```

`install.sh` puts the `ras` for your machine (Linux or macOS, amd64 or arm64) on your PATH after checking it against the published `SHA256SUMS`; the builds are at `https://ras.devcat.site/dl/`.

RAS reads the repository and shows the `ras.yaml` it would write for each service: what it is built from, what is checked first, where it listens, and what runs before its traffic. Beside each file it lists what it guessed and why, and what it couldn't tell. It needs no settings, no token and no running RAS, and it changes nothing. `-write` puts the files in the checkout for you to review and commit.

## What it does

| | |
| --- | --- |
| **The whole release step** | The pipeline hands RAS a build and holds no credential for the target. RAS uploads it, including the first release of something that doesn't exist yet. |
| **Progressive rollout** | Traffic moves in steps and holds at each. On Workers a step is a share of requests; on hosts, a share of machines. |
| **Checks that decide** | The new version's error rate and p95 latency, against a limit or against the version it replaces. A failed check rolls back by itself. With too little traffic to judge, RAS waits rather than pass the step, and 15 minutes after the hold it pauses for a person; one who ends the wait early passes the step on whatever traffic there was, and the ledger says it wasn't judged. On hosts the numbers are health probes, not user traffic (see what is proven). |
| **SLOs** | A service with an `slo` is measured against it on its last stage. When its error budget is spent, every stage of the next release needs a person. On hosts the budget is read from the last minute of health probes, whatever the window says. |
| **Drills** | A broken build is released on purpose. If the path catches it, the path is proven. On Workers RAS makes the broken copy itself from the service's `drill.env`, with no pipeline; on hosts a broken build is pushed with `ras version push -drill`; container services can't be drilled yet. |
| **Rehearsal** | The real engine plays a release on a copy of the ledger with a clock that jumps: how long if healthy, how far if broken. Touches nothing. |
| **Agents with grants** | An agent acts as itself, only within a grant, until the grant expires or a person takes back a permanent one, always with a reason. A grant can let it start, pause, resume and roll back releases, review, drill and attach. It can never approve, skip a wait, add a machine or change grants. |
| **One sentence** | Every release says what it is doing, why, and what comes next. The CLI and agents read the same sentence. |
| **A ledger you can check** | Every event carries the hash of the one before, so a changed event breaks the chain. Releases, versions, grants and machines are the ledger replayed, so a restart is safe and what ran at any past moment can be shown. The hash has no key: it catches mistakes and tampering by anyone who can't rewrite the whole file, and a cut-off end is found only against an earlier copy. Health readings and host reports live in memory and are read again after a restart. |

## The least you have to say

A service needs a name and where it runs. Steps (10%, 50%, 100%, five minutes each) and checks (not noticeably worse than what it replaces) have defaults.

```json
{ "name": "links", "path": [{ "name": "production", "target": "cloudflare" }] }
```

Say more when you want more: `steps`, `checks`, `approval`, `soakSeconds`, an `slo`, or a `drill`. `ras.example.json` shows them.

## Run it for real

On the machine that will be the RAS server, a Linux machine with systemd:

```sh
curl -fsSL https://ras.devcat.site/install.sh | sudo sh
sudo ras init
```

`ras init` finds out what it can, such as the machine's tailnet name, and asks the rest one line at a time: RAS's address, your GitLab, the stages, your name. Nothing changes until the last answer. It writes `/etc/ras/ras.json`, starts RAS as a service on `127.0.0.1:7300`, and puts it behind HTTPS itself: with `tailscale serve` on a tailnet, or elsewhere, on a machine with apt and no web server, by installing Caddy if you say yes. A web server it finds is left alone, and it tells you what to add. It ends with the address to open and shows your token once; `-token-file /root/ras-token` writes the token to that root-only file instead.

With flags it asks nothing, for scripts and agents: `ras init -url https://ras.example.com -gitlab https://gitlab.example.com -stages staging,production -token-file /root/ras-token`. It still sets up `tailscale serve` when the address is the machine's tailnet name, and installs nothing otherwise. RAS sends a token only over HTTPS, or over plain HTTP to the machine it runs on, so an `http://` address for RAS or for GitLab is refused. `ras init` offers machines and pipelines the `ras` program for its own kind of CPU only; put the other kind beside it in `/var/lib/ras-server/cli` if they differ.

Then, from your own machine, with `RAS_URL` and `RAS_TOKEN` set (and your own `GITLAB_TOKEN` for `ras attach`), or on RAS's screen, which opens with the same list until everything is in place:

```sh
ras host add -target staging      # prints one line to run on the machine
ras attach                        # in a checkout of each repository
ras check                         # what RAS still needs around it, each with what to do
```

The line `ras host add` prints works once, for 15 minutes. Run on a machine, it fetches the `ras` program from RAS, makes the machine's own token there, registers only the token's hash, and starts the agent. RAS never connects to a machine and never holds a machine's token. No settings are edited and RAS isn't restarted.

To run it by hand instead: `make build cli`, copy `ras.example.json` to `ras.json`, put in the hashes `./ras token` prints, and `./ras serve -config ras.json`. `deploy/aws` is a working example on one small EC2 instance, with a certificate from Caddy and no SSH.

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

`ras release` reads `wrangler.json` or `wrangler.jsonc` (not `wrangler.toml`) and `dist/`, and RAS does the upload. It supports KV, R2, D1 and service bindings, variables, static assets, cron schedules and version metadata. It refuses, by name, any setting it can't carry (Durable Objects, queues, routes, `env` sections), so nothing in the file is dropped silently, except that cron schedules, logging and the workers.dev address are set only on a Worker's first release and later changes to them are not applied; such a Worker can still be uploaded with wrangler and pushed with `ras version push -ref`.

A Worker that is already live comes under RAS with `ras adopt -service links -tag 1.0.0 -ref <its version ID>`.

A service is taken down with `ras retire -service links -reason "..."`: every target on its path is told to run nothing, and its next release is a first release again. Once nothing of it runs, it leaves `ras status` and the screen; its releases and their history stay. A retired service can be attached from another project, which builds it from then on: how a repository moves. What its jobs changed, such as a database, is left as it is. A Worker can't be taken down by RAS; delete it at Cloudflare.

### Bare metal and VMs

```json
{ "name": "vms", "kind": "hosts",
  "services": { "hello": { "unit": "hello.service", "health": "http://127.0.0.1:8080/api/health" } } }
```

Each host is an actor of kind `host` with its own token. On the host:

```sh
RAS_URL=https://ras.example.com RAS_AGENT_TOKEN=… ras agent -dir /var/lib/ras
```

`ras release -service hello -dir ./build` packs the folder and hands it to RAS. Hosts fetch it from RAS, refuse it if its SHA-256 differs, unpack it, switch a symlink and restart the unit. RAS never connects to a host and holds no host credential. Old releases stay on disk, so going back needs no download, only a restart and a health check. Nothing is cleaned up yet, so old releases and images use disk until removed by hand.

A service can run as a Docker container instead. Its entry in the target's services has a `container` (`publish`, `envFile`, `volumes`) in place of a `unit`, and the pipeline hands RAS the image it pushed, pinned by its digest:

```sh
ras release -service hello -image registry.example.com/hello@sha256:…
```

The host pulls the image with its own registry login, replaces the container named `ras-hello` and checks its health. The service's settings and secrets stay in `envFile` on the host. A `publish` such as `8080:80` answers on the machine's own addresses only, loopback and Docker's gateway; to put a port on every address on purpose, write the address: `0.0.0.0:8080:80`.

A stage's steps are done in order, and a step is either a traffic weight or a job that is run to its end: `"steps": [{"run": "migrate"}, {"weight": 50, "holdSeconds": 60}, {"weight": 100, "holdSeconds": 60}]`. A job is one of the version's parts. A `Dockerfile.migrate` beside the service's Dockerfile is built as the part `migrate` and handed over with the service (`-part migrate=<image>`), and a job after a traffic step is a test of the new version. One host of the stage runs the job with the service's settings. A job never runs twice at once. If that host stops calling in before it was sent the job, another host is given it; once it was sent, RAS waits for that host to come back and say how the job ended, and pauses the release for a person after 20 minutes. If the host's agent started again and the job is gone, it is reported failed, as it may have run: RAS never runs it again on its own. If it fails the release rolls back, and a version that came without the part is refused at hand-over. Going back never reruns a job and never undoes it, so a migration must suit both the old version and the new one.

### A service says what it is

Each service has one file, `ras.yaml`, in its own folder. RAS follows it and guesses nothing, so a pipeline never changes because a file moved.

```yaml
service: cart
build:
  dockerfile: src/Dockerfile      # anywhere in the repository; nothing has to move
  context: src
checks:
  test:
    image: mcr.microsoft.com/dotnet/sdk:10.0
    run: [dotnet test]
release: on-request               # leave out to release every build as it arrives
listens:
  port: 7070                      # inside the container
  health: /healthz                # leave out for a service that doesn't speak HTTP
  expect: Cart is ready           # a text that page must show
jobs:
  migrate: { dockerfile: Dockerfile.migrate, when: before }          # before the new version takes traffic
  # or, a service that migrates with its own binary: its own image, run another way
  # migrate: { command: [cart, migrate], when: before }
  smoke:   { dockerfile: Dockerfile.smoke, when: after }             # a test of it, once it has
  load:    { dockerfile: Dockerfile.load, when: after, on: [staging] }   # only where it belongs
  digest:  { dockerfile: Dockerfile.digest, every: 24h }                 # on a schedule, against the live version
trial: { rate: 50, for: 30s, on: [staging] }   # a load test of every new version, held against the one before
settings:
  LOG_LEVEL: info                 # a plain value
  REDIS_ADDR: { from: redis }     # the address of something the stage provides
  CATALOG_ADDR: { from: catalog } # or of another service
  CACHE_URL: { from: redis, as: "redis://{address}/0" }   # written the way the program wants it
  SELF_URL: { from: cart, as: "http://{address}" }        # its own address, for its tests
  PAYMENT_KEY: { secret: payment-key }                    # a person puts it on the machine
  TOKEN_SECRET: { secret: token-secret, generate: true }  # the machine makes it, once
  DATABASE_URL: { secret: db-password, generate: true, as: "postgres://cart:{secret}@db/cart" }  # a secret inside a larger value
```

A service that is a ready-made image names it in place of a build, and may say what it is started with and which folder it keeps:

```yaml
service: redis
image: redis:7.4-alpine
command: [redis-server, --appendonly, "yes"]
listens: { port: 6379 }
data: /data                      # outlives every release, rollback and retirement
```

The service people reach from outside, a shop's storefront say, is each stage's way in: `listens: { port: 8080, public: true }`. On machines it answers on port 80 too, over plain HTTP, through `ras router`: a small reverse proxy on each machine, its own systemd unit with no privilege but that port, which the agent puts in place when it starts and gives its routes in `/etc/ras-router/routes.json`. A service that was the way in before the router keeps port 80 until its next release. On a cluster it answers on a load balancer. A hosts target with a `domain` (`"domain": "staging.example.com"`) can have many public services, each reached by its own name: `<service>.<domain>`, or `listens.host` in the manifest (`host: www` for `www.staging.example.com`). A second service asking for a name another holds on a stage is refused when its build is handed over. A target without a domain has one way in, taken by every name. A service the team alone should open, an admin screen say, is `listens: { port: 8080, internal: true }`: it gets a name the same way, but its stage's target must also name its `edge` (`"edge": ["100.80.1.5"]`), the address its public way in reaches the machines from. The router answers an internal name only to a request that didn't come from the edge and doesn't say it was forwarded; anything else gets the same 404 as a name that doesn't exist. Point the stage's names at its machines in the team's own DNS. The machines' firewall must let in port 80 only from the edge and the team's networks. The platform ports (20000-29999) answer only on the machine itself, so an internal service's platform port can't be reached from outside to get past the router's rule. A cluster can't be routed by name yet (that needs an Ingress): a stage whose machine is a cluster keeps no domain, and a release asked to name a service there stops, saying so. Giving a stage a domain restarts no container: the routes change, not the way the services run.

A worker, which answers on no port, leaves `listens` out and is healthy while it stays up. A service that needs another without taking its address says so, and one whose neighbours already know it by a name says that too:

```yaml
service: vote-worker
build: { dockerfile: Dockerfile }
needs: [vote-db, vote-redis]     # live on a stage before this starts there
```

```yaml
service: vote-db
image: postgres:15-alpine
alias: db                        # what the other services of this repository call it
listens: { port: 5432 }
data: /var/lib/postgresql/data
```

The services of one repository share a network of their own on each machine, so those names reach the right service and no other repository's.

RAS releases the image by its digest, through the same stages as anything else. Data lives on one machine, so a service that keeps it is refused on a stage with several. A service waits to start on a stage until what it takes addresses from is live there, so a store, a bridge and an app pushed together come up in that order. If nothing is bringing what it needs to that stage after 15 minutes, the release pauses and says what to release first.

With `trial`, RAS itself puts every new version under load on the stages named, once they have moved all their traffic: so many requests a second (20 when left out, for 20 seconds) at the health path, `/` without one, or `path`, from the machine the version runs on. It measures what failed and the 50th, 95th and 99th percentile, and rolls the release back when more than `errors` percent failed (1 when left out; 0 means none may) or the 95th percentile is more than `slower` percent, and more than 5 ms, worse than the last other version that passed there (50 when left out). A version's first trial has nothing to compare with. Every run is recorded, so the screen shows how the service answered the same load release after release.

`ras plan` drafts it for every service that has none, with what it guessed and what it couldn't tell; `-write` writes the drafts and prints only what it couldn't tell. A repository with a Compose file is drafted from it: one manifest for each of its services (services under a profile are left out, and one that runs once becomes a job of another), with its build or image, port, health path, command, settings, secrets, what it needs and the data it keeps. Compose's `build.target` is not followed: the Dockerfile's last stage is built. Dockerfiles and code beside a Compose file are read too: a published image named like the repository is asked about (build it here, or release the image), a Dockerfile that exposes several ports or declares a VOLUME is asked which port and whether it is data, a read-only mount is never taken for data, a Dockerfile Compose doesn't build is drafted and asked about, and code RAS can't build is named, never dropped without a word. A service Compose publishes on the machine's port 80 is drafted as the way in; one published on another port is asked about, as is a folder of the machine mounted into a service and a service with no health page. Without Compose, a Dockerfile at the root makes the repository one service; otherwise every folder with a Dockerfile, up to three levels down, is a service, and Kubernetes manifests the repository keeps fill in how each runs: its port, health path, settings and data, the address of each service it calls, and a service of its own for an image it runs but doesn't build, such as a Redis. Review it and commit it like code. A key RAS doesn't know is an error that names the key. One manifest that can't be read fails every service of the repository.

### No pipeline to write

With a forge in the settings, RAS serves one pipeline for every project at `/forge/gitlab/pipeline.yml`. A project whose CI/CD configuration file is that address needs no pipeline file: each run reads the manifests and writes its own pipeline, for the services that changed since RAS last took a build of them. A service whose last pipeline failed is therefore built again by the next push, even one that didn't touch it. `ras attach` sets that address for you, and switches the project's CI/CD on, for its members only, when it was off. A repository with no manifest gets a pipeline whose one job fails with how to draft one. RAS takes builds only from a protected branch or tag, so the default branch must be protected; other branches and merge requests are checked and built but not released.

### Attach a repository in one step

Say once which stages a service goes through, in RAS's settings:

```json
"path": [{ "name": "staging", "target": "staging" },
         { "name": "production", "target": "vms", "approval": true }]
```

Then, in a checkout of a repository:

```sh
export RAS_URL=https://ras.example.com RAS_TOKEN=…   # yours, as a person
export GITLAB_TOKEN=…                                # yours: api scope, Maintainer on the project; sent only to RAS's GitLab
ras attach
```

The first time, the repository describes no service, so `ras attach` drafts a `ras.yaml` for each one it can build and opens a merge request with them, with what it guessed and what it couldn't tell. Run in a terminal, it first asks you what it knows the possible answers to, such as which service people open, and writes your answers in, with your name; press Enter to leave a question for your team. Nothing else changes until your team merges it. Run `ras attach` again after the merge.

Every service the repository describes takes the path above, and RAS gives each a port of its own on the machines, from 20000, which it keeps for good. So ten services can all listen on 8080 inside their containers. The project's pipeline becomes RAS's, and the next push to the default branch is checked, built and released. RAS isn't restarted, and your GitLab token goes to GitLab only. Run it again whenever the repository gains a service.

Every build brings how it runs with it, from the manifest of its own commit, so a changed port or a new migration is released stage by stage and rolled back with the code. A service's `settings` are its environment. The address of another service is the machine it runs on and that service's port, so it never changes between releases. Where a stage keeps things RAS doesn't release, such as a database, the target says once: `"provides": { "redis": "redis.internal:6379" }`. A build is refused when it is handed over if an address it asks for is neither a service RAS gave a port nor something a target provides. If it is a RAS service that isn't on one of its stages, the release waits at that stage until it is, with no time limit yet. A host refuses a version that needs a secret it doesn't hold and may not make.

On a host, a service runs as the container `ras-<service>` on its repository's Docker network, `ras-<GitLab project ID>`, where that repository's other services reach it by its name or alias. Every service is also reached on its platform port, on the machine's own addresses only: loopback, where the agent asks its health, and Docker's bridge gateway, where other repositories' services reach it as `ras-host`. Never on every address, so a store is never on the internet, firewall or not; to reach one from a laptop, use an SSH tunnel (`ssh -L 5432:127.0.0.1:20013 machine`). Until the agent has found the gateway, a port answers on loopback alone. A service run as a program or a systemd unit binds its own port, which RAS can't narrow.

A secret never enters the repository or RAS. The machine keeps it in `/etc/ras/secrets` (a cluster in a Secret of the repository's namespace), under the project that names it, so two services of one repository that name the same secret get the same value and no other repository can reach it. With `generate: true` the machine makes the secret the first time it is needed. Without it a person must have put the value on every machine of every stage, and a version is refused where it is missing. RAS has no way yet to hand out or rotate a secret. A secret a machine makes is that machine's own, so a service that has one is refused on a stage with several machines, as a service that keeps data is.

A repository whose services belong on some stages only says which: `ras attach -stages staging,canary`.

Attaching is recorded in the ledger like every other change. A person can do it, and so can an agent a person has let attach those services by name, for a while: `ras attach -reason "the team asked for it"` with the agent's token. Services in the settings file still work and can't be attached over.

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
    - ras release -service links -image "$IMAGE"   # pinned by digest: registry/links@sha256:…
```

GitLab signs a short-lived statement of which project and branch the job runs for, and RAS checks the signature against the keys GitLab publishes. A project is known by its ID, never by its path: a path can be freed and taken by another project. A job on a branch GitLab doesn't protect is refused, and so is a project releasing a service that isn't its own. Nothing is copied into GitLab's variables, so there is nothing there to leak or rotate.

### Kubernetes

A cluster joins the way a machine does, and RAS holds no credential for it. Only k3s has been tried; EKS, GKE and AKS should join the same way but haven't been run. The agent's role can read Secrets and change Deployments in every namespace, so the cluster trusts RAS as far as it trusts that agent. Name a group of machines for it in the settings (`{"name": "cluster", "kind": "hosts"}`) and a stage that uses it, then:

```
ras host add -target cluster -cluster
kubectl apply -f https://ras.example.com/cluster.yaml
kubectl -n ras-system create secret generic ras-join --from-literal=code=CODE
```

An agent starts in the cluster, makes its own token there and calls in. Each repository's services get a namespace of their own. A service is a Deployment and a Service on the port the platform gave it, its secrets are a Secret of that namespace, its data is a claim that no release removes, and its jobs are Jobs. Each service runs as one pod. A pod is replaced only once its successor is ready, so a switch has no gap, except for a service that keeps data, whose one pod is stopped first. Pods get no CPU or memory limits yet. Put a pull secret named `ras-registry` in `ras-system` for a private registry.

Every pod is held to what production expects without the manifest saying so: ready is asked on the health page and alive only on whether it listens; a container can gain no privilege and holds no token for the cluster; a namespace lets in only its own pods, the `ras-system` namespace, and a service of another repository whose settings name the address of the one it calls, as far as the cluster's network plugin enforces network policies. The way in is a load balancer open to anyone on its port.

### Backup and restore

What RAS decided and did is its ledger: one file of events, each carrying the hash of the one before. A backup is a copy of that file, the settings file, and the builds RAS was handed (the `builds` folder, next to the ledger unless set); a ledger alone restores every release and grant, but a release that still needs a build it no longer has can't go on.

```
ras ledger pull /backups/ras-ledger.jsonl     # from any machine, as a person; run it on a timer
ras ledger verify /backups/ras-ledger.jsonl   # anywhere, any time
```

`pull` checks the copy before it replaces the file, and refuses a copy that is shorter than the one it has. To restore, put the file where the settings' `ledger` points and start RAS: it replays the events and carries on, in the middle of a release if it was in one. Machines and clusters call in again by themselves. While RAS is down, everything that runs keeps running and releases wait, including a canary that is failing: it keeps its share of traffic until RAS is back to roll it back.

### Telling your team's chat

RAS tells one channel what happens to releases: one that starts, stands ready and waits for approval, is paused, is rolled back and why, or goes live, and a scheduled job that failed. It is also told, once, about a rollback still failing after 15 minutes and a scheduled job that hasn't ended after 20. Make an incoming webhook for the channel (Slack's, or Mattermost's, which takes the same), put its address in an environment variable of the server, and name that variable:

```json
"chat": { "kind": "slack", "webhookEnv": "RAS_CHAT_WEBHOOK" }
```

The address is a secret, because whoever has it can post to the channel: it is never in the settings file, in a log or in an error. With `publicUrl` set, each message links to RAS's screen. RAS only posts. It takes no commands from the chat: people and agents act through the API and MCP, where every action is checked and recorded.

### The screen

Open RAS's address in a browser and paste your token. Each page opens with the answer to one question in a sentence: what is moving or waiting for you now, what runs where, every release step by step with its numbers charted as it moves, the machines, what agents may do, and the ledger with a check that its chain is whole. `⌘K` jumps to any service or one of the 30 latest releases. What you may do there (approve, pause, roll back, release a waiting build, grant an agent, add a machine) is what the API allows you and nothing else.

The page is part of the binary and fetches nothing from outside, so it works on a network with no way out. Its source is in `web/`; `make ui` builds it into `internal/ui/app`.

### Agents

Point an MCP client at `https://your-ras/mcp` with the agent's token. An agent works in three layers: the commands and the pipeline do everything that can be done by rule, the MCP tools and the HTTP API are what it may ask of RAS with its token (attaching is a command, not a tool), and a skill is the judgement in between, written down. No skill has yet been followed end to end by a real agent. The skills are in `skills/`:

| Skill | When |
| --- | --- |
| `set-up-ras` | RAS itself is to be installed: the agent works in the person's terminal, keeps every token out of its output and stops at each change to a machine |
| `read-the-platform` | someone asks what runs where, or what is moving or waiting |
| `describe-a-service` | a repository needs its `ras.yaml` written or corrected: RAS drafts by rule, the agent answers what RAS couldn't tell, a person merges |
| `attach-a-repository` | a repository is to be put under RAS, for the services a grant names |
| `release-on-request` | a person asks for a version to be released; the agent starts it, follows it and reports |
| `release-reviewer` | a release waits for approval and a second opinion is wanted |
| `explain-a-rollback` | a release was taken back and someone asks what happened |

An agent does only what a person's grant names, on the services it names, until it expires or, for a grant made permanent, until a person takes it back, and always says why: start a release, pause, resume, roll back, run a drill, review, or attach a repository's services. It can never approve, end a wait early, add a machine or change a grant. Every change it asks for, allowed or refused, is in the ledger; what it reads is not.

## How it's built

```
pipeline ── ras release ─┐
people ───── ras ────────┴─▶ HTTP API ─┐
agents ───────────── MCP ──────────────┼─▶ engine ─▶ policy   who may do this?
                                       │      │  ─▶ gates    is the new version healthy?
                                       │      │  ─▶ ledger   write it down, then it's true
                                       │      ▼
                                       │   driver ports: Apply(split) · Run(job) · Prepare(build) · Sample(version) · Try(load)
                                       │      ▼
                                       └─ cmd/ras wires:  cloudflare · hosts · simulator
                                                               ▲
                                            `ras agent` on each host calls in; RAS never calls out to a host
```

Every package has a `README.md`. Three ideas carry most of the weight:

- **A driver states what should be true** ("10% on the new version"), not what to do. Stating it twice is harmless, so RAS can retry after a timeout or a crash without knowing whether the first call landed.
- **Apply has five answers.** Done; still getting there; this version doesn't work here (roll back now); kept (this target can't stop what runs, such as a Worker); and unknown (retry, then pause for a person). One contract fits an API call that takes a second and a fleet that takes minutes.
- **State changes in one function.** Commands validate and write events; `apply` is the only code that changes recorded state. A restart, a rehearsal and a look at last Tuesday are all the same replay.

## What is proven and what isn't

| | |
| --- | --- |
| Engine, policy, ledger, SLOs, reviews, drills, rehearsal, API, MCP, CLI | Covered by tests (`make test`). |
| Cloudflare Workers | **Run for real**: a GitLab pipeline handed builds to RAS on EC2, RAS uploaded and released them 10% → 50% → 100% with Cloudflare's own deployment list matching at each step, rolled back a deliberately slow build at 10%, and passed a drill started by an agent over MCP. A first release of a new Worker was also run for real. |
| Hosts, as Docker containers | **Run for real** on four machines behind a self-hosted GitLab: a repository with no pipeline file was linted, tested with a database beside it, built into two images and released through staging, canary and production, with its migration run once per stage. A failing migration stopped a release at staging with the old version untouched, and a broken build was rolled back by itself. |
| Hosts, as systemd units and plain processes | Tested with real downloads, digests, unpacking and symlink switches against pretend services. **Not yet run on real machines.** |
| A host switching versions | With a router, the new version starts beside the old one on a loopback port of its own, is asked its health there, takes the traffic (port 80 by name, and the service's platform port through a relay), is asked again the way people reach it, and only then is the old one stopped: no request is dropped, and a version that fails costs nothing. A service that keeps data still stops before it starts (two containers can't share it), as does one beyond the first 1,384 platform ports. A container from before the router keeps its platform port until its next release, which hands it over once. |
| Kubernetes | **Run for real** on one k3s machine in the lab, with every service of a many-service shop on it. EKS, GKE and AKS not tried. One pod per service. |
| Judging on hosts and clusters | On hosts with a router, a release is judged on the requests people send to a service's name, counted by the router per version, added to the agent's health probes; p95 is the worst machine's. A service reached only on its platform port (gRPC, a database) is judged on probes alone, as is one on a cluster. SLOs on hosts read the last minute. |
| A first release | Nothing runs there yet, so it goes straight to 100% with no canary and nothing to compare with. A retired service's next release is a first release again. On Workers a bad first release can't be taken back. |
| A step on one machine | A weight is a share of machines, rounded up to at least one, so a 10% step on a one-machine stage is all of it. |
| Waits | Every wait ends with a person told. Too little traffic to judge, or a service it needs with nothing bringing it, pauses the release after 15 minutes; a job that hasn't ended pauses it after 20. A rollback that keeps failing never stops trying, and is told to the channel after 15 minutes, as is a scheduled job that hasn't ended after 20. Waiting for an approval has no limit: it is a person's to end. |
| Jobs | Run once, on one host. A host that goes quiet while running one is waited for, never replaced; after 20 minutes the release pauses for a person. A job whose agent started again and can't find it is reported failed, never run again. |
| Network on machines | A service's platform port answers on loopback and Docker's bridge gateway only, never on every address. A container published before this keeps its port on every address until its next release. Port 80 is plain HTTP; TLS is the edge's. |
| Cloudflare numbers | Arrive a minute or two late, so holds on Workers should be minutes. The error count is uncaught exceptions, not 5xx responses a Worker returns on purpose; the p95 check is what catches a slow build. |
| Cron schedules, logging and the workers.dev address | Set when RAS first releases a Worker and left alone after, so a changed schedule has to be changed on Cloudflare. |
| Left out for now | Routing by hostname and TLS on machines (so one public service per target), removing a machine or revoking its token, handing out and rotating secrets, time limits on waits, freeze windows, several targets per stage, GitLab notes and statuses, sign-in beyond tokens, clean-up of old builds and images. |
