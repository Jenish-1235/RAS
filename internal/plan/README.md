# internal/plan

Reads a repository and drafts the manifest of each service that has none. What RAS acts on is the manifest the repository holds (`internal/manifest`), never what this package guessed. Layer: core.

## Owns
- `Read(repo fs.FS) Plan`: reads one folder and returns its plan.
- `Services(repo fs.FS) []Service`: finds everything a repository releases, each with its folder and its plan. A repository with a Dockerfile of its own is one service; otherwise every folder that has one, up to three levels down, is a service named after the folder. A repository whose code is at its root and whose Dockerfiles sit in folders with no code of their own (`packaging/docker`) is one service too: its build is the first of them that exposes a port, and the others are asked about.
- `Plan`: the languages found, the checks to run, how the repository is built, and what the rules couldn't tell.
- `Step`: one check, with the image it runs in, its commands, the file that made RAS choose it, and the settings its tests skip without (`Skips`).
- `Draft` and `Drafts(repo, name)`: the manifest RAS would write for each service that has none, with `Guessed` (why each part is what it is) kept apart from `Asks` (what a person has to answer). A Compose file at the root says what the services are; without one, `Services` does. `name` is the repository's: what a repository that is one service is called, and what the names in its Compose file are put after.
- `Build`: how the repository becomes something a target can run: the image from the service's `Dockerfile`, looked for at the root and then in `deploy`, `docker` and `build`. `Build.Port` is the port its last `EXPOSE` names, or 0.
- `Part`: another image built with the service. A `Dockerfile.<name>` beside the service's Dockerfile is the part `<name>`, so `Dockerfile.migrate` is the part `migrate`.

## Rules
- Rules, never a model. The same repository always gives the same plan.
- Every step carries its reason in `Why`: the file it came from and what that file says, including where the language version came from.
- What the rules can't tell goes in `Unknown`, in words a person can act on. Nothing is filled in to look complete: no tests found is said, not papered over.
- A project's own choices win. Python uses the linter and test runner the project names, and the installer its lock file belongs to. Node runs the `lint`, `typecheck` and `test` scripts that `package.json` defines, and no others. Go uses golangci-lint when the project has its config, and otherwise only `go vet`: how code is laid out is the project's choice, so a draft never adds a formatting check the project didn't pick.
- A second Dockerfile is never left out silently: it becomes a part, or it is listed in `Unknown` with the reason. The one exception is a variant for a developer's machine (`Dockerfile.debug`, `.dev`, `.development`, `.local`, `.test`, `.ci`), which builds the same service another way and is not a job.
- A test that skips passes, so a draft asks for every setting the project's tests skip without, under the check's `env`. For Go, the rule is an `os.Getenv` with a `Skip` within a few lines after it.
- npm's placeholder `test` script, which always fails, is not a test.
- A language is one `detector`. Adding a language is adding a function to `detectors`; `Read` doesn't change.
- With two languages in one repository, each step's name starts with its language, so both can have a `test`.
- Nothing is looked for inside a service: what is in its folder belongs to it. Hidden folders, `vendor`, `node_modules`, `testdata` and `third_party` hold no service.
- A service's paths, such as its Dockerfile, are from its own folder. A draft's build reads that folder, or `src` when the Dockerfile is kept there beside the code.
- A draft is made only for a service whose folder has no `ras.yaml`. A part called `migrate` is drafted as a job before traffic; any other part is drafted with its moment left open and asked about.
- A Compose file is looked for through the whole repository, past hidden folders and what isn't its own code (`compose.yaml`, `docker-compose.yml`, either with a word in the middle such as `compose.prod.yaml`; an override is not a file of its own). Of several, RAS takes one for production, then a plainly named one, then one for a developer's machine, then one for tests, CI or an example, the nearest the root first, and names the others in what it couldn't tell. Its paths and its `.env` are read from its own folder. It is read for what each service is built from or which image it is, its port, health path, command, environment, what it depends on and the volume it keeps. Variables are filled from their own defaults, and from the `.env` beside it only for what a service is built from, its image and its ports: a setting `.env` gives is asked for, never copied, because `.env` holds a developer's own passwords and the draft is committed. A service under a profile is a tool and gets no draft, and so is one under a name Compose itself refuses. Variables are read as Compose reads them: a default only when it is needed, and with `:-` a variable set to nothing counts as unset. A command written as a list is filled in, since no shell will; a word that only `.env` could fill is asked for. Scratch space (`tmpfs`, a volume with no name) is not data. A health check on another port gives no health path. Two services whose Dockerfiles sit side by side get a folder each under `ras/`. A built service that runs once, because another waits for it to end (`service_completed_successfully`), or because it is never restarted (`restart: "no"`) and shares the other's build, is drafted as a job of that other, run before traffic, not as a service: with its `command` when it is the same build, with its own `dockerfile` otherwise. The other takes on what it depends on. A check's name is letters, digits and dashes (`.NET test` is `net-test`).
- A Compose service is called `<repository>-<its name>` and keeps its Compose name as its `alias`, because a name such as `db` means something only inside its repository. The one built from the root alone is called what the repository is.
- A built service's manifest goes in the folder it is built from, or beside its Dockerfile when other services are built from that folder too. A service with no folder of its own (only an image, or a build it shares) goes in `ras/<its name>`, and one that shares a build gets no checks.
- A port comes from what the Compose file publishes or exposes, then from where its other services call it, then the Dockerfile, then what a well-known image listens on (`wellKnown`). A built service with none is drafted as answering on no port.
- A setting whose whole value is a variable named like a secret becomes a secret: made by the machine when Compose had a fallback, put there by a person when it had none. A secret written out in the file is kept and asked about, so the services that share it still agree. A secret inside a larger value, such as a database's address, is drafted with `as`.
- The package is pure: it reads an `fs.FS`, and runs nothing.

## Connections
- Imports: `internal/manifest`, for the manifest a draft is, and the YAML parser, for the Compose file.
- Used by: `cmd/ras` (`ras plan` shows the drafts and `ras plan -write` writes them).

## Gotchas
- A file larger than 1 MB, one that can't be read, or anything that isn't a file (a link to a device, a pipe) counts as absent, and is never read past 1 MB. So a Compose file that isn't valid YAML is passed over and the Dockerfiles are read instead.
- Compose's `extends`, `include`, `env_file` and `$VAR` without braces are not read. `env_file` is asked about.
- Python, Node, Go, Java (Gradle and Maven) and .NET are known. Anything else gets no checks and an entry in `Unknown`. Java and .NET get a test step and no lint step: neither has a linter every project shares.
- Only Go tests are searched for skips. Python and Node tests that skip without a setting are not found yet.
- The search for skips skips `vendor`, `node_modules`, `testdata` and hidden folders, and stops after 5,000 Go files.
