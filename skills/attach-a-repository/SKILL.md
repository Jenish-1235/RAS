---
name: attach-a-repository
description: Put a repository's services under RAS, so that every push is checked, built and released. Use when asked to onboard, attach or start releasing a repository with RAS.
---

# Attaching a repository to RAS

Attaching tells RAS which services a repository has and makes the project's pipeline RAS's. After it, a push to the default branch is released. That is a change to how a team ships, so you do it only when a person asked for that repository, and only for the services a grant names.

You need a checkout of the repository, `RAS_URL`, your own `RAS_TOKEN`, and a `GITLAB_TOKEN` of your own that may change the project's settings. The forge token is used from where you run and is never sent to RAS. It goes only to the GitLab RAS takes pipelines from, so the checkout's `origin` must be the project there; if `ras attach` refuses origin, point origin at that GitLab rather than looking for another way.

## Steps

1. Run `ras plan` in the checkout. Note the name of every service it describes.
   - If it describes none, stop here and use the `describe-a-service` skill first. A repository is attached once its manifests are merged, not before.
2. Check your grant. Read `GET $RAS_URL/api/state` with your token: `me.id` is you, and your entry in `agents[]` lists your grants. You need a live grant to attach, and it must name each of those services: a grant for every service does not reach a service that doesn't exist yet. If one is missing, ask the person for it, naming the services exactly.
3. Decide the stages with the person, not by yourself. A service that keeps data, or has a secret each machine makes for itself, runs on stages of one machine. Ask which stages when the platform has more than one path that could fit.
4. Run `ras attach -reason "<who asked and why>"`, adding `-stages a,b` when not every stage applies. You run it without a terminal, so it asks you nothing: every question RAS has goes into the merge request, for the person to answer there or with the `describe-a-service` skill. RAS answers with each service and the port the platform gave it.
5. Tell the person what happened: the services attached, the stages they go through, and that the next push to the default branch will be released. If a secret has to be put on a machine by a person before the first release, say which and where: `ras attach` lists each one with its path, and RAS's refusal names the file too.

## Rules

- Never attach a service no grant names. RAS will refuse and record the refusal against you.
- Never give a reason you weren't given. The reason is read later by whoever asks why a repository is under RAS.
- If RAS refuses, read the sentence. It says what is missing: a grant, a stage, a name that is taken. Fix that or ask; don't try another way in.
- Attaching changes nothing that runs. Don't start a release as part of attaching unless you were asked to.
