package plan

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"strings"
)

const (
	// maxGoFiles bounds how much of a repository is read for skipped tests.
	maxGoFiles = 5000
	// skipWithin is how soon after reading a setting a Skip must come to
	// count as "skips without it": a few lines.
	skipWithin = 300
)

var (
	pythonVersion = regexp.MustCompile(`\b(3\.\d{1,2})\b`)
	requiresPy    = regexp.MustCompile(`(?m)^\s*requires-python\s*=\s*"[^"0-9]*(3\.\d{1,2})`)
	nodeVersion   = regexp.MustCompile(`(\d{2})`)
	goVersion     = regexp.MustCompile(`(?m)^go\s+(\d+\.\d+)`)
	golangciV2    = regexp.MustCompile(`(?m)^version\s*[:=]\s*"?2`)
	javaVersion   = regexp.MustCompile(`(?:VERSION_|JavaLanguageVersion\.of\(|<maven\.compiler\.(?:source|release)>|<java\.version>)(\d{1,2})`)
	dotnetVersion = regexp.MustCompile(`<TargetFramework>net(\d{1,2}\.\d)`)
	goGetenv      = regexp.MustCompile(`os\.(?:Getenv|LookupEnv)\("([A-Z][A-Z0-9_]*)"\)`)
	goSkip        = regexp.MustCompile(`\.Skip(f|Now)?\(`)
)

// python recognises a Python project and how it installs, lints and tests.
func python(repo fs.FS) (string, []Step, []string) {
	manifest := first(repo, "pyproject.toml", "requirements.txt", "setup.py")
	if manifest == "" && !glob(repo, "*.py") {
		return "", nil, nil
	}
	project, requirements := read(repo, "pyproject.toml"), read(repo, "requirements.txt")+read(repo, "requirements-dev.txt")

	version, versionWhy := "3.13", "no file names a Python version, so RAS uses 3.13"
	if v := pythonVersion.FindString(read(repo, ".python-version")); v != "" {
		version, versionWhy = v, ".python-version asks for "+v
	} else if m := requiresPy.FindStringSubmatch(project); m != nil {
		version, versionWhy = m[1], "pyproject.toml requires Python "+m[1]
	}

	// How the project's own tools are installed and run.
	image, install, run := "python:"+version+"-slim", []string(nil), ""
	switch {
	case has(repo, "uv.lock"):
		image, install, run = "ghcr.io/astral-sh/uv:python"+version+"-bookworm-slim", []string{"uv sync --frozen"}, "uv run "
	case has(repo, "poetry.lock"):
		install, run = []string{"pip install --quiet poetry", "poetry install --no-interaction"}, "poetry run "
	case has(repo, "requirements.txt"):
		install = []string{"pip install --quiet -r requirements.txt"}
		if has(repo, "requirements-dev.txt") {
			install = append(install, "pip install --quiet -r requirements-dev.txt")
		}
	case has(repo, "pyproject.toml"):
		install = []string{"pip install --quiet ."}
	}
	step := func(name, why string, commands ...string) Step {
		return Step{Name: name, Image: image, Commands: append(append([]string(nil), install...), commands...), Why: why + "; " + versionWhy}
	}

	var steps []Step
	var unknown []string
	switch {
	case has(repo, "ruff.toml") || has(repo, ".ruff.toml") || strings.Contains(project+requirements, "ruff"):
		command := run + "ruff check ."
		if run == "" && !strings.Contains(requirements, "ruff") {
			command = "pip install --quiet ruff && ruff check ."
		}
		steps = append(steps, step("lint", "the project names ruff as its linter", command))
	default:
		steps = append(steps, Step{Name: "lint", Image: image, Commands: []string{"python -m compileall -q ."},
			Why: "no linter is set up, so RAS only checks that every file is valid Python; " + versionWhy})
	}
	switch {
	case has(repo, "pytest.ini") || has(repo, "conftest.py") || strings.Contains(project+requirements, "pytest"):
		steps = append(steps, step("test", "the project names pytest as its test runner", run+"pytest"))
	case glob(repo, "test_*.py", "*_test.py", "tests/test_*.py", "tests/*_test.py"):
		steps = append(steps, step("test", "there are test files and no test runner is named, so RAS uses Python's own", run+"python -m unittest"))
	default:
		unknown = append(unknown, "RAS found no Python tests, so nothing checks this code before it is released: add tests to its checks, or merge knowing that.")
	}
	return "Python", steps, unknown
}

