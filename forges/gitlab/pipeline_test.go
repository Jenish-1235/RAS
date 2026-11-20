package gitlab

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/Jenish-1235/ras/internal/manifest"
)

// checkout is a service in a folder of its repository, with two checks, a
// migration, and a Dockerfile that is not beside its manifest.
var checkout = manifest.Located{Dir: "src/checkout", Manifest: manifest.Manifest{
	Service: "checkout",
	Build:   manifest.Build{Dockerfile: "docker/Dockerfile", Context: "."},
	Checks: map[string]manifest.Check{
		"lint": {Image: "golang:1.26", Run: []string{"go vet ./..."}},
		"test": {Image: "golang:1.26", Run: []string{"go test ./..."}, Env: map[string]string{"DB_URL": "postgres://db/test"},
			Beside: []manifest.Beside{{Name: "db", Image: "postgres:16", Env: map[string]string{"POSTGRES_PASSWORD": "it's a test"}}}},
	},
	Listens: manifest.Listens{Port: 5050},
	Jobs:    map[string]manifest.Job{"migrate": {Dockerfile: "Dockerfile.migrate", When: manifest.Before}},
}}

// mail is a service at its repository's root that says the least it can.
var mail = manifest.Located{Dir: ".", Manifest: manifest.Manifest{
	Service: "mail", Build: manifest.Build{Dockerfile: "Dockerfile"}, Listens: manifest.Listens{Port: 8080},
}}

var releasing = Run{RAS: "https://ras.example.com", Release: true, Takes: []string{"checkout", "mail"}}

// render returns the pipeline's jobs by name.
func render(t *testing.T, run Run, services ...manifest.Located) map[string]map[string]any {
	t.Helper()
	raw, err := Render(services, run)
	if err != nil {
		t.Fatal(err)
	}
	var pipeline map[string]json.RawMessage
	if err := json.Unmarshal(raw, &pipeline); err != nil {
		t.Fatal(err)
	}
	jobs := map[string]map[string]any{}
	for name, body := range pipeline {
		if name == "stages" || name == "workflow" {
			continue
		}
		var j map[string]any
		if err := json.Unmarshal(body, &j); err != nil {
			t.Fatal(err)
		}
		jobs[name] = j
	}
	return jobs
}

// script returns a job's commands as one text.
func script(job map[string]any) string {
	lines, _ := job["script"].([]any)
	var text []string
	for _, line := range lines {
		text = append(text, line.(string))
	}
	return strings.Join(text, "\n")
}

func TestARunOnTheProtectedDefaultBranchChecksBuildsPushesAndHandsOver(t *testing.T) {
	jobs := render(t, releasing, checkout)
	if len(jobs) != 4 {
		t.Fatalf("jobs = %v, want checkout's lint, test, build and release", jobs)
	}
	if lint := script(jobs["checkout lint"]); lint != "cd 'src/checkout'\ngo vet ./..." {
		t.Fatalf("lint runs %q, want the manifest's commands in the service's folder", lint)
	}

	build := jobs["checkout build"]
	if needs := build["needs"].([]any); len(needs) != 2 || needs[0] != "checkout lint" || needs[1] != "checkout test" {
		t.Fatalf("the build needs %v, want the service's own checks", needs)
	}
	text := script(build)
	for _, want := range []string{
		`case "$(uname -m)" in aarch64|arm64) arch=arm64 ;; *) arch=amd64 ;; esac`,
		`docker build --file 'src/checkout/docker/Dockerfile' --build-arg "VERSION=$CI_COMMIT_SHORT_SHA" --build-arg "BUILDPLATFORM=linux/$arch" --build-arg TARGETOS=linux --build-arg "TARGETARCH=$arch" --tag "$CI_REGISTRY_IMAGE/checkout:$CI_COMMIT_SHORT_SHA" 'src/checkout'`,
		`docker push "$CI_REGISTRY_IMAGE/checkout:$CI_COMMIT_SHORT_SHA"`,
		`> image-checkout.txt`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the build runs:\n%s\nwant it to run %s", text, want)
		}
	}

	release := jobs["checkout release"]
	if needs := release["needs"].([]any); len(needs) != 1 || needs[0] != "checkout build" {
		t.Fatalf("the release needs %v, want its own build", needs)
	}
	if text := script(release); !strings.Contains(text, `sha256sum < /tmp/ras`) || !strings.Contains(text, `/cli/SHA256SUMS`) {
		t.Fatalf("the release job runs\n%s\nwant the ras program checked against its checksum before it runs", text)
	}
	if text := script(release); !strings.Contains(text, `ras release -service 'checkout' -image "$(cat image-checkout.txt)" -part migrate="$(cat image-checkout-migrate.txt)" -wait`) {
		t.Fatalf("the release runs:\n%s\nwant the image and its migration handed over by digest", text)
	}
	token := release["id_tokens"].(map[string]any)["RAS_ID_TOKEN"].(map[string]any)
	if token["aud"] != "https://ras.example.com" || release["variables"].(map[string]any)["RAS_URL"] != "https://ras.example.com" {
		t.Fatalf("the release job is %v, want an ID token made out to RAS and no other credential", release)
	}
}

