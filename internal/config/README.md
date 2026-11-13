# internal/config

Reads RAS's settings: the settings file, and the environment variables the server, the CLI and the host agent use. Layer: wiring.

## Owns
- `File`: the settings file. `Load` reads it and the secrets it points to.
- `File.Path`: the stages a service goes through when it names none. Raw, like `Services`: the engine owns the shape.
- `ForgeTokenFromEnv`: a person's own token for the forge (`GITLAB_TOKEN`), which `ras attach` uses from their machine.
- `Target`: one place code runs (`simulator`, `cloudflare-workers` or `hosts`). `Provides` says where the target keeps what its services share and RAS doesn't release, by name, such as a database's address.
- `Actor`: someone who may call RAS, known by the SHA-256 of their token (`person`, `agent`, `ci` or `host`).
- `Forge`: where the code lives and its pipelines run. `Project`: one project, known by its ID on the forge, and the services its pipelines may release. Its path is only a label.
- `Chat`: the channel RAS tells what happens to releases. The file names the variable that holds its incoming webhook (`webhookEnv`); `Load` reads it into `Chat.Webhook`, tagged `json:"-"`, and fails when it isn't an address.
- `Client` and `ClientFromEnv`: where the CLI finds RAS and who it calls as (`RAS_URL`, `RAS_TOKEN` or the job's `RAS_ID_TOKEN`, `CI_COMMIT_SHA`).
- `Host` and `HostFromEnv`: where a host's agent finds RAS and its token (`RAS_URL`, `RAS_AGENT_TOKEN`).
- `Cluster` and `ClusterFromEnv`: what the agent inside a Kubernetes cluster starts with (`KUBERNETES_SERVICE_HOST`, `KUBERNETES_SERVICE_PORT`, `RAS_URL`, and `RAS_JOIN_CODE` the first time).

## Rules
- This package reads the environment so that no other package has to. It imports nothing internal.
- A target's API token is never in the file. The file names a variable in `tokenEnv`, and `Load` reads that variable into `Target.Token`, which is tagged `json:"-"`.
- `Load` fails when a target names a `tokenEnv` and the variable is empty.
- The file holds only the SHA-256 of each actor's token.
- `File.Services` and a hosts target's `Services` stay `json.RawMessage`. `cmd/ras` decodes them into `engine.Service` and `hosts.Run`, so this package doesn't know their shape.
- Defaults: `listen` is `127.0.0.1:7300`, `ledger` is `ras-ledger.jsonl`, `builds` is a `builds` folder next to the ledger, and the CLI's URL is `http://127.0.0.1:7300`.
- `ClientFromEnv` fails with neither `RAS_TOKEN` nor `RAS_ID_TOKEN`. `HostFromEnv` fails without `RAS_URL` or `RAS_AGENT_TOKEN`.
- A token is sent only over HTTPS, or over plain HTTP to this machine itself (`Secure`). All three readers refuse a `RAS_URL` that isn't, and `cmd/ras` holds `ras init`'s addresses and the GitLab `ras attach` calls to the same rule.

## Connections
- Imports: none.
- Used by: `cmd/ras` only. It passes each value on to the package that needs it.

## Gotchas
- `Load` checks little. Unknown keys are ignored, and target kinds, actor kinds and services are checked later, in `cmd/ras` and `engine.New`.
- A `cloudflare-workers` target without `tokenEnv` loads with an empty token. It fails on its first call to Cloudflare.
- `Target.Token` is a secret in memory. Keep it out of logs, events and answers.