// node recognises a Node project by its package.json and runs the scripts
// the project itself defines.
func node(repo fs.FS) (string, []Step, []string) {
	if !has(repo, "package.json") {
		return "", nil, nil
	}
	var manifest struct {
		Scripts map[string]string
		Engines struct{ Node string }
	}
	if err := json.Unmarshal([]byte(read(repo, "package.json")), &manifest); err != nil {
		return "Node", nil, []string{"package.json isn't valid JSON, so RAS can't tell which scripts to run."}
	}

	version, versionWhy := "24", "no file names a Node version, so RAS uses 24"
	if v := nodeVersion.FindString(read(repo, ".nvmrc")); v != "" {
		version, versionWhy = v, ".nvmrc asks for Node "+v
	} else if v := nodeVersion.FindString(manifest.Engines.Node); v != "" {
		version, versionWhy = v, "package.json's engines ask for Node "+v
	}

	image, install, run := "node:"+version, "npm install", "npm run "
	switch {
	case has(repo, "pnpm-lock.yaml"):
		install, run = "corepack enable && pnpm install --frozen-lockfile", "pnpm run "
	case has(repo, "yarn.lock"):
		install, run = "corepack enable && yarn install --frozen-lockfile", "yarn run "
	case has(repo, "bun.lock") || has(repo, "bun.lockb"):
		image, install, run = "oven/bun:1", "bun install --frozen-lockfile", "bun run "
	case has(repo, "package-lock.json"):
		install = "npm ci"
	}

	var steps []Step
	for _, name := range []string{"lint", "typecheck", "test"} {
		script := manifest.Scripts[name]
		// npm writes this script into every new package.json. It always fails.
		if script == "" || strings.Contains(script, "no test specified") {
			continue
		}
		steps = append(steps, Step{Name: name, Image: image, Commands: []string{install, run + name},
			Why: fmt.Sprintf("package.json has a %q script; %s", name, versionWhy)})
	}
	var unknown []string
	if script := manifest.Scripts["test"]; script == "" || strings.Contains(script, "no test specified") {
		unknown = append(unknown, `package.json has no "test" script, so nothing checks this code before it is released: add tests to its checks, or merge knowing that.`)
	}
	return "Node", steps, unknown
}

// golang recognises a Go module. Go's own tools are the checks.
func golang(repo fs.FS) (string, []Step, []string) {
	if !has(repo, "go.mod") {
		return "", nil, nil
	}
	image, versionWhy := "golang:1", "go.mod names no Go version, so RAS uses the latest"
	if m := goVersion.FindStringSubmatch(read(repo, "go.mod")); m != nil {
		image, versionWhy = "golang:"+m[1], "go.mod asks for Go "+m[1]
	}
	// Only go vet: it finds mistakes. How the code is laid out is the
	// project's choice, and a project that never ran gofmt must not fail
	// its first pipeline over it.
	lint := Step{Name: "lint", Image: image, Commands: []string{"go vet ./..."},
		Why: "go.mod is at the root, so RAS runs go vet; " + versionWhy}
	if config := first(repo, ".golangci.yml", ".golangci.yaml", ".golangci.toml"); config != "" {
		// The project chose its linter. The linter's own image has it built
		// already; building it in the job takes minutes. A config written for
		// its first major version needs the last release of that one.
		lint.Image, lint.Why = "golangci/golangci-lint:v1.64", config+" sets up golangci-lint in the form its first major version reads, so RAS runs the last release of that"
		if golangciV2.MatchString(read(repo, config)) {
			lint.Image, lint.Why = "golangci/golangci-lint:latest", config+" sets up golangci-lint and names no release of it, so RAS runs the latest"
		}
		lint.Commands = []string{"go vet ./...", "golangci-lint run ./..."}
	}
	test := Step{Name: "test", Image: image, Commands: []string{"go test ./..."}, Skips: skippedWithout(repo),
		Why: "go.mod is at the root, so RAS runs go test; " + versionWhy}
	return "Go", []Step{lint, test}, nil
}

