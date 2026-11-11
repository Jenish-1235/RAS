package plan

import (
	"strings"
	"testing"
	"testing/fstest"
)

func repo(files map[string]string) fstest.MapFS {
	fsys := fstest.MapFS{}
	for name, content := range files {
		fsys[name] = &fstest.MapFile{Data: []byte(content)}
	}
	return fsys
}

// step returns the plan's step with that name, or fails.
func step(t *testing.T, p Plan, name string) Step {
	t.Helper()
	for _, s := range p.Steps {
		if s.Name == name {
			return s
		}
	}
	t.Fatalf("the plan has no %q step: %+v", name, p.Steps)
	return Step{}
}

func TestAPlainPythonServiceIsCheckedWithPythonsOwnTools(t *testing.T) {
	p := Read(repo(map[string]string{"app.py": "", "test_app.py": "", "Dockerfile": "FROM python:3.13-slim"}))

	if len(p.Languages) != 1 || p.Languages[0] != "Python" {
		t.Fatalf("languages = %v, want Python", p.Languages)
	}
	if lint := step(t, p, "lint"); lint.Commands[0] != "python -m compileall -q ." || !strings.Contains(lint.Why, "no linter") {
		t.Fatalf("lint = %+v, want the compile check and the reason it is all RAS does", lint)
	}
	if test := step(t, p, "test"); test.Image != "python:3.13-slim" || test.Commands[len(test.Commands)-1] != "python -m unittest" {
		t.Fatalf("test = %+v, want unittest on Python 3.13", test)
	}
	if p.Build == nil || p.Build.Kind != "image" || len(p.Unknown) != 0 {
		t.Fatalf("build = %+v, unknown = %v; want an image build and nothing unknown", p.Build, p.Unknown)
	}
}

func TestAPythonProjectsOwnToolsAndVersionAreUsed(t *testing.T) {
	p := Read(repo(map[string]string{
		"pyproject.toml": "[project]\nrequires-python = \">=3.11\"\n[tool.ruff]\nline-length = 100\n[dependency-groups]\ndev = [\"pytest\", \"ruff\"]\n",
		"uv.lock":        "", "Dockerfile": "",
	}))
	lint, test := step(t, p, "lint"), step(t, p, "test")
	if !strings.Contains(lint.Image, "uv:python3.11") || lint.Commands[0] != "uv sync --frozen" || lint.Commands[1] != "uv run ruff check ." {
		t.Fatalf("lint = %+v, want ruff run through uv on Python 3.11", lint)
	}
	if test.Commands[1] != "uv run pytest" || !strings.Contains(test.Why, "pyproject.toml requires Python 3.11") {
		t.Fatalf("test = %+v, want pytest through uv, and the version's source named", test)
	}
}

func TestANodeProjectRunsTheScriptsItDefines(t *testing.T) {
	p := Read(repo(map[string]string{
		"package.json":   `{"scripts":{"lint":"eslint .","test":"vitest run","build":"tsc"},"engines":{"node":">=22"}}`,
		"pnpm-lock.yaml": "", "Dockerfile": "",
	}))
	if len(p.Steps) != 2 {
		t.Fatalf("steps = %+v, want lint and test and no typecheck, which the project doesn't define", p.Steps)
	}
	test := step(t, p, "test")
	if test.Image != "node:22" || test.Commands[0] != "corepack enable && pnpm install --frozen-lockfile" || test.Commands[1] != "pnpm run test" {
		t.Fatalf("test = %+v, want pnpm on Node 22", test)
	}
}

func TestNpmsPlaceholderTestScriptIsNotATest(t *testing.T) {
	p := Read(repo(map[string]string{"package.json": `{"scripts":{"test":"echo \"Error: no test specified\" && exit 1"}}`, "Dockerfile": ""}))
	if len(p.Steps) != 0 || len(p.Unknown) != 1 || !strings.Contains(p.Unknown[0], `no "test" script`) {
		t.Fatalf("steps = %+v, unknown = %v; want no steps and the missing tests said plainly", p.Steps, p.Unknown)
	}
}

func TestAGoModuleIsCheckedWithGosOwnTools(t *testing.T) {
	p := Read(repo(map[string]string{"go.mod": "module example.com/links\n\ngo 1.26\n", "Dockerfile": ""}))
	if test := step(t, p, "test"); test.Image != "golang:1.26" || test.Commands[0] != "go test ./..." {
		t.Fatalf("test = %+v, want go test on Go 1.26", test)
	}
	step(t, p, "lint")
}

