package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Jenish-1235/ras/first-attempt/forges/gitlab"
	"github.com/Jenish-1235/ras/first-attempt/internal/engine"
	"github.com/Jenish-1235/ras/first-attempt/internal/policy"
)

const pinned = "registry.example.com/api@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

// repo is a folder that holds a small Go service with a migration image.
func repo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range map[string]string{"go.mod": "module example.com/api\n\ngo 1.26\n", "Dockerfile": "FROM scratch\n", "Dockerfile.migrate": "FROM scratch\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// ras is a pretend RAS. It records what it was asked and says the caller is
// the pipeline of a project that builds the service "api".
type ras struct {
	*httptest.Server
	asked    []string
	versions []engine.Version
}

func newRAS(t *testing.T) *ras {
	t.Helper()
	r := &ras{}
	r.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.asked = append(r.asked, req.Method+" "+req.URL.Path)
		switch req.URL.Path {
		case "/api/state":
			io.WriteString(w, `{"me": {"id": "gitlab:platform/api", "name": "platform/api pipeline", "kind": "ci", "services": ["api"]}}`)
		case "/api/versions":
			var v engine.Version
			if err := json.NewDecoder(req.Body).Decode(&v); err != nil {
				t.Error(err)
			}
			r.versions = append(r.versions, v)
			io.WriteString(w, `{"version": "`+v.Tag+`", "release": null}`)
		default:
			http.NotFound(w, req)
		}
	}))
	t.Cleanup(r.Close)
	t.Setenv("RAS_URL", r.URL)
	t.Setenv("RAS_ID_TOKEN", "a-job's-id-token")
	return r
}

// say runs the command line and returns what it printed.
func say(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	err := run(context.Background(), args, &out)
	return out.String(), err
}

func TestPlanDescribesARepositoryWithoutARunningRASOrAToken(t *testing.T) {
	said, err := say(t, "plan", "-dir", repo(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"This is a Go project.", "go test ./...", "go.mod asks for Go 1.26", "the migrate image Dockerfile.migrate describes"} {
		if !strings.Contains(said, want) {
			t.Fatalf("ras plan said:\n%s\nwant it to include %q", said, want)
		}
	}
}

func TestOnTheProtectedDefaultBranchThePipelineReleasesTheServiceRASNames(t *testing.T) {
	server := newRAS(t)
	t.Setenv("CI_COMMIT_BRANCH", "main")
	t.Setenv("CI_DEFAULT_BRANCH", "main")
	t.Setenv("CI_COMMIT_REF_PROTECTED", "true")

	said, err := say(t, "plan", "-pipeline", "gitlab", "-dir", repo(t))
	if err != nil {
		t.Fatal(err)
	}
	var pipeline map[string]json.RawMessage
	if err := json.Unmarshal([]byte(said), &pipeline); err != nil {
		t.Fatalf("the pipeline isn't JSON: %v\n%s", err, said)
	}
	if !strings.Contains(string(pipeline["release"]), `ras release -service 'api'`) || !strings.Contains(string(pipeline["release"]), "-part migrate=") {
		t.Fatalf("release = %s, want the service RAS named handed over with its migration", pipeline["release"])
	}
	if len(server.asked) != 1 || server.asked[0] != "GET /api/state" {
		t.Fatalf("RAS was asked %v, want only who the pipeline is", server.asked)
	}
}

func TestOnAnyOtherBranchThePipelineChecksAndBuildsAndAsksRASNothing(t *testing.T) {
	server := newRAS(t)
	t.Setenv("CI_COMMIT_BRANCH", "try-something")
	t.Setenv("CI_DEFAULT_BRANCH", "main")
	t.Setenv("CI_COMMIT_REF_PROTECTED", "false")

	said, err := say(t, "plan", "-pipeline", "gitlab", "-dir", repo(t))
	if err != nil {
		t.Fatal(err)
	}
	var pipeline map[string]json.RawMessage
	if err := json.Unmarshal([]byte(said), &pipeline); err != nil {
		t.Fatal(err)
	}
	if _, releases := pipeline["release"]; releases || pipeline["build"] == nil || pipeline["test"] == nil {
		t.Fatalf("jobs = %v, want checks and a build and no release", said)
	}
	if len(server.asked) != 0 {
		t.Fatalf("RAS was asked %v, want nothing: an unprotected branch would be refused", server.asked)
	}
}

func TestReleaseHandsOverAnImageAndItsPartsUnderATagOfThisJobsOwn(t *testing.T) {
	server := newRAS(t)
	t.Setenv("CI_COMMIT_SHA", "dc0819d4c0ffee00dc0819d4c0ffee00dc0819d4")
	t.Setenv("CI_JOB_ID", "46")

	if _, err := say(t, "release", "-service", "api", "-image", pinned, "-part", "migrate="+pinned); err != nil {
		t.Fatal(err)
	}
	if len(server.versions) != 1 {
		t.Fatalf("RAS was handed %d versions, want one", len(server.versions))
	}
	v := server.versions[0]
	if v.Ref != pinned || v.Parts["migrate"] != pinned || v.Artifact != "" {
		t.Fatalf("version = %+v, want the image and its migration, and no build uploaded", v)
	}
	if !strings.HasSuffix(v.Tag, "-dc0819d4-46") {
		t.Fatalf("tag = %q, want it to end with the commit and the job, so the job can be run again", v.Tag)
	}
}

func TestReleaseRefusesWhatCouldChangeAfterItWasTested(t *testing.T) {
	server := newRAS(t)
	cases := map[string][]string{
		"an image named by a tag":   {"release", "-service", "api", "-image", "registry.example.com/api:latest"},
		"a part named by a tag":     {"release", "-service", "api", "-image", pinned, "-part", "migrate=registry.example.com/api/migrate:latest"},
		"a part without an image":   {"release", "-service", "api", "-part", "migrate=" + pinned, "-dir", t.TempDir()},
		"a release without service": {"release", "-image", pinned},
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := say(t, args...); err == nil {
				t.Fatal("it was accepted")
			}
		})
	}
	if len(server.versions) != 0 {
		t.Fatalf("RAS was handed %+v, want nothing handed over", server.versions)
	}
}

