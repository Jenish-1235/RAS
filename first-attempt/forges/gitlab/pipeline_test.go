package gitlab

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Jenish-1235/ras/first-attempt/internal/plan"
)

var greeter = plan.Plan{
	Languages: []string{"Python"},
	Steps: []plan.Step{
		{Name: "lint", Image: "python:3.13-slim", Commands: []string{"python -m compileall -q ."}},
		{Name: "test", Image: "python:3.13-slim", Commands: []string{"python -m unittest"}},
	},
	Build: &plan.Build{Kind: "image", Dockerfile: "Dockerfile"},
}

// render returns the pipeline's jobs by name.
func render(t *testing.T, p plan.Plan, run Run) map[string]map[string]any {
	t.Helper()
	raw, err := Render([]plan.Service{{Dir: ".", Plan: p}}, run)
	if err != nil {
		t.Fatal(err)
	}
	var pipeline map[string]json.RawMessage
	if err := json.Unmarshal(raw, &pipeline); err != nil {
		t.Fatal(err)
	}
	jobs := map[string]map[string]any{}
	for name, body := range pipeline {
		if name == "stages" {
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

func script(job map[string]any) string {
	var lines []string
	for _, line := range job["script"].([]any) {
		lines = append(lines, line.(string))
	}
	return strings.Join(lines, "\n")
}

func TestARunOnTheProtectedDefaultBranchChecksBuildsPushesAndHandsOver(t *testing.T) {
	jobs := render(t, greeter, Run{Service: "greeter", RAS: "https://ras.example.com", Release: true})
	if len(jobs) != 4 {
		t.Fatalf("jobs = %v, want lint, test, build and release", jobs)
	}
	if jobs["test"]["stage"] != "verify" || jobs["test"]["image"] != "python:3.13-slim" {
		t.Fatalf("test = %v, want the plan's step in the verify stage", jobs["test"])
	}
	build := script(jobs["build"])
	for _, want := range []string{"docker login", "docker build --file 'Dockerfile'", "docker push", "RepoDigests"} {
		if !strings.Contains(build, want) {
			t.Fatalf("build runs:\n%s\nwant it to include %q", build, want)
		}
	}
	release := jobs["release"]
	token := release["id_tokens"].(map[string]any)["RAS_ID_TOKEN"].(map[string]any)
	if token["aud"] != "https://ras.example.com" || !strings.Contains(script(release), `ras release -service 'greeter' -image "$(cat image.txt)" -wait`) {
		t.Fatalf("release = %v, want an ID token issued for RAS and the image handed over by digest", release)
	}
}

func TestARunThatMayNotReleaseBuildsAndPushesNothing(t *testing.T) {
	jobs := render(t, greeter, Run{Service: "greeter", RAS: "https://ras.example.com"})
	if _, has := jobs["release"]; has {
		t.Fatal("a run that may not release has a release job")
	}
	build := script(jobs["build"])
	if !strings.Contains(build, "docker build") || strings.Contains(build, "docker push") || strings.Contains(build, "docker login") {
		t.Fatalf("build runs:\n%s\nwant a build and nothing pushed", build)
	}
}

func TestARepositoryRASCannotBuildFailsAndSaysWhy(t *testing.T) {
	gap := "There is no Dockerfile at the root, so RAS can't tell how to build this. It's needed."
	jobs := render(t, plan.Plan{Unknown: []string{gap}}, Run{Service: "x", RAS: "https://ras.example.com", Release: true})
	understand := script(jobs["understand"])
	if len(jobs) != 1 || !strings.HasSuffix(understand, "exit 1") || !strings.Contains(understand, `can'\''t tell how to build this`) {
		t.Fatalf("jobs = %v, want one failing job that prints the gap, safely quoted", jobs)
	}
}

func TestOnlyAPipelineThatReleasesNeedsItsServiceAndRASsAddress(t *testing.T) {
	one := []plan.Service{{Dir: ".", Plan: greeter}}
	if _, err := Render(one, Run{RAS: "https://ras.example.com", Release: true}); err == nil {
		t.Fatal("rendered a releasing pipeline without a service")
	}
	if _, err := Render(one, Run{}); err != nil {
		t.Fatalf("a merge request's run asks RAS for nothing: %v", err)
	}
}

func TestTheSharedEntryPipelineNamesRASAndRunsWhatThePlanJobWrote(t *testing.T) {
	entry := string(Entry("https://ras.example.com"))
	for _, want := range []string{"aud: https://ras.example.com", "RAS_URL: https://ras.example.com", "ras plan -pipeline gitlab > pipeline.yml", "artifact: pipeline.yml", "strategy: depend"} {
		if !strings.Contains(entry, want) {
			t.Fatalf("the entry pipeline lacks %q:\n%s", want, entry)
		}
	}
	if strings.Contains(entry, "{ras}") {
		t.Fatal("the entry pipeline still has a placeholder")
	}
}

func TestAPartIsBuiltPushedAndHandedOverWithTheService(t *testing.T) {
	withMigration := greeter
	withMigration.Build = &plan.Build{Kind: "image", Dockerfile: "deploy/Dockerfile", Parts: []plan.Part{{Name: "migrate", Dockerfile: "deploy/Dockerfile.migrate"}}}
	jobs := render(t, withMigration, Run{Service: "api", RAS: "https://ras.example.com", Release: true})

	build := script(jobs["build"])
	for _, want := range []string{
		`docker build --file 'deploy/Dockerfile.migrate'`, `--tag "$CI_REGISTRY_IMAGE/migrate:$CI_COMMIT_SHORT_SHA"`,
		`docker push "$CI_REGISTRY_IMAGE/migrate:$CI_COMMIT_SHORT_SHA"`, "> image-migrate.txt",
	} {
		if !strings.Contains(build, want) {
			t.Fatalf("build runs:\n%s\nwant it to include %q", build, want)
		}
	}
	if paths := jobs["build"]["artifacts"].(map[string]any)["paths"].([]any); len(paths) != 2 {
		t.Fatalf("the build keeps %v, want both digests", paths)
	}
	if release := script(jobs["release"]); !strings.Contains(release, `-image "$(cat image.txt)" -part migrate="$(cat image-migrate.txt)" -wait`) {
		t.Fatalf("release runs:\n%s\nwant the migration handed over as a part", release)
	}

	branch := script(render(t, withMigration, Run{})["build"])
	if !strings.Contains(branch, "Dockerfile.migrate") || strings.Contains(branch, "docker push") {
		t.Fatalf("on a branch the build runs:\n%s\nwant both images built and nothing pushed", branch)
	}
}

func TestATestStepGetsWhatItNeedsBesideItOrFailsSayingWhy(t *testing.T) {
	needy := plan.Plan{Build: greeter.Build, Steps: []plan.Step{{
		Name: "test", Image: "golang:1.26", Commands: []string{"go test ./..."},
		Env:    map[string]string{"TEST_DATABASE_URL": "postgres://app:app@postgres:5432/app"},
		Beside: []plan.Backing{{Name: "postgres", Image: "postgres:17-alpine", Env: map[string]string{"POSTGRES_USER": "app"}}},
	}}}
	test := render(t, needy, Run{})["test"]
	service := test["services"].([]any)[0].(map[string]any)
	if service["name"] != "postgres:17-alpine" || service["alias"] != "postgres" || test["variables"].(map[string]any)["TEST_DATABASE_URL"] == nil {
		t.Fatalf("test = %v, want the database beside it and the setting that points at it", test)
	}

	needy.Steps[0].Blocked = "The tests read TEST_DATABASE_URL and skip without it."
	blocked := script(render(t, needy, Run{})["test"])
	if !strings.Contains(blocked, "skip without it") || !strings.HasSuffix(blocked, "exit 1") || strings.Contains(blocked, "go test") {
		t.Fatalf("a step that can't be trusted runs:\n%s\nwant it to say why and fail, without running", blocked)
	}
}

// several returns the jobs of a pipeline for a repository of several services.
func several(t *testing.T, services []plan.Service, run Run) map[string]map[string]any {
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
		if name != "stages" {
			var j map[string]any
			if err := json.Unmarshal(body, &j); err != nil {
				t.Fatal(err)
			}
			jobs[name] = j
		}
	}
	return jobs
}

func TestEachServiceOfARepositoryIsItsOwnChainOfJobs(t *testing.T) {
	services := []plan.Service{
		{Name: "checkout", Dir: "src/checkout", Plan: greeter},
		{Name: "email", Dir: "src/email", Plan: plan.Plan{Build: &plan.Build{Kind: "image", Dockerfile: "Dockerfile"}}},
	}
	jobs := several(t, services, Run{RAS: "https://ras.example.com", Release: true, Takes: []string{"checkout", "email"}})
	if len(jobs) != 6 {
		t.Fatalf("jobs = %v, want checkout's lint, test, build and release, and email's build and release", jobs)
	}

	build := jobs["checkout build"]
	if needs := build["needs"].([]any); len(needs) != 2 || needs[0] != "checkout lint" || needs[1] != "checkout test" {
		t.Fatalf("checkout's build needs %v, want its own checks and no other service's", needs)
	}
	text := script(build)
	if !strings.HasPrefix(text, "cd 'src/checkout'") || !strings.Contains(text, `--tag "$CI_REGISTRY_IMAGE/checkout:$CI_COMMIT_SHORT_SHA" .`) {
		t.Fatalf("checkout builds with:\n%s\nwant it built from its own folder, under its own name", text)
	}
	if paths := build["artifacts"].(map[string]any)["paths"].([]any); paths[0] != "src/checkout/image.txt" {
		t.Fatalf("checkout's build keeps %v, want its digest where the release job will read it", paths)
	}
	release := jobs["checkout release"]
	if !strings.Contains(script(release), `ras release -service 'checkout' -image "$(cat src/checkout/image.txt)" -wait`) || release["needs"].([]any)[0] != "checkout build" {
		t.Fatalf("checkout's release = %v, want its own image handed over under its own name, after its own build", release)
	}
	if !strings.HasPrefix(script(jobs["checkout test"]), "cd 'src/checkout'") {
		t.Fatalf("checkout's test runs:\n%s\nwant it run in its own folder", script(jobs["checkout test"]))
	}
	if needs := jobs["email build"]["needs"].([]any); len(needs) != 0 {
		t.Fatalf("email's build needs %v, want nothing: it has no checks and must not wait for checkout's", needs)
	}
}

func TestAPushThatChangedNoServiceGetsAPipelineThatSaysSo(t *testing.T) {
	jobs := several(t, nil, Run{RAS: "https://ras.example.com", Release: true})
	if len(jobs) != 1 || !strings.Contains(script(jobs["nothing to do"]), "No service changed") {
		t.Fatalf("jobs = %v, want one job that says nothing changed, and passes", jobs)
	}
}

func TestAFolderRASWasNeverToldIsAServiceIsBuiltAndNotReleased(t *testing.T) {
	services := []plan.Service{
		{Name: "checkout", Dir: "src/checkout", Plan: plan.Plan{Build: &plan.Build{Kind: "image", Dockerfile: "Dockerfile"}}},
		{Name: "loadgenerator", Dir: "src/loadgenerator", Plan: plan.Plan{Build: &plan.Build{Kind: "image", Dockerfile: "Dockerfile"}}},
	}
	jobs := several(t, services, Run{RAS: "https://ras.example.com", Release: true, Takes: []string{"checkout"}})
	if jobs["checkout release"] == nil || jobs["loadgenerator release"] != nil {
		t.Fatalf("jobs = %v, want only checkout released", jobs)
	}
	if text := script(jobs["loadgenerator build"]); text == "" || strings.Contains(text, "docker push") {
		t.Fatalf("loadgenerator's build runs %q, want it built and nothing pushed", text)
	}
}
