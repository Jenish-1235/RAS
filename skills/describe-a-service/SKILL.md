---
name: describe-a-service
description: Write or correct a repository's ras.yaml, the file that says what each service is. Use when a repository has no ras.yaml, when RAS's draft left questions open, or when a service changed how it is built, started, checked or configured.
---

# Describing a service for RAS

A service is what its `ras.yaml` says. RAS follows that file and guesses nothing, so the file has to be true. Your job is to make it true and small, and to put it in front of a person as a merge request. You never commit to the default branch.

Work in a checkout of the repository. `ras plan` needs no token and changes nothing.

## Steps

1. Run `ras plan` in the checkout. It lists the services the repository already describes, and for each one it doesn't, the manifest RAS would write, under two headings:
   - **RAS guessed**: why each part of the draft is what it is. Check each guess against the code.
   - **What RAS couldn't tell**: questions. These are yours to answer, by reading the code.
2. Run `ras plan -write` to write the drafts into the checkout. It never replaces a file that is there.
3. Answer what RAS couldn't tell, from the repository and nowhere else:
   - **The port** (`listens.port`): what the program binds, in its code or its Dockerfile. Leave `listens` out for a program nothing calls, such as a worker.
   - **The health path** (`listens.health`): a path that answers quickly and says the service can do its work. Add `expect` when the address could be answered by something else.
   - **Who reaches it**: `public: true` for what people open from outside. On a stage with a domain each public service is `<service>.<domain>`; give `host` only when people know it by another name, such as `www`. `internal: true` instead, for what only the team should open, such as an admin screen: ask the person, never guess it from the name.
   - **Checks**: the lint and test commands the project itself uses. If its tests skip without a setting, give the setting under the check's `env`, and what they need beside them under `beside`.
   - **Jobs**: a migration runs `before` traffic. A test of the new version runs `after`. Something periodic says `every`.
   - **Settings**: a plain value stays a value. The address of another service is `{from: NAME}`. Anything that would be a password, a key or a token is `{secret: NAME}`, with `generate: true` only when any random value will do. A secret inside a larger value uses `as`, such as `postgres://app:{secret}@db/app`.
   - **What it needs**: `needs` lists the services that must be live first. `alias` is the name its neighbours' code already uses for it. `data` is the one folder that must outlive every release.
4. Run `ras plan` again. It must list every service with no questions left. If it reports an error, the error names the key; fix that key.
5. Open a merge request with the manifests and nothing else. In its description, list what RAS guessed that you confirmed, what you answered and where in the code you found it, and anything you could not find.

## Rules

- Never write a secret's value into the file, a commit or the merge request. A manifest names a secret; its value lives on the machine.
- Never invent a port, a path or a command. If the code doesn't say, leave the question in the merge request for a person.
- Don't move, rename or rewrite the project's files. A Dockerfile can be anywhere; say where it is.
- One service, one manifest, in the service's own folder. Don't describe what the repository doesn't build or run.
- A key RAS doesn't know is an error. Don't add comments that look like keys, and don't add keys for later.