// skippedWithout returns the settings that Go tests read and skip without:
// an os.Getenv with a Skip a few lines after it. A test that skips quietly
// passes, which would make a pipeline green for code that was never tested.
func skippedWithout(repo fs.FS) []string {
	var names []string
	seen, files := map[string]bool{}, 0
	_ = fs.WalkDir(repo, ".", func(name string, entry fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return nil // what can't be read counts as absent
		case entry.IsDir():
			if base := path.Base(name); name != "." && (strings.HasPrefix(base, ".") || base == "vendor" || base == "node_modules" || base == "testdata") {
				return fs.SkipDir
			}
			return nil
		case !strings.HasSuffix(name, ".go"):
			return nil
		}
		if files++; files > maxGoFiles {
			return fs.SkipAll
		}
		source := read(repo, name)
		for _, m := range goGetenv.FindAllStringSubmatchIndex(source, -1) {
			after := source[m[1]:min(len(source), m[1]+skipWithin)]
			if variable := source[m[2]:m[3]]; goSkip.MatchString(after) && !seen[variable] {
				seen[variable] = true
				names = append(names, variable)
			}
		}
		return nil
	})
	return names
}

// java recognises a Gradle or Maven project. Its tests are run with the
// project's own build tool; there is no linter every Java project shares.
func java(repo fs.FS) (string, []Step, []string) {
	build := first(repo, "build.gradle", "build.gradle.kts", "pom.xml")
	if build == "" {
		return "", nil, nil
	}
	version, versionWhy := "21", "no file names a Java version, so RAS uses 21"
	if m := javaVersion.FindStringSubmatch(read(repo, build)); m != nil {
		version, versionWhy = m[1], build+" asks for Java "+m[1]
	}
	if !glob(repo, "src/test/java/*", "src/test/java/*/*", "src/test/java/*/*/*", "src/test/kotlin/*") {
		return "Java", nil, []string{"RAS found no Java tests, so nothing checks this code before it is released: add tests to its checks, or merge knowing that."}
	}
	command, tool := "mvn --batch-mode test", "pom.xml is at the root, so RAS runs Maven's tests"
	switch {
	case build != "pom.xml" && has(repo, "gradlew"):
		command, tool = "./gradlew test", "the project has its own Gradle wrapper, so RAS runs its tests with it"
	case build != "pom.xml":
		command, tool = "gradle test", build+" is at the root, so RAS runs Gradle's tests"
	}
	image := "eclipse-temurin:" + version + "-jdk"
	if command == "mvn --batch-mode test" {
		image = "maven:3-eclipse-temurin-" + version
	} else if command == "gradle test" {
		image = "gradle:jdk" + version
	}
	return "Java", []Step{{Name: "test", Image: image, Commands: []string{command}, Why: tool + "; " + versionWhy}}, nil
}

// dotnet recognises a .NET project by its solution or project file. Its
// tests are the test projects the solution holds.
func dotnet(repo fs.FS) (string, []Step, []string) {
	if !glob(repo, "*.sln", "*.csproj", "src/*.csproj") {
		return "", nil, nil
	}
	version, versionWhy := "10.0", "no project file names a .NET version, so RAS uses 10.0"
	for _, pattern := range []string{"*.csproj", "src/*.csproj", "tests/*.csproj"} {
		files, _ := fs.Glob(repo, pattern)
		for _, file := range files {
			if m := dotnetVersion.FindStringSubmatch(read(repo, file)); m != nil {
				version, versionWhy = m[1], file+" targets .NET "+m[1]
			}
		}
	}
	tests, _ := fs.Glob(repo, "tests/*.csproj")
	more, _ := fs.Glob(repo, "*[Tt]ests/*.csproj")
	if tests = append(tests, more...); len(tests) == 0 {
		return ".NET", nil, []string{"RAS found no .NET test project, so nothing checks this code before it is released: add tests to its checks, or merge knowing that."}
	}
	return ".NET", []Step{{Name: "test", Image: "mcr.microsoft.com/dotnet/sdk:" + version, Commands: []string{"dotnet test " + tests[0]},
		Why: tests[0] + " is a test project, so RAS runs it; " + versionWhy}}, nil
}