func TestTwoLanguagesKeepTheirStepsApart(t *testing.T) {
	p := Read(repo(map[string]string{"go.mod": "module x\ngo 1.26\n", "package.json": `{"scripts":{"test":"vitest run"}}`, "Dockerfile": ""}))
	step(t, p, "node test")
	step(t, p, "go test")
}

func TestWhatTheRulesCannotTellIsSaidAndNotGuessed(t *testing.T) {
	p := Read(repo(map[string]string{"main.rs": "", "Cargo.toml": ""}))
	if len(p.Steps) != 0 || p.Build != nil {
		t.Fatalf("plan = %+v, want no steps and no build for a language RAS doesn't know", p)
	}
	said := strings.Join(p.Unknown, " ")
	if !strings.Contains(said, "doesn't recognise the language") || !strings.Contains(said, "no Dockerfile") {
		t.Fatalf("unknown = %v, want both gaps named", p.Unknown)
	}
}

func TestADockerfileInDeployIsFoundAndASecondOneIsAPartOfTheRelease(t *testing.T) {
	p := Read(repo(map[string]string{
		"go.mod": "module x\ngo 1.26\n", "deploy/Dockerfile": "", "deploy/Dockerfile.migrate": "", "deploy/Dockerfile.dockerignore": "", ".dockerignore": "",
	}))
	if p.Build == nil || p.Build.Dockerfile != "deploy/Dockerfile" {
		t.Fatalf("build = %+v, want the Dockerfile in deploy", p.Build)
	}
	if len(p.Build.Parts) != 1 || p.Build.Parts[0].Name != "migrate" || p.Build.Parts[0].Dockerfile != "deploy/Dockerfile.migrate" {
		t.Fatalf("parts = %+v, want the migration as the one part", p.Build.Parts)
	}
	if len(p.Unknown) != 0 {
		t.Fatalf("unknown = %v, want nothing unknown", p.Unknown)
	}
}

func TestASecondDockerfileRASCannotNameIsSaidAndNotBuilt(t *testing.T) {
	p := Read(repo(map[string]string{"go.mod": "module x\ngo 1.26\n", "Dockerfile": "", "Dockerfile.Old Copy": ""}))
	if len(p.Build.Parts) != 0 || len(p.Unknown) != 1 || !strings.Contains(p.Unknown[0], "can't make a part's name") {
		t.Fatalf("parts = %+v, unknown = %v; want no part and the reason said", p.Build.Parts, p.Unknown)
	}
}

func TestAGoProjectsOwnLinterIsUsed(t *testing.T) {
	p := Read(repo(map[string]string{"go.mod": "module x\ngo 1.26\n", ".golangci.yml": "version: \"2\"\nlinters:\n  default: standard\n", "Dockerfile": ""}))
	lint := step(t, p, "lint")
	if lint.Image != "golangci/golangci-lint:latest" || lint.Commands[1] != "golangci-lint run ./..." || !strings.Contains(lint.Why, ".golangci.yml") {
		t.Fatalf("lint = %+v, want the linter's own image and the file that chose it", lint)
	}
	old := Read(repo(map[string]string{"go.mod": "module x\ngo 1.26\n", ".golangci.yml": "linters:\n  enable: [errcheck]\n"}))
	if lint := step(t, old, "lint"); lint.Image != "golangci/golangci-lint:v1.64" {
		t.Fatalf("lint = %+v, want the last release of the first major version for a config that doesn't say version 2", lint)
	}
}

const skipping = `package pgtest

func Open(t *testing.T) *sql.DB {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	return open(url)
}
`

func TestTestsThatSkipWithoutASettingAreNotTrustedUntilTheRepositoryAnswers(t *testing.T) {
	files := map[string]string{"go.mod": "module x\ngo 1.26\n", "Dockerfile": "", "internal/pgtest/pgtest.go": skipping,
		"internal/home.go":       "package x\nvar home = os.Getenv(\"HOME\")\n",
		"vendor/lib/lib_test.go": "package lib\nfunc T(t *testing.T) { if os.Getenv(\"VENDORED\") == \"\" { t.Skip() } }\n",
	}
	blocked := step(t, Read(repo(files)), "test")
	if !strings.Contains(blocked.Blocked, "TEST_DATABASE_URL") || !strings.Contains(blocked.Blocked, ".ras.json") {
		t.Fatalf("blocked = %q, want the setting named and where to answer", blocked.Blocked)
	}
	if strings.Contains(blocked.Blocked, "HOME") || strings.Contains(blocked.Blocked, "VENDORED") {
		t.Fatalf("blocked = %q, want only a setting the project's own tests skip without", blocked.Blocked)
	}

	files[".ras.json"] = `{"test": {"env": {"TEST_DATABASE_URL": "postgres://app:app@postgres:5432/app"},
		"beside": [{"name": "postgres", "image": "postgres:17-alpine", "env": {"POSTGRES_USER": "app"}}]}}`
	answered := step(t, Read(repo(files)), "test")
	if answered.Blocked != "" || answered.Env["TEST_DATABASE_URL"] == "" || len(answered.Beside) != 1 || answered.Beside[0].Image != "postgres:17-alpine" {
		t.Fatalf("test = %+v, want it trusted, with the setting and the database beside it", answered)
	}
	if lint := step(t, Read(repo(files)), "lint"); len(lint.Beside) != 0 || len(lint.Env) != 0 {
		t.Fatalf("lint = %+v, want what tests need given to tests only", lint)
	}
}

