# internal/plan

Reads a repository and drafts the manifest of each service that has none. What RAS acts on is the manifest the repository holds (`internal/manifest`), never what this package guessed. Layer: core.

## Owns
- `Read(repo fs.FS) Plan`: reads one folder and returns its plan.
- `Services(repo fs.FS) []Service`: finds everything a repository releases, each with its folder and its plan. A repository with a Dockerfile of its own is one service; otherwise every folder that has one, up to three levels down, is a service named after the folder.
- `Plan`: the languages found, the checks to run, how the repository is built, and what the rules couldn't tell.
- `Step`: one check, with the image it runs in, its commands and the file that made RAS choose it. A test step also carries what it needs beside it (`Beside`, `Env`), the settings its tests skip without (`Skips`), and `Blocked` when it can't be trusted as it stands.
- `Needs`: what an older repository said about its tests in `.ras.json` at the root: what they need beside them and the settings they run with. A draft carries it over.
- `Draft` and `Drafts(repo, name)`: the manifest RAS would write for each service that has none, with `Guessed` (why each part is what it is) kept apart from `Asks` (what a person has to answer). `name` is what a repository that is one service is called.
- `Build`: how the repository becomes something a target can run: the image from the service's `Dockerfile`, looked for at the root and then in `deploy`, `docker` and `build`. `Build.Port` is the port its last `EXPOSE` names, or 0.
- `Part`: another image built with the service. A `Dockerfile.<name>` beside the service's Dockerfile is the part `<name>`, so `Dockerfile.migrate` is the part `migrate`.

## Rules
- Rules, never a model. The same repository always gives the same plan.
- Every step carries its reason in `Why`: the file it came from and what that file says, including where the language version came from.
- What the rules can't tell goes in `Unknown`, in words a person can act on. Nothing is filled in to look complete: no tests found is said, not papered over.
- A project's own choices win. Python uses the linter and test runner the project names, and the installer its lock file belongs to. Node runs the `lint`, `typecheck` and `test` scripts that `package.json` defines, and no others. Go uses golangci-lint when the project has its config.
- A second Dockerfile is never left out silently: it becomes a part, or it is listed in `Unknown` with the reason. The one exception is a variant for a developer's machine (`Dockerfile.debug`, `.dev`, `.development`, `.local`, `.test`, `.ci`), which builds the same service another way and is not a job.
- A test that skips passes, so tests that skip without a setting can't be trusted. The step is `Blocked`, and its draft asks for the setting under the check's `env`. For Go, the rule is an `os.Getenv` with a `Skip` within a few lines after it.
- What `.ras.json` says about tests goes to test steps only.
- npm's placeholder `test` script, which always fails, is not a test.
- A language is one `detector`. Adding a language is adding a function to `detectors`; `Read` doesn't change.
- With two languages in one repository, each step's name starts with its language, so both can have a `test`.
- Nothing is looked for inside a service: what is in its folder belongs to it. Hidden folders, `vendor`, `node_modules`, `testdata` and `third_party` hold no service.
- A service's paths, such as its Dockerfile, are from its own folder. A draft's build reads that folder, or `src` when the Dockerfile is kept there beside the code.
- A draft is made only for a service whose folder has no `ras.yaml`. A part called `migrate` is drafted as a job before traffic; any other part is drafted with its moment left open and asked about.
- The package is pure: it reads an `fs.FS`, and runs nothing.

## Connections
- Imports: `internal/manifest`, for the manifest a draft is.
- Used by: `cmd/ras` (`ras plan` shows the drafts and `ras plan -write` writes them).

## Gotchas
- `Backing` is what a test step needs beside it, such as a database. It is not a `Service`, which is something that is released.
- A file larger than 1 MB, or one that can't be read, counts as absent.
- Python, Node, Go, Java (Gradle and Maven) and .NET are known. Anything else gets no checks and an entry in `Unknown`. Java and .NET get a test step and no lint step: neither has a linter every project shares.
- Only Go tests are searched for skips. Python and Node tests that skip without a setting are not found yet.
- The search for skips skips `vendor`, `node_modules`, `testdata` and hidden folders, and stops after 5,000 Go files.