func TestAPipelineIsKnownByItsProjectsIDNotByWhatTheProjectIsCalled(t *testing.T) {
	links := policy.Actor{ID: "gitlab:project-42", Name: "platform/links pipeline", Kind: policy.CI, Services: []string{"links"}}
	byID := func(projectID string) (policy.Actor, bool) { return links, projectID == "42" }

	if actor, _, ok := attached(gitlab.Pipeline{ProjectID: "42", Project: "platform/links-renamed", Ref: "main", Protected: true}, byID); !ok || actor.ID != links.ID {
		t.Fatalf("a renamed project: %+v, %v; want it still known, by its ID", actor, ok)
	}
	// The old project is gone and another one took its path.
	_, refusal, ok := attached(gitlab.Pipeline{ProjectID: "77", Project: "platform/links", Ref: "main", Protected: true}, byID)
	if ok || !strings.Contains(refusal, "isn't attached to platform/links (project 77)") {
		t.Fatalf("another project at the same path: ok = %v, %q; want it refused", ok, refusal)
	}
	_, refusal, ok = attached(gitlab.Pipeline{ProjectID: "42", Project: "platform/links", Ref: "try-something"}, byID)
	if ok || !strings.Contains(refusal, "protected branch") {
		t.Fatalf("an unprotected branch: ok = %v, %q; want it refused", ok, refusal)
	}
}

// git runs a git command in dir and returns what it printed.
func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=Test", "-c", "user.email=test@example.com"}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestOnlyTheServicesAPushChangedGetJobs(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	dir := t.TempDir()
	write := func(name, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git(t, dir, "init", "-q", "-b", "main")
	write("src/cart/Dockerfile", "FROM scratch\n")
	write("src/checkout/Dockerfile", "FROM scratch\n")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "two services")
	before := git(t, dir, "rev-parse", "HEAD")
	write("src/cart/main.go", "package main\n")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "change the cart")

	newRAS(t)
	t.Setenv("CI_COMMIT_BRANCH", "main")
	t.Setenv("CI_DEFAULT_BRANCH", "main")
	t.Setenv("CI_COMMIT_REF_PROTECTED", "true")
	t.Setenv("CI_COMMIT_SHA", git(t, dir, "rev-parse", "HEAD"))
	jobs := func() map[string]json.RawMessage {
		t.Helper()
		said, err := say(t, "plan", "-pipeline", "gitlab", "-dir", dir)
		if err != nil {
			t.Fatal(err)
		}
		var pipeline map[string]json.RawMessage
		if err := json.Unmarshal([]byte(said), &pipeline); err != nil {
			t.Fatalf("the pipeline isn't JSON: %v\n%s", err, said)
		}
		return pipeline
	}

	t.Setenv("CI_COMMIT_BEFORE_SHA", before)
	if got := jobs(); got["cart release"] == nil || got["checkout build"] != nil {
		t.Fatalf("jobs = %v, want the cart released and checkout left alone", keys(got))
	}
	// A first push has no commit before it, so RAS can't tell what changed.
	t.Setenv("CI_COMMIT_BEFORE_SHA", strings.Repeat("0", 40))
	if got := jobs(); got["cart release"] == nil || got["checkout release"] == nil {
		t.Fatalf("jobs = %v, want every service released when what changed can't be told", keys(got))
	}
}

func keys(m map[string]json.RawMessage) []string {
	var names []string
	for name := range m {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}