func TestAJobsImageIsBuiltAndPushedUnderItsService(t *testing.T) {
	text := script(render(t, releasing, checkout)["checkout build"])
	for _, want := range []string{
		`docker build --file 'src/checkout/Dockerfile.migrate' --build-arg "VERSION=$CI_COMMIT_SHORT_SHA" --build-arg "BUILDPLATFORM=linux/$arch" --build-arg TARGETOS=linux --build-arg "TARGETARCH=$arch" --tag "$CI_REGISTRY_IMAGE/checkout/migrate:$CI_COMMIT_SHORT_SHA" 'src/checkout'`,
		`docker push "$CI_REGISTRY_IMAGE/checkout/migrate:$CI_COMMIT_SHORT_SHA"`,
		`> image-checkout-migrate.txt`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the build runs:\n%s\nwant it to run %s", text, want)
		}
	}
}

func TestEveryJobIsInTheChildOfAMergeRequestsPipeline(t *testing.T) {
	// GitLab adds no job without rules of its own to a merge request's
	// pipeline, and fails a child pipeline that has no jobs.
	for _, run := range []Run{releasing, {Takes: []string{"checkout"}}} {
		raw, err := Render([]manifest.Located{checkout, mail}, run)
		if err != nil {
			t.Fatal(err)
		}
		var pipeline struct {
			Workflow struct{ Rules []map[string]string }
		}
		if err := json.Unmarshal(raw, &pipeline); err != nil || len(pipeline.Workflow.Rules) != 1 || pipeline.Workflow.Rules[0]["when"] != "always" {
			t.Fatalf("workflow = %+v (%v), want the pipeline always made", pipeline.Workflow, err)
		}
		for name, j := range render(t, run, checkout, mail) {
			if rules, _ := j["rules"].([]any); len(rules) != 1 || rules[0].(map[string]any)["when"] != "on_success" {
				t.Errorf("%s has rules %v, want it in every pipeline, a merge request's too", name, j["rules"])
			}
		}
	}
}

func TestARunThatMayNotReleaseBuildsAndPushesNothing(t *testing.T) {
	jobs := render(t, Run{}, checkout)
	if len(jobs) != 3 || jobs["checkout release"] != nil {
		t.Fatalf("jobs = %v, want the checks and the build and no release", jobs)
	}
	if text := script(jobs["checkout build"]); !strings.Contains(text, "docker build") || strings.Contains(text, "docker push") || strings.Contains(text, "docker login") {
		t.Fatalf("the build runs:\n%s\nwant it built and nothing pushed", text)
	}
}

func TestACheckGetsItsSettingsAndWhatItNeedsBesideIt(t *testing.T) {
	test := render(t, Run{}, checkout)["checkout test"]
	if test["variables"].(map[string]any)["DB_URL"] != "postgres://db/test" {
		t.Fatalf("the test runs with %v, want its settings", test["variables"])
	}
	beside := test["services"].([]any)[0].(map[string]any)
	if beside["name"] != "postgres:16" || beside["alias"] != "db" || beside["variables"].(map[string]any)["POSTGRES_PASSWORD"] != "it's a test" {
		t.Fatalf("beside the test runs %v, want the database it names", beside)
	}
}

