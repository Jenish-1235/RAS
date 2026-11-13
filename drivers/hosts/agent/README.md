# drivers/hosts/agent

The program on each host of a hosts target. It syncs with RAS once a second and makes the host run what RAS orders. Layer: adapter.

## Owns
- `Agent`: `Run` loops until its context ends. `Step` does one round: report, take orders, start any switch they call for, probe what runs.
- `Runner`: the port that makes a service run the release `current` points to.
- `Systemd`: a `Runner` that restarts the service's unit.
- `Process`: a `Runner` that runs the service's command as a child of the agent.
- `Containers`: the port that runs services that ship as images. `Docker` fills it with the `docker` command.

## Rules
- A container with no health address, such as a worker's, is healthy while it runs and has not restarted since the last look (`Containers.Up` gives its restarts; the agent compares). A restart is one failed probe, not a mark it carries until it is replaced. One Docker keeps restarting is unhealthy even in the moments it runs.
- A container answers on its network to its service's name and to the aliases its order lists. A job's container answers to none.
- A service is switched when its order names another version or another way of running the same one (`Order.Revision`). A container carries both as labels, so an agent that restarts leaves alone what already runs as ordered and replaces what doesn't.
- A probe of an HTTP health address passes when the page answers and, if the order names a text (`Run.Expect`), shows it within its first 256 KB. A port that answers with another program's page is not the service.
- The agent only calls out: `POST /agent/sync` on RAS, the download of a release, and the service's health URL.
- A switch is: download, check the SHA-256, unpack, point `<dir>/<service>/current` at the release with a rename, `Runner.Restart`, then wait up to `StartTimeout` (30 seconds) for the health URL to answer.
- A download whose SHA-256 differs from the one in the version is refused and never unpacked.
- A container switch is: `Containers.Pull` the image by its digest, `Containers.Replace` the container named `ras-<service>` (published on the platform's port, and on port 80 too when it is the way in, `Container.Public`), then the same wait for the health URL. The old image stays on the host, so going back needs no download. When the wait runs out and the way containers run is a `Teller`, the failure adds the line the container printed that says why it stopped (`cause`: Go's `panic:` line, else the last line naming an error, else its last line), so a person reads the crash, not a timeout. What a container or a failed job printed goes to RAS, its ledger and the pipeline's log, so the value of every secret the service was given is replaced by `[secret <key>]` first (`hidden`): a program that can't connect often prints the address it was given, password and all. On a cluster a pod that keeps crashing is reported the same way, from the run before its restart.
- `Docker` checks the service name, port mappings, folder mappings, network and settings file before it runs anything, so no value can be read as an option. It starts containers with `--restart unless-stopped` and labels them `ras.version`.
- A container on a network is given its service's name there (`--network-alias`), so the other services on the host reach it by name. A job's container is not: a job must never be sent a service's traffic. A network the host doesn't have yet is made.
- Secrets are kept on the host in `/etc/ras/secrets/<owner>/<name>`, one file each, readable by root alone. `Docker` reads the ones an order names, makes one that isn't there when the order allows it (32 random bytes, written once, so two services that start together share it), and refuses the container when a secret is missing and may not be made. The error names the secret and where its value goes, and never shows a value.
- Secrets reach a container through a file written for that one start and removed afterwards. An owner or a name that could reach outside the secrets folder is refused. A secret with a `Form` is written into that value here, and a form of more than one line is refused: it would set a second entry of the environment. A load test (`try`) asks on the clock, not one request after another, at most 500 a second for five minutes with 256 unanswered at once; one that can't be sent counts as failed.
- An order's `Env` is passed to the container, each name checked so it can't be read as an option, and `Machine` becomes a host name for the machine itself (`--add-host <name>:host-gateway`).
- An order's `Data` is mounted from a Docker volume named `ras-<service>`. Stopping and removing the container leaves the volume, so nothing RAS does removes the data. `Command` follows the image word by word, through no shell.
- A job in `Orders.Jobs` is run once: its image is pulled and `Containers.Finish` runs it to its end in a container named after the run RAS ordered (`ras-job.<service>.<job>.<run>`: RAS gives no name with a dot, so it is never a service's `ras-<name>`), which is removed afterwards. The same run found again after the agent started again is waited for, never started twice. A run over the time limit is stopped; one whose agent is stopping is left to finish. Only the last 64 KB of what docker prints is kept. How it ended is reported on every sync, with the line it printed that says why when it failed (`cause`), until RAS stops ordering it. A job never touches the service's own container.
- `extract` refuses a name that would land outside the release and anything that is not a plain file or folder. It stops at 8 GB unpacked.
- A release lives at `<dir>/<service>/releases/<first 16 hex of its SHA-256>`. One already on disk is reused, so going back needs no download.
- The host's token is sent to RAS only. A download from another server carries no token.
- `Systemd` runs `systemctl restart` on a unit name that matches `unitName`. `Process` runs a command whose path is inside the release. Neither uses a shell.
- An order with no version stops the service: `Containers.Remove` for a container, `Runner.Stop` for a unit or a process. It is done once, also by a freshly started agent, which clears a leftover it knows nothing about, and the service is then reported as `stopped`.
- One switch per service runs at a time. `Run` waits for switches under way before it returns.
- The last 60 probes of a service are kept. They are what the host reports as its health.

## Connections
- Imports: `drivers/hosts`, for `Report`, `Orders`, `Order`, `Status` and `Run`.
- Used by: `cmd/ras`, which runs it as `ras agent`.

## Gotchas
- `Kubernetes` is a second `Containers`, for an agent that runs as a pod of a cluster (`ras agent -cluster`): the cluster is one machine to RAS. It uses the cluster's API with the pod's own service account, so RAS holds no credential for the cluster. A service is a Deployment and a Service (on the platform's port) in the namespace of its owner (`ras-<owner>`); a name its neighbours use is one more Service; secrets are the namespace's Secret `ras-secrets`; data is a claim that is never removed; a job is a Job, named after the run RAS ordered so the same run ordered again finds it, and stopped by the cluster at the job time limit. A version is running only once its rollout has ended, and whether it is ready is judged by its own pods, never by those of the version before on their way out. Two services of a project that make the same secret wait for each other, so they agree on it. The address RAS writes for a machine (`ras-host:<port>`) becomes the peer's name in the cluster, and `Reach` says where a service's health and load test are asked. Kubernetes swaps pods one for one, so a switch has no gap; a service with data is stopped first. Every pod is held to what production expects: ready is asked on the health page and alive only on whether it listens; it can gain no privilege and gets no token for the cluster; its namespace lets in only its own pods, the agent, and a service elsewhere whose settings name its address; its names answer on the platform's port and on its own. The way in from outside (`Container.Public`) is a `LoadBalancer` Service `<service>-public` on port 80, which k3s and a cloud's cluster give an address, and a policy of the same name that lets anyone reach that one port of the service's pods; when it stops being the way in, or is removed, the load balancer goes and the policy is left letting nothing in: the agent may change a policy, not delete one.
- A pull secret named `ras-registry` put beside the agent is copied into every namespace it makes. A job's pod waits eight seconds before the job starts: a cluster needs a moment to let a new pod through its network policies, and a job asks once. A service's name must start with a letter on a cluster.
- What runs is kept in memory. A restarted agent takes its orders again; when `current` already points at the ordered release and the health URL answers, it takes the service as running and does not restart it.
- A version that failed to switch is not tried again while RAS keeps ordering it, and a failed download counts. It is tried again only after another version has switched or the agent has restarted.
- When the restart or the health check fails, `current` already points at the new release. The service is reported with no version and state `failed`.
- `Process` gives the service its own small environment (`PATH`, `PORT`, `RAS_SERVICE`), never the agent's, which holds the host's token. A service that needs more settings should read them from its release.
- `Process` does not restart a command that exits on its own.
- Old releases are never deleted from `<dir>/<service>/releases`.
- Replacing a container stops the old one before the new one starts, so a single host has a gap of a few seconds. Old images are never deleted.
- A restarted agent leaves a container alone when its `ras.version` label is the ordered image and the health URL answers.