func TestAnAnswerFileThatIsNotJSONIsSaidAndIgnored(t *testing.T) {
	p := Read(repo(map[string]string{"go.mod": "module x\ngo 1.26\n", "Dockerfile": "", ".ras.json": "{test:"}))
	if len(p.Unknown) != 1 || !strings.Contains(p.Unknown[0], ".ras.json isn't valid JSON") {
		t.Fatalf("unknown = %v, want the broken file said", p.Unknown)
	}
}

func TestARepositoryWithItsOwnDockerfileIsOneService(t *testing.T) {
	got := Services(repo(map[string]string{"go.mod": "module x\ngo 1.26\n", "deploy/Dockerfile": "", "tools/gen/Dockerfile": ""}))
	if len(got) != 1 || got[0].Dir != "." || got[0].Name != "" || got[0].Plan.Build == nil {
		t.Fatalf("services = %+v, want the repository itself and nothing looked for inside it", got)
	}
}

func TestEveryFolderWithADockerfileIsAServiceNamedAfterIt(t *testing.T) {
	got := Services(repo(map[string]string{
		"README.md":                           "",
		"src/checkout/go.mod":                 "module checkout\ngo 1.26\n",
		"src/checkout/Dockerfile":             "",
		"src/checkout/tools/Dockerfile":       "", // inside a service: it belongs to checkout
		"src/cart/src/Dockerfile":             "", // one folder deeper than the service
		"src/cart/src/cart.csproj":            "",
		"src/email/requirements.txt":          "",
		"src/email/Dockerfile":                "",
		"docs/img/diagram.png":                "",
		"src/email/node_modules/x/Dockerfile": "",
		".github/workflows/Dockerfile":        "",
	}))
	var names []string
	for _, s := range got {
		names = append(names, s.Name+"@"+s.Dir)
	}
	if want := "cart@src/cart checkout@src/checkout email@src/email"; strings.Join(names, " ") != want {
		t.Fatalf("services = %v, want %s", names, want)
	}
	if checkout := got[1].Plan; len(checkout.Languages) != 1 || checkout.Languages[0] != "Go" || checkout.Build.Dockerfile != "Dockerfile" {
		t.Fatalf("checkout = %+v, want it read as its own Go project, with paths from its own folder", checkout)
	}
	if cart := got[0].Plan; cart.Build == nil || cart.Build.Dockerfile != "src/Dockerfile" {
		t.Fatalf("cart = %+v, want its Dockerfile found one folder down", cart.Build)
	}
}

func TestARepositoryWithNoDockerfileAnywhereIsStillOneServiceThatSaysSo(t *testing.T) {
	got := Services(repo(map[string]string{"main.py": "", "lib/util.py": ""}))
	if len(got) != 1 || got[0].Dir != "." || got[0].Plan.Build != nil || len(got[0].Plan.Unknown) == 0 {
		t.Fatalf("services = %+v, want the root alone, saying it can't be built", got)
	}
}

func TestAPushTouchesOnlyTheServicesWhoseFoldersItChanged(t *testing.T) {
	services := Services(repo(map[string]string{"src/cart/Dockerfile": "", "src/checkout/Dockerfile": "", "src/email/Dockerfile": "", "README.md": ""}))
	names := func(list []Service) string {
		var out []string
		for _, s := range list {
			out = append(out, s.Name)
		}
		return strings.Join(out, " ")
	}
	if got := names(Touched(services, []string{"src/cart/main.go", "src/email/templates/hi.html", "README.md"})); got != "cart email" {
		t.Fatalf("touched = %q, want cart and email", got)
	}
	if got := names(Touched(services, []string{"README.md", "src/cartridge/x"})); got != "" {
		t.Fatalf("touched = %q, want none: nothing in a service's folder changed", got)
	}
	if got := names(Touched(services, nil)); got != "cart checkout email" {
		t.Fatalf("touched = %q, want every service when what changed can't be told", got)
	}
	one := Services(repo(map[string]string{"Dockerfile": "", "main.go": ""}))
	if got := Touched(one, []string{"docs/notes.md"}); len(got) != 1 {
		t.Fatalf("touched = %+v, want a repository that is one service touched by any change", got)
	}
}