func TestEachServiceIsItsOwnChainAndTheSameManifestsMakeTheSamePipeline(t *testing.T) {
	jobs := render(t, releasing, checkout, mail)
	if len(jobs) != 6 {
		t.Fatalf("jobs = %v, want checkout's four and mail's build and release", jobs)
	}
	if needs := jobs["mail build"]["needs"].([]any); len(needs) != 0 {
		t.Fatalf("mail's build needs %v, want nothing of checkout's", needs)
	}
	if text := script(jobs["mail build"]); !strings.Contains(text, `--file 'Dockerfile'`) || !strings.Contains(text, `"$CI_REGISTRY_IMAGE/mail:$CI_COMMIT_SHORT_SHA" '.'`) {
		t.Fatalf("mail's build runs:\n%s\nwant it built from the root under its own name", text)
	}
	first, _ := Render([]manifest.Located{checkout, mail}, releasing)
	second, _ := Render([]manifest.Located{checkout, mail}, releasing)
	if string(first) != string(second) {
		t.Fatal("the same manifests made two different pipelines")
	}
}

func TestAServiceRASWasNeverToldAboutIsBuiltAndNotReleased(t *testing.T) {
	jobs := render(t, Run{RAS: "https://ras.example.com", Release: true, Takes: []string{"checkout"}}, checkout, mail)
	if jobs["checkout release"] == nil || jobs["mail release"] != nil {
		t.Fatalf("jobs = %v, want only checkout released", jobs)
	}
	if text := script(jobs["mail build"]); text == "" || strings.Contains(text, "docker push") {
		t.Fatalf("mail's build runs %q, want it built and nothing pushed", text)
	}
}

func TestAPushThatChangedNoServiceGetsAPipelineThatSaysSo(t *testing.T) {
	jobs := render(t, releasing)
	if len(jobs) != 1 || !strings.Contains(script(jobs["nothing to do"]), "No service changed") {
		t.Fatalf("jobs = %v, want one job that says nothing changed", jobs)
	}
}

func TestOnlyAPipelineThatReleasesNeedsRASsAddress(t *testing.T) {
	if _, err := Render([]manifest.Located{mail}, Run{Release: true, Takes: []string{"mail"}}); err == nil {
		t.Fatal("a pipeline that releases was written without RAS's address")
	}
	if _, err := Render([]manifest.Located{mail}, Run{}); err != nil {
		t.Fatalf("a pipeline that only checks and builds: %v", err)
	}
}

func TestTheSharedEntryPipelineNamesRASAndRunsWhatThePlanJobWrote(t *testing.T) {
	entry := string(Entry("https://ras.example.com"))
	for _, want := range []string{"RAS_URL: https://ras.example.com", "aud: https://ras.example.com", "ras plan -pipeline gitlab > pipeline.yml", "artifact: pipeline.yml", "strategy: depend"} {
		if !strings.Contains(entry, want) {
			t.Errorf("the entry pipeline lacks %q:\n%s", want, entry)
		}
	}
	if strings.Contains(entry, "{ras}") {
		t.Fatal("the entry pipeline still has a placeholder")
	}
	var parsed struct {
		Plan struct{ Script []string } `yaml:"plan"`
	}
	if err := yaml.Unmarshal([]byte(entry), &parsed); err != nil || !slices.ContainsFunc(parsed.Plan.Script, func(line string) bool { return strings.Contains(line, "sha256sum < /tmp/ras") }) {
		t.Fatalf("the entry pipeline reads as %+v, %v; want YAML whose plan job checks the ras program before it runs it", parsed.Plan.Script, err)
	}
}

