# forges/gitlab

Connects RAS to a GitLab instance. It tells which project and branch a pipeline job runs for, from a token GitLab signed, and it writes the pipelines, so nobody else has to. Layer: adapter.

## Owns
- `Identity`: checks ID tokens issued by one GitLab for one audience. `NewIdentity(url, audience, now)`.
- `Identity.Verify`: returns the `Pipeline` a token proves, or why it proves nothing.
- `Pipeline`: the project's ID and its full path today, the branch or tag, whether GitLab protects it, and who started the pipeline.
- `Render(services, run)`: the pipeline for the services a run touches, as their manifests describe them: for each, its checks, its build and the hand-over to RAS.
- `ProjectOn(forge, address)`: the project's path when a git remote is a project on the GitLab RAS trusts (same scheme, host and port over HTTP(S); same host over SSH), with any credentials in the address dropped; not ok anywhere else, so a person's token is never sent to another host.
- `Projects`: reads and changes projects as one person, with that person's token. `Find` returns a project's ID, path, default branch and whether its CI/CD is switched off. `UsePipeline` sets its CI/CD configuration file, makes its ID lead the subject of its ID tokens, and switches CI/CD on for the project's members when it was off, never widening who sees its pipelines. `Opened` returns the merge request open from a branch, if any. `Propose` puts new files on a branch of their own and opens the merge request for them.
- `Entry(ras)`: the one pipeline every attached project shares. Its first job runs `ras plan -pipeline gitlab` and its second runs what that wrote.

## Rules
- A token is accepted only when it is signed with RS256 by a key the GitLab publishes at `/oauth/discovery/keys`. The algorithm is fixed here; a token never chooses how it is checked.
- The issuer must be the GitLab's address and the audience must be RAS's address. A token issued for another service is refused, so a job's token for RAS is of no use anywhere else, and the other way round.
- A token must carry an expiry. Clocks may disagree by 30 seconds (`leeway`).
- `Verify` reports whether the branch is protected and decides nothing about it. What an unprotected branch may do is the caller's rule.
- Keys are fetched once and used for 10 minutes (`keysFor`). A key ID that isn't known triggers a new fetch at most once a minute (`refetchAfter`), so made-up tokens can't turn into a stream of requests to GitLab. GitLab is asked at most once a minute whether it answers or not: one that is down costs one wait, not one for every pipeline.
- When GitLab doesn't answer, a key already known keeps working.
- The fetch has a 10 second timeout and reads at most 1 MB. A token longer than 16 KB is refused unread.
- The clock is injected through `NewIdentity`.
- `Render` writes JSON, which GitLab reads as the YAML it is, so no value needs escaping by hand. Text that goes into a shell command passes through `quote`.
- `Render`'s pipeline runs as the child of the entry pipeline, and GitLab adds no job without rules of its own to a merge request's pipeline, then fails a child with no jobs. So the pipeline's `workflow` always makes it and every job has `rules: [{when: on_success}]`.
- Each service is its own chain of jobs, tied by `needs`: its build waits for its own checks and its release for its own build, so a service that fails holds back only itself. A release also waits for the release jobs, in the same run, of the services it takes an address from or `needs`: each follows its release to the end and RAS holds a stage back until those are live there, so started early it would only hold a runner, and enough of them would hold every runner. When one of those fails it is skipped; the next run releases it. Services that need each other in a circle are refused before GitLab is asked. A job is named `<service> <check>`. A check runs in the service's folder. A build runs at the repository's root with the Dockerfile and the folder the manifest names, and pushes to `<project image>/<service>`.
- The same manifests always make the same pipeline: checks and jobs are written in the order of their names.
- A run that touches no service gets one job that says so and passes, because GitLab refuses a pipeline with no jobs.
- A service of a repository of several is released only when `Run.Takes` names it: RAS takes it from this project. Any other folder with a Dockerfile is built and nothing more.
- `Projects` holds a person's token for one command and sends it only to the GitLab: its calls follow no redirect, since the token travels in GitLab's own header, which a redirect to another address would carry. They have a 30 second timeout and read at most 1 MB.
- The release job checks the `ras` program it fetches against RAS's `SHA256SUMS` before it runs it, as a machine's join script does.
- `Propose` never writes to the default branch, and never opens a second merge request for a branch that has one open: it returns the one that is there.
- A build is for the machine its job runs on, and says so with the build arguments `BUILDPLATFORM`, `TARGETOS` and `TARGETARCH`. A Dockerfile that defaults those to another platform would otherwise build an image the job's own machine can't run.
- A service that is a ready-made image gets a `pin` job in place of a build: it fetches the image and keeps its digest, which is what the release job hands over. A tag is never released, because it can point at something else tomorrow.
- Only a run that may release logs in to the registry, pushes the image and gets a `release` job. Every other run builds the image and pushes nothing, so a broken Dockerfile is found before the merge.
- What is released is the image's digest, read back after the push. A tag is never handed to RAS.
- The image of each of the service's jobs is built in the same job, pushed as `<project image>/<service>/<job>`, and handed over with the service as `-part <job>=<digest>`. A job with a `command` runs the service's own image, so nothing more is built for it and `ras release` hands over that image.
- A check's `Beside` becomes the job's `services` and its `Env` the job's `variables`.
- The `release` job carries an ID token made out to RAS and no other credential.

## Connections
- Imports: `internal/manifest`, for the manifests `Render` turns into a pipeline.
- Used by: `cmd/ras`, which calls `Remote` and `Projects` from `ras attach`, builds an `Identity` from the settings' `forge`, turns a `Pipeline` into a `policy.Actor`, serves `Entry` at `/forge/gitlab/pipeline.yml` and calls `Render` from `ras plan`.

## Gotchas
- A project is who its ID says it is. Its path can be freed, by a delete or a rename, and taken by another project, so a caller must match `Pipeline.ProjectID` and treat `Pipeline.Project` as a label.
- GitLab refuses to issue an ID token to a project whose path another project used before (`id_token_burned_project_path`), while the token's subject is built from the path. Set the project's `ci_id_token_sub_claim_components` to start with `project_id`, which `UsePipeline` does.
- The job must ask for the token with RAS's address as its audience: `id_tokens: { RAS_ID_TOKEN: { aud: https://ras.example.com } }`.
- GitLab writes `ref_protected` as the text `"true"` or `"false"`, not as a boolean.
- The build job uses the `docker` command, so the runner must let jobs reach Docker (its socket, or Docker-in-Docker).
- `Entry` installs git in its first job and clones 100 commits deep, so `ras plan` can ask what a push changed. A push of more commits than that is treated as changing every service.
- A project fetches `Entry` from RAS for every pipeline. While RAS is down, its pipelines can't start.