func TestAJavaProjectIsTestedWithItsOwnBuildTool(t *testing.T) {
	gradle := Read(repo(map[string]string{"build.gradle": "sourceCompatibility = JavaVersion.VERSION_21\n", "gradlew": "", "src/test/java/AdTest.java": "", "Dockerfile": ""}))
	if test := step(t, gradle, "test"); test.Commands[0] != "./gradlew test" || test.Image != "eclipse-temurin:21-jdk" || !strings.Contains(test.Why, "asks for Java 21") {
		t.Fatalf("test = %+v, want the project's Gradle wrapper on Java 21", test)
	}
	maven := Read(repo(map[string]string{"pom.xml": "<maven.compiler.release>17</maven.compiler.release>", "src/test/java/com/x/AdTest.java": "", "Dockerfile": ""}))
	if test := step(t, maven, "test"); test.Commands[0] != "mvn --batch-mode test" || test.Image != "maven:3-eclipse-temurin-17" {
		t.Fatalf("test = %+v, want Maven on Java 17", test)
	}
	untested := Read(repo(map[string]string{"build.gradle": "", "gradlew": "", "src/main/java/Ad.java": "", "Dockerfile": ""}))
	if len(untested.Steps) != 0 || len(untested.Unknown) != 1 || !strings.Contains(untested.Unknown[0], "no Java tests") {
		t.Fatalf("plan = %+v, want no steps and the missing tests said", untested)
	}
}

func TestADotNetProjectRunsItsTestProject(t *testing.T) {
	p := Read(repo(map[string]string{
		"cart.sln": "", "src/cart.csproj": "<TargetFramework>net10.0</TargetFramework>", "tests/cart.tests.csproj": "<TargetFramework>net10.0</TargetFramework>", "src/Dockerfile": "",
	}))
	test := step(t, p, "test")
	if len(p.Languages) != 1 || p.Languages[0] != ".NET" || test.Commands[0] != "dotnet test tests/cart.tests.csproj" || test.Image != "mcr.microsoft.com/dotnet/sdk:10.0" {
		t.Fatalf("languages = %v, test = %+v; want .NET 10.0 running its test project", p.Languages, test)
	}
}

func TestADockerfileForADevelopersMachineIsNotAJobToRelease(t *testing.T) {
	p := Read(repo(map[string]string{"go.mod": "module x\ngo 1.26\n", "Dockerfile": "", "Dockerfile.debug": "", "Dockerfile.dev": "", "Dockerfile.migrate": ""}))
	if len(p.Build.Parts) != 1 || p.Build.Parts[0].Name != "migrate" || len(p.Unknown) != 0 {
		t.Fatalf("parts = %+v, unknown = %v; want the migration as the one part and the debug and dev variants left out", p.Build.Parts, p.Unknown)
	}
}

func TestTheDockerfileSaysWhichPortTheServiceListensOn(t *testing.T) {
	for dockerfile, want := range map[string]int{
		"FROM golang AS build\nEXPOSE 6060\nFROM scratch\nEXPOSE 3550\n": 3550,
		"FROM scratch\n  expose 8080/tcp 9090\n":                         8080,
		"FROM scratch\nEXPOSE $PORT\n":                                   0,
		"FROM scratch\n# EXPOSE 8080\n":                                  0,
	} {
		p := Read(fstest.MapFS{"Dockerfile": {Data: []byte(dockerfile)}})
		if p.Build == nil || p.Build.Port != want {
			t.Errorf("%q: build = %+v, want port %d", dockerfile, p.Build, want)
		}
	}
}

func TestARepositoryCanSayHowItsServiceRuns(t *testing.T) {
	p := Read(fstest.MapFS{
		"Dockerfile": {Data: []byte("FROM scratch\n")},
		".ras.json":  {Data: []byte(`{"run": {"container": {"envFile": "/etc/api/api.env"}, "health": "http://127.0.0.1:8080/healthz"}}`)},
	})
	if !strings.Contains(string(p.Run), "/etc/api/api.env") {
		t.Fatalf("run = %s, want what .ras.json says", p.Run)
	}
}