func TestAReadyMadeImageIsPinnedByItsDigestAndNeverBuilt(t *testing.T) {
	redis := manifest.Located{Dir: "deps/redis", Manifest: manifest.Manifest{Service: "redis", Image: "redis:7.4-alpine", Listens: manifest.Listens{Port: 6379}}}
	jobs := render(t, Run{RAS: "https://ras.example.com", Release: true, Takes: []string{"redis"}}, redis)
	if len(jobs) != 2 || jobs["redis build"] != nil {
		t.Fatalf("jobs = %v, want the image pinned and released, and nothing built", jobs)
	}
	pin := script(jobs["redis pin"])
	if !strings.Contains(pin, "docker pull --quiet 'redis:7.4-alpine'") || !strings.Contains(pin, "{{index .RepoDigests 0}}' 'redis:7.4-alpine' > image-redis.txt") {
		t.Fatalf("pin runs:\n%s\nwant the image fetched and its digest kept", pin)
	}
	if release := script(jobs["redis release"]); !strings.Contains(release, `ras release -service 'redis' -image "$(cat image-redis.txt)" -wait`) {
		t.Fatalf("release runs:\n%s\nwant the digest handed over, not the tag", release)
	}
	if needs := jobs["redis release"]["needs"].([]any); len(needs) != 1 || needs[0] != "redis pin" {
		t.Fatalf("the release needs %v, want the pin", needs)
	}
	// A run that may not release still fetches it, to find a name that doesn't exist.
	if jobs := render(t, Run{}, redis); len(jobs) != 1 || jobs["redis pin"] == nil {
		t.Fatalf("jobs = %v, want only the pin", jobs)
	}
}

func TestAJobOfTheServicesOwnImageBuildsNothingMore(t *testing.T) {
	api := manifest.Located{Dir: ".", Manifest: manifest.Manifest{Service: "api", Build: manifest.Build{Dockerfile: "Dockerfile"}, Listens: manifest.Listens{Port: 8080},
		Jobs: map[string]manifest.Job{"migrate": {Command: []string{"api", "migrate"}, When: manifest.Before}}}}
	jobs := render(t, Run{RAS: "https://ras.example.com", Release: true, Takes: []string{"api"}}, api)
	if text := script(jobs["api build"]) + script(jobs["api release"]); strings.Contains(text, "migrate") {
		t.Fatalf("the pipeline builds or hands over a migration image:\n%s\nwant the service's own image, which ras release names", text)
	}
}

func TestAHandOverWaitsForTheServicesItNeedsReleasedInTheSameRun(t *testing.T) {
	service := func(name string, settings map[string]manifest.Setting, needs ...string) manifest.Located {
		return manifest.Located{Dir: name, Manifest: manifest.Manifest{
			Service: name, Build: manifest.Build{Dockerfile: "Dockerfile"}, Listens: manifest.Listens{Port: 8080}, Settings: settings, Needs: needs,
		}}
	}
	catalog := service("catalog", nil)
	recs := service("recs", map[string]manifest.Setting{"CATALOG_ADDR": {From: "catalog"}, "SELF": {From: "recs"}, "MODE": {Value: "live"}})
	// The cart isn't released in this run: it is live already, or built only.
	front := service("front", map[string]manifest.Setting{"RECS_ADDR": {From: "recs"}}, "cart", "catalog")
	run := Run{RAS: "https://ras.example.com", Release: true, Takes: []string{"catalog", "recs", "front"}}
	jobs := render(t, run, catalog, recs, front)

	want := map[string]string{
		"catalog release": `["catalog build"]`,
		"recs release":    `["recs build",{"artifacts":false,"job":"catalog release"}]`,
		"front release":   `["front build",{"artifacts":false,"job":"catalog release"},{"artifacts":false,"job":"recs release"}]`,
	}
	for name, needs := range want {
		if got, _ := json.Marshal(jobs[name]["needs"]); string(got) != needs {
			t.Errorf("%s needs %s, want %s", name, got, needs)
		}
	}

	// Two that need each other could never start: said before GitLab is asked.
	catalog.Needs = []string{"front"}
	if _, err := Render([]manifest.Located{catalog, recs, front}, run); err == nil || !strings.Contains(err.Error(), "need each other, so neither could start first") {
		t.Fatalf("err = %v, want a circle of needs refused", err)
	}
}
