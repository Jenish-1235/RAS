# forges/gitlab

Connects RAS to a GitLab instance. It tells which project and branch a pipeline job runs for, from a token GitLab signed, and it writes the pipelines, so nobody else has to. Layer: adapter.

## Owns
- `Identity`: checks ID tokens issued by one GitLab for one audience. `NewIdentity(url, audience, now)`.
- `Identity.Verify`: returns the `Pipeline` a token proves, or why it proves nothing.
- `Pipeline`: the project's ID and its full path today, the branch or tag, whether GitLab protects it, and who started the pipeline.
- `Render(plan, run)`: a plan as a GitLab pipeline: the checks, the build, and the hand-over to RAS.
- `Entry(ras)`: the one pipeline every attached project shares. Its first job runs `ras plan -pipeline gitlab` and its second runs what that wrote.

## Rules
- A token is accepted only when it is signed with RS256 by a key the GitLab publishes at `/oauth/discovery/keys`. The algorithm is fixed here; a token never chooses how it is checked.
- The issuer must be the GitLab's address and the audience must be RAS's address. A token issued for another service is refused, so a job's token for RAS is of no use anywhere else, and the other way round.
- A token must carry an expiry. Clocks may disagree by 30 seconds (`leeway`).
- `Verify` reports whether the branch is protected and decides nothing about it. What an unprotected branch may do is the caller's rule.
- Keys are fetched once and used for 10 minutes (`keysFor`). A key ID that isn't known triggers a new fetch at most once a minute (`refetchAfter`), so made-up tokens can't turn into a stream of requests to GitLab.
- When GitLab doesn't answer, a key already known keeps working.
- The fetch has a 10 second timeout and reads at most 1 MB. A token longer than 16 KB is refused unread.
- The clock is injected through `NewIdentity`.
- `Render` writes JSON, which GitLab reads as the YAML it is, so no value needs escaping by hand. Text that goes into a shell command passes through `quote`.
- Only a run that may release logs in to the registry, pushes the image and gets a `release` job. Every other run builds the image and pushes nothing, so a broken Dockerfile is found before the merge.
- What is released is the image's digest, read back after the push. A tag is never handed to RAS.
- Every part of the build is built in the same job, pushed under the project's image as `<image>/<part>`, and handed over with the service as `-part <name>=<digest>`.
- A step's `Beside` becomes the job's `services` and its `Env` the job's `variables`. A step that is `Blocked` renders as a job that prints why and fails, without running its commands.
- A plan with no build renders one job that prints what RAS couldn't tell and fails. A repository RAS can't build must not look as if all is well.
- The `release` job carries an ID token made out to RAS and no other credential.

## Connections
- Imports: `internal/plan`, for the plan `Render` turns into a pipeline.
- Used by: `cmd/ras`, which builds an `Identity` from the settings' `forge`, turns a `Pipeline` into a `policy.Actor`, serves `Entry` at `/forge/gitlab/pipeline.yml` and calls `Render` from `ras plan`.

## Gotchas
- A project is who its ID says it is. Its path can be freed, by a delete or a rename, and taken by another project, so a caller must match `Pipeline.ProjectID` and treat `Pipeline.Project` as a label.
- GitLab refuses to issue an ID token to a project whose path another project used before (`id_token_burned_project_path`), while the token's subject is built from the path. Set the project's `ci_id_token_sub_claim_components` to start with `project_id`, as attaching a project should.
- The job must ask for the token with RAS's address as its audience: `id_tokens: { RAS_ID_TOKEN: { aud: https://ras.example.com } }`.
- GitLab writes `ref_protected` as the text `"true"` or `"false"`, not as a boolean.
- The build job uses the `docker` command, so the runner must let jobs reach Docker (its socket, or Docker-in-Docker).
- A project fetches `Entry` from RAS for every pipeline. While RAS is down, its pipelines can't start.
