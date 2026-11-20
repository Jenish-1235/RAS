package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Jenish-1235/ras/forges/gitlab"
	"github.com/Jenish-1235/ras/internal/config"
	"github.com/Jenish-1235/ras/internal/engine"
	"github.com/Jenish-1235/ras/internal/policy"
)

const pinned = "registry.example.com/api@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

// repo is a folder that holds a small Go service with a migration image.
func repo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range map[string]string{"go.mod": "module example.com/api\n\ngo 1.26\n", "Dockerfile": "FROM scratch\nEXPOSE 8080\n", "Dockerfile.migrate": "FROM scratch\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// ras is a pretend RAS. It records what it was asked and says the caller is
// the pipeline of a project that builds the services it takes: "api", unless
// a test says otherwise.
type ras struct {
	*httptest.Server
	takes    []string
	built    map[string]string // by service: the commit RAS last took a build of it from
	asked    []string
	tokens   []string // what each caller sent to prove who it is
	versions []engine.Version
	attached []engine.Service
	forge    string // the GitLab it takes pipelines from, or "" for none
}

func newRAS(t *testing.T) *ras {
	t.Helper()
	r := &ras{takes: []string{"api"}}
	r.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.asked = append(r.asked, req.Method+" "+req.URL.Path)
		r.tokens = append(r.tokens, req.Header.Get("Authorization"))
		switch req.URL.Path {
		case "/api/forge":
			if r.forge == "" {
				w.WriteHeader(http.StatusNotFound)
				io.WriteString(w, `{"error": {"message": "RAS has no GitLab in its settings."}}`)
				return
			}
			io.WriteString(w, `{"url": "`+r.forge+`"}`)
		case "/api/state":
			view := engine.View{Me: policy.Actor{ID: "gitlab:project-42", Name: "platform/api pipeline", Kind: policy.CI, Services: r.takes}}
			for _, name := range r.takes {
				view.Services = append(view.Services, engine.ServiceView{Service: engine.Service{Name: name}, Commit: r.built[name]})
			}
			if err := json.NewEncoder(w).Encode(view); err != nil {
				t.Error(err)
			}
		case "/api/versions":
			var v engine.Version
			if err := json.NewDecoder(req.Body).Decode(&v); err != nil {
				t.Error(err)
			}
			r.versions = append(r.versions, v)
			io.WriteString(w, `{"version": "`+v.Tag+`", "release": null}`)
		case "/api/attachments":
			var in struct{ Services []engine.Service }
			if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
				t.Error(err)
			}
			// Each one takes the platform's path and a port, as the real RAS would say.
			r.attached = slices.Clone(in.Services)
			for i := range in.Services {
				in.Services[i].Path = []engine.StageSpec{{Name: "staging"}, {Name: "production"}}
				in.Services[i].Port = 20000 + i
			}
			if err := json.NewEncoder(w).Encode(in); err != nil {
				t.Error(err)
			}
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

// reviewed is repo with the manifest RAS itself drafts for it, as a
// reviewed and committed one would be.
func reviewed(t *testing.T) string {
	t.Helper()
	dir := repo(t)
	if _, err := say(t, "plan", "-write", "-service", "api", "-dir", dir); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestPlanShowsTheManifestItWouldWriteWithoutARunningRASOrAToken(t *testing.T) {
	dir := repo(t)
	said, err := say(t, "plan", "-service", "api", "-dir", dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"api has no ras.yaml. RAS would write ras.yaml:", "service: api", "go test ./...", "when: before", "RAS guessed:", "listens.port: Dockerfile exposes 8080"} {
		if !strings.Contains(said, want) {
			t.Fatalf("ras plan said:\n%s\nwant it to include %q", said, want)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "ras.yaml")); err == nil {
		t.Fatal("ras plan wrote into the repository without being asked to")
	}
}

func TestPlanWritesAManifestOnceAndFromThenOnSaysWhatTheRepositorySays(t *testing.T) {
	dir := reviewed(t)
	written, err := os.ReadFile(filepath.Join(dir, "ras.yaml"))
	if err != nil || !strings.Contains(string(written), "service: api") {
		t.Fatalf("the manifest written is %q, %v", written, err)
	}
	// A person's edit is never written over.
	if err := os.WriteFile(filepath.Join(dir, "ras.yaml"), append(written, "# reviewed\n"...), 0o644); err != nil {
		t.Fatal(err)
	}
	if said, err := say(t, "plan", "-write", "-dir", dir); err != nil || !strings.Contains(said, "Nothing to write") {
		t.Fatalf("writing again said %q, %v", said, err)
	}
	if kept, _ := os.ReadFile(filepath.Join(dir, "ras.yaml")); !strings.Contains(string(kept), "# reviewed") {
		t.Fatal("the manifest a person edited was replaced")
	}
	said, err := say(t, "plan", "-dir", dir)
	if err != nil || !strings.Contains(said, "This repository describes 1 service.") || !strings.Contains(said, "migrate (before traffic)") || strings.Contains(said, "would write") {
		t.Fatalf("ras plan said:\n%s\n%v\nwant what the manifest says and no draft", said, err)
	}
}

func TestOnTheProtectedDefaultBranchThePipelineReleasesWhatTheManifestDescribes(t *testing.T) {
	server := newRAS(t)
	t.Setenv("CI_COMMIT_BRANCH", "main")
	t.Setenv("CI_DEFAULT_BRANCH", "main")
	t.Setenv("CI_COMMIT_REF_PROTECTED", "true")

	said, err := say(t, "plan", "-pipeline", "gitlab", "-dir", reviewed(t))
	if err != nil {
		t.Fatal(err)
	}
	var pipeline map[string]json.RawMessage
	if err := json.Unmarshal([]byte(said), &pipeline); err != nil {
		t.Fatalf("the pipeline isn't JSON: %v\n%s", err, said)
	}
	if release := string(pipeline["api release"]); !strings.Contains(release, `ras release -service 'api'`) || !strings.Contains(release, "-part migrate=") {
		t.Fatalf("release = %s, want the service handed over with its migration", release)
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

	said, err := say(t, "plan", "-pipeline", "gitlab", "-dir", reviewed(t))
	if err != nil {
		t.Fatal(err)
	}
	var pipeline map[string]json.RawMessage
	if err := json.Unmarshal([]byte(said), &pipeline); err != nil {
		t.Fatal(err)
	}
	if _, releases := pipeline["api release"]; releases || pipeline["api build"] == nil || pipeline["api test"] == nil {
		t.Fatalf("jobs = %v, want checks and a build and no release", said)
	}
	if len(server.asked) != 0 {
		t.Fatalf("RAS was asked %v, want nothing: an unprotected branch would be refused", server.asked)
	}
}

func TestARepositoryWithoutAManifestGetsNoPipelineAndIsToldWhy(t *testing.T) {
	newRAS(t)
	if _, err := say(t, "plan", "-pipeline", "gitlab", "-dir", repo(t)); err == nil || !strings.Contains(err.Error(), "has no ras.yaml") {
		t.Fatalf("got %v, want the pipeline refused: RAS guesses nothing", err)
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

func TestReleaseSendsWhatTheManifestOfThisCommitSaysAboutRunningTheService(t *testing.T) {
	server := newRAS(t)
	dir := reviewed(t)
	manifest, err := os.OpenFile(filepath.Join(dir, "ras.yaml"), os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := manifest.WriteString("settings:\n  REDIS_ADDR: {from: redis}\n  API_KEY: {secret: api-key, generate: true}\n"); err != nil {
		t.Fatal(err)
	}
	if err := manifest.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := say(t, "release", "-service", "api", "-image", pinned, "-part", "migrate="+pinned, "-dir", dir); err != nil {
		t.Fatal(err)
	}
	v := server.versions[0]
	if v.Listens == nil || v.Listens.Port != 8080 || len(v.Jobs) != 1 || v.Jobs[0].Name != "migrate" || v.Jobs[0].After {
		t.Fatalf("version = %+v, want where the manifest says it listens and its migration before traffic", v)
	}
	if want := []engine.Setting{{Name: "API_KEY", Secret: "api-key", Generate: true}, {Name: "REDIS_ADDR", From: "redis"}}; !slices.Equal(v.Settings, want) {
		t.Fatalf("settings = %+v, want %+v", v.Settings, want)
	}

	// A manifest that can't be followed stops the release where it is read.
	if err := os.WriteFile(filepath.Join(dir, "ras.yaml"), []byte("service: api\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := say(t, "release", "-service", "api", "-image", pinned, "-dir", dir); err == nil || !strings.Contains(err.Error(), "ras.yaml: build.dockerfile") {
		t.Fatalf("got %v, want the release refused with the manifest's fault named", err)
	}
	if len(server.versions) != 1 {
		t.Fatalf("RAS was handed %d versions, want the second never sent", len(server.versions))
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

// shop is a git repository of two services, cart and checkout, with three
// commits: both services, then a change to checkout, then one to cart.
func shop(t *testing.T) (dir string, commits [3]string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	dir = t.TempDir()
	write := func(name, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	commit := func(message string) string {
		git(t, dir, "add", "-A")
		git(t, dir, "commit", "-q", "-m", message)
		return git(t, dir, "rev-parse", "HEAD")
	}
	git(t, dir, "init", "-q", "-b", "main")
	for _, service := range []string{"cart", "checkout"} {
		write("src/"+service+"/Dockerfile", "FROM scratch\n")
		write("src/"+service+"/ras.yaml", manifestOf(service, 8080))
	}
	commits[0] = commit("two services")
	write("src/checkout/main.go", "package main\n")
	commits[1] = commit("change checkout")
	write("src/cart/main.go", "package main\n")
	commits[2] = commit("change the cart")
	return dir, commits
}

// jobsOf runs `ras plan -pipeline gitlab` in dir and returns the names of
// the jobs it wrote.
func jobsOf(t *testing.T, dir string) []string {
	t.Helper()
	said, err := say(t, "plan", "-pipeline", "gitlab", "-dir", dir)
	if err != nil {
		t.Fatal(err)
	}
	var pipeline map[string]json.RawMessage
	if err := json.Unmarshal([]byte(said), &pipeline); err != nil {
		t.Fatalf("the pipeline isn't JSON: %v\n%s", err, said)
	}
	delete(pipeline, "stages")
	delete(pipeline, "workflow")
	return slices.Sorted(maps.Keys(pipeline))
}

func TestAServiceIsBuiltWhenItChangedSinceRASLastTookABuildOfIt(t *testing.T) {
	dir, commits := shop(t)
	server := newRAS(t)
	server.takes = []string{"cart", "checkout"}
	t.Setenv("CI_COMMIT_BRANCH", "main")
	t.Setenv("CI_DEFAULT_BRANCH", "main")
	t.Setenv("CI_COMMIT_REF_PROTECTED", "true")
	t.Setenv("CI_COMMIT_SHA", commits[2])
	// This push changed the cart only.
	t.Setenv("CI_COMMIT_BEFORE_SHA", commits[1])
	both := []string{"cart build", "cart release", "checkout build", "checkout release"}

	// Checkout's pipeline failed at the commit before, so RAS still has
	// its build from the first commit. It is built again now, though this
	// push didn't touch it.
	server.built = map[string]string{"cart": commits[1], "checkout": commits[0]}
	if got := jobsOf(t, dir); !slices.Equal(got, both) {
		t.Fatalf("jobs = %v, want checkout built again along with the cart", got)
	}
	// RAS has checkout as of the commit before: only the cart is due.
	server.built["checkout"] = commits[1]
	if got := jobsOf(t, dir); !slices.Equal(got, []string{"cart build", "cart release"}) {
		t.Fatalf("jobs = %v, want only the cart", got)
	}
	// The pipeline is run again for a commit RAS already has both from.
	server.built = map[string]string{"cart": commits[2], "checkout": commits[2]}
	if got := jobsOf(t, dir); !slices.Equal(got, []string{"nothing to do"}) {
		t.Fatalf("jobs = %v, want nothing built twice", got)
	}
	// A service RAS never took a build of, or took from a commit this
	// clone doesn't hold, is always due.
	server.built = map[string]string{"cart": strings.Repeat("a", 40)}
	if got := jobsOf(t, dir); !slices.Equal(got, both) {
		t.Fatalf("jobs = %v, want both: RAS can't tell what changed, so it builds", got)
	}
}

func TestOnABranchThatMayNotReleaseOnlyWhatThePushChangedIsChecked(t *testing.T) {
	dir, commits := shop(t)
	server := newRAS(t)
	t.Setenv("CI_COMMIT_BRANCH", "try-something")
	t.Setenv("CI_DEFAULT_BRANCH", "main")
	t.Setenv("CI_COMMIT_SHA", commits[2])
	t.Setenv("CI_COMMIT_BEFORE_SHA", commits[1])
	if got := jobsOf(t, dir); !slices.Equal(got, []string{"cart build"}) {
		t.Fatalf("jobs = %v, want the cart built and nothing released", got)
	}
	// A first push has no commit before it, so RAS can't tell what changed.
	t.Setenv("CI_COMMIT_BEFORE_SHA", strings.Repeat("0", 40))
	if got := jobsOf(t, dir); !slices.Equal(got, []string{"cart build", "checkout build"}) {
		t.Fatalf("jobs = %v, want every service treated as changed", got)
	}
	if len(server.asked) != 0 {
		t.Fatalf("RAS was asked %v, want nothing", server.asked)
	}
}

// lab is a pretend GitLab that holds one project, lab/shop, as number 5.
// It records the settings the project was given, and the merge request
// that was opened on it with the commit behind it.
type lab struct {
	*httptest.Server
	settings map[string]any
	commit   map[string]any
	request  map[string]any
}

func newLab(t *testing.T) *lab {
	t.Helper()
	f := &lab{}
	into := func(req *http.Request, to *map[string]any) {
		if err := json.NewDecoder(req.Body).Decode(to); err != nil {
			t.Error(err)
		}
	}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		switch what := req.Method + " " + req.URL.EscapedPath(); {
		case req.Header.Get("PRIVATE-TOKEN") != "a-person's-forge-token":
			w.WriteHeader(http.StatusUnauthorized)
		case what == "GET /api/v4/projects/lab%2Fshop":
			io.WriteString(w, `{"id": 5, "path_with_namespace": "lab/shop", "default_branch": "main"}`)
		case what == "PUT /api/v4/projects/5":
			into(req, &f.settings)
			io.WriteString(w, `{}`)
		case what == "GET /api/v4/projects/5/merge_requests" && f.request == nil:
			io.WriteString(w, `[]`)
		case what == "GET /api/v4/projects/5/merge_requests":
			io.WriteString(w, `[{"web_url": "`+f.URL+`/lab/shop/-/merge_requests/1"}]`)
		case what == "POST /api/v4/projects/5/repository/commits":
			into(req, &f.commit)
			io.WriteString(w, `{}`)
		case what == "POST /api/v4/projects/5/merge_requests":
			into(req, &f.request)
			io.WriteString(w, `{"web_url": "`+f.URL+`/lab/shop/-/merge_requests/1"}`)
		default:
			http.NotFound(w, req)
		}
	}))
	t.Cleanup(f.Close)
	t.Setenv("GITLAB_TOKEN", "a-person's-forge-token")
	answering(t, "", false)
	return f
}

// answering makes what a person types at the terminal typed, or says no
// person is there.
func answering(t *testing.T, typed string, person bool) {
	t.Helper()
	was := terminal
	terminal = func() (io.Reader, bool) { return strings.NewReader(typed), person }
	t.Cleanup(func() { terminal = was })
}

// twoWaysIn is a repository whose Compose file puts two services on port 80.
var twoWaysIn = map[string]string{
	"compose.yaml":     "services:\n  web:\n    build: ./web\n    ports: [\"80:8080\"]\n  admin:\n    build: ./admin\n    ports: [\"80:9000\"]\n",
	"web/Dockerfile":   "FROM scratch\nEXPOSE 8080\n",
	"admin/Dockerfile": "FROM scratch\nEXPOSE 9000\n",
}

// checkout is a checkout of lab/shop from the pretend GitLab, holding files.
func checkout(t *testing.T, f *lab, files map[string]string) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	dir := t.TempDir()
	for name, content := range files {
		if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git(t, dir, "init", "-q", "-b", "main")
	git(t, dir, "remote", "add", "origin", f.URL+"/lab/shop.git")
	return dir
}

// manifestOf is the least a service's manifest can say.
func manifestOf(service string, port int) string {
	return fmt.Sprintf("service: %s\nbuild: {dockerfile: Dockerfile}\nlistens: {port: %d}\n", service, port)
}

func TestAttachPutsEveryServiceTheRepositoryDescribesUnderRASInOneStep(t *testing.T) {
	server, hub := newRAS(t), newLab(t)
	server.forge = hub.URL
	dir := checkout(t, hub, map[string]string{
		// Two services that listen on the same port are no trouble: each
		// gets a port of its own on a machine.
		"src/cart/ras.yaml":   manifestOf("cart", 8080),
		"src/cart/Dockerfile": "FROM scratch\n",
		"src/mail/ras.yaml":   manifestOf("mail", 8080),
		"src/mail/Dockerfile": "FROM scratch\n",
		// A folder that says nothing about itself is not a service.
		"src/loadgenerator/Dockerfile": "FROM scratch\n",
	})

	said, err := say(t, "attach", "-dir", dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, s := range server.attached {
		names = append(names, s.Name)
		if s.Origin == nil || *s.Origin != (engine.Origin{ID: "5", Path: "lab/shop"}) || s.Port != 0 || len(s.Path) != 0 {
			t.Errorf("RAS was told %+v, want only the service's name and the project it is built from", s)
		}
	}
	if !slices.Equal(names, []string{"cart", "mail"}) {
		t.Fatalf("RAS was told of %v, want cart and mail", names)
	}
	if hub.settings["ci_config_path"] != server.URL+"/forge/gitlab/pipeline.yml" {
		t.Errorf("the project was set to %v, want RAS's pipeline", hub.settings)
	}
	for _, want := range []string{"Attached lab/shop to RAS: 2 services, released along staging, production.", "reached on port 20000 of each machine", "reached on port 20001", "pipeline is now RAS's"} {
		if !strings.Contains(said, want) {
			t.Errorf("it said:\n%s\nwant it to say %q", said, want)
		}
	}
	for _, sent := range server.tokens {
		if strings.Contains(sent, "forge-token") {
			t.Fatal("the person's forge token was sent to RAS")
		}
	}

	// A repository whose services belong on some stages only says which.
	if _, err := say(t, "attach", "-dir", dir, "-stages", "staging,canary"); err != nil {
		t.Fatal(err)
	}
	if got := server.attached[0].Stages; !slices.Equal(got, []string{"staging", "canary"}) {
		t.Fatalf("RAS was told the stages %v, want staging and canary", got)
	}
}

func TestAttachOpensAMergeRequestForARepositoryThatDescribesNoServiceAndChangesNothingElse(t *testing.T) {
	server, hub := newRAS(t), newLab(t)
	server.forge = hub.URL
	dir := checkout(t, hub, map[string]string{
		"go.mod":             "module example.com/shop\n\ngo 1.26\n",
		"Dockerfile":         "FROM scratch\nEXPOSE 8080\n",
		"Dockerfile.migrate": "FROM scratch\n",
		"Dockerfile.seed":    "FROM scratch\n",
		// How it runs, which RAS reads the way the cluster would.
		"k8s/shop.yaml": "kind: Deployment\nmetadata: {name: shop}\nspec:\n  template:\n    spec:\n      containers: [{image: shop, ports: [{containerPort: 8080}]}]\n",
	})

	said, err := say(t, "attach", "-dir", dir)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(server.asked, []string{"GET /api/forge"}) || hub.settings != nil {
		t.Fatalf("RAS was asked %v and the project set to %v, want neither touched before the merge", server.asked, hub.settings)
	}
	if hub.commit["branch"] != "ras/describe-services" || hub.commit["start_branch"] != "main" {
		t.Fatalf("the commit is %v, want a branch of its own off the default one", hub.commit)
	}
	files := hub.commit["actions"].([]any)
	file := files[0].(map[string]any)
	if len(files) != 1 || file["action"] != "create" || file["file_path"] != "ras.yaml" || !strings.Contains(file["content"].(string), "service: shop") || !strings.Contains(file["content"].(string), "port: 8080") {
		t.Fatalf("the commit adds %v, want the service's manifest, named after its project", files)
	}
	description := hub.request["description"].(string)
	for _, want := range []string{"### shop (`ras.yaml`)", "listens.port: ", "jobs.seed.when", "What a person has to decide before merging", "### The repository\n\nWhat RAS read, and what it left out:\n- RAS read k8s"} {
		if !strings.Contains(description, want) {
			t.Errorf("the merge request says:\n%s\nwant it to say %q", description, want)
		}
	}
	// What is about the repository comes before any one service, and only once.
	if strings.Index(description, "### The repository") > strings.Index(description, "### shop") || strings.Count(description, "RAS read k8s") != 1 {
		t.Errorf("the merge request says:\n%s\nwant what RAS read of the repository first, once", description)
	}
	if hub.request["target_branch"] != "main" || hub.request["source_branch"] != "ras/describe-services" {
		t.Fatalf("the merge request is %v", hub.request)
	}
	for _, want := range []string{hub.URL + "/lab/shop/-/merge_requests/1", "to decide: jobs.seed.when", "Nothing is attached yet"} {
		if !strings.Contains(said, want) {
			t.Errorf("it said:\n%s\nwant it to say %q", said, want)
		}
	}

	// Asked again before the merge, it points at the one that is open.
	hub.commit = nil
	said, err = say(t, "attach", "-dir", dir)
	if err != nil || !strings.Contains(said, "is already open") || hub.commit != nil {
		t.Fatalf("it said:\n%s\n%v\nand committed %v; want the open merge request and no second one", said, err, hub.commit)
	}
}

func TestAttachLeavesUndescribedFoldersAloneUnlessAskedToDraftThem(t *testing.T) {
	server, hub := newRAS(t), newLab(t)
	server.forge = hub.URL
	dir := checkout(t, hub, map[string]string{
		"src/cart/ras.yaml":   manifestOf("cart", 8080),
		"src/cart/Dockerfile": "FROM scratch\n",
		"src/mail/Dockerfile": "FROM scratch\nEXPOSE 8080\n",
	})
	said, err := say(t, "attach", "-dir", dir)
	if err != nil || len(server.attached) != 1 || hub.commit != nil || !strings.Contains(said, "1 folder without a ras.yaml, so not attached: mail") {
		t.Fatalf("it said:\n%s\n%v\nwant cart attached and mail named, with no merge request", said, err)
	}
	said, err = say(t, "attach", "-draft", "-dir", dir)
	if err != nil || hub.commit == nil || !strings.Contains(said, "/merge_requests/1") || len(server.attached) != 1 {
		t.Fatalf("it said:\n%s\n%v\nwant a merge request for mail and cart attached as before", said, err)
	}
}

func TestAttachSaysWhenThereIsNothingToAttachAndWhichTokenItNeeds(t *testing.T) {
	server, hub := newRAS(t), newLab(t)
	server.forge = hub.URL
	dir := checkout(t, hub, map[string]string{"README.md": "nothing here runs\n"})
	if _, err := say(t, "attach", "-dir", dir); err == nil || !strings.Contains(err.Error(), "found no service in lab/shop") {
		t.Fatalf("got %v, want to be told there is nothing to attach", err)
	}
	if !slices.Equal(server.asked, []string{"GET /api/forge"}) || hub.settings != nil || hub.commit != nil {
		t.Fatal("something was changed for a repository with no service")
	}
	t.Setenv("GITLAB_TOKEN", "")
	if _, err := say(t, "attach", "-dir", dir); err == nil || !strings.Contains(err.Error(), "never sent to RAS") {
		t.Fatalf("got %v, want to be told which token is needed and where it goes", err)
	}
}

func TestAttachSendsTheGitLabTokenOnlyToTheGitLabRASTrusts(t *testing.T) {
	server, hub := newRAS(t), newLab(t)
	var reached []string
	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		reached = append(reached, req.Method+" "+req.URL.Path+" "+req.Header.Get("PRIVATE-TOKEN"))
		http.NotFound(w, req)
	}))
	defer elsewhere.Close()
	dir := checkout(t, hub, map[string]string{"src/cart/ras.yaml": manifestOf("cart", 8080), "src/cart/Dockerfile": "FROM scratch\n"})
	// A clone of the project from somewhere else, with a password in it.
	git(t, dir, "remote", "set-url", "origin", strings.Replace(elsewhere.URL, "://", "://oauth2:hunter2@", 1)+"/lab/shop.git")

	_, err := say(t, "attach", "-dir", dir)
	if err == nil || !strings.Contains(err.Error(), "RAS has no GitLab in its settings") {
		t.Fatalf("got %v, want a refusal while RAS names no GitLab", err)
	}
	server.forge = hub.URL
	_, err = say(t, "attach", "-dir", dir)
	if err == nil || !strings.Contains(err.Error(), "isn't a project on "+hub.URL) || !strings.Contains(err.Error(), "sent nowhere") {
		t.Fatalf("got %v, want a refusal that names the GitLab RAS trusts", err)
	}
	if strings.Contains(err.Error(), "hunter2") {
		t.Fatal("the refusal repeats the password in origin's address")
	}
	if len(reached) != 0 || len(server.attached) != 0 || hub.settings != nil {
		t.Fatalf("the other host was sent %v and RAS attached %v, want nothing sent anywhere", reached, server.attached)
	}
}

func TestAttachAsksAPersonAtTheTerminalAndWritesTheAnswerIn(t *testing.T) {
	server, hub := newRAS(t), newLab(t)
	server.forge = hub.URL
	dir := checkout(t, hub, twoWaysIn)
	// A slip, then web as the way in; admin's health page and text left; web's page a slip, then /healthz; its text left.
	answering(t, "7\n2\n\n\nhealthz\n/healthz\n\n", true)

	said, err := say(t, "attach", "-dir", dir)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(said, "RAS has 5 questions it can ask you now") || !strings.Contains(said, `"7" isn't one of the answers`) || !strings.Contains(said, `"healthz" isn't a path`) {
		t.Fatalf("it said:\n%s\nwant the question asked once and the slip caught", said)
	}
	files := hub.commit["actions"].([]any)
	for _, f := range files {
		file := f.(map[string]any)
		public := strings.Contains(file["content"].(string), "public: true")
		web := strings.HasPrefix(file["file_path"].(string), "web/")
		if public != web || web != strings.Contains(file["content"].(string), "health: /healthz") {
			t.Errorf("%s says:\n%s\nwant only web the way in, answering on /healthz", file["file_path"], file["content"])
		}
	}
	body := hub.request["description"].(string)
	if !strings.Contains(body, "### Answered when attaching") || !strings.Contains(body, "What platform/api pipeline answered") || !strings.Contains(body, "**shop-web**") {
		t.Fatalf("the merge request says:\n%s\nwant the answer and who gave it", body)
	}
	if strings.Contains(body, "What a person has to decide before merging:\n- listens.public") {
		t.Fatal("the merge request still asks what was answered")
	}
}

func TestAPersonMayLeaveAQuestionForTheTeamOrStopBeforeAnythingIsSent(t *testing.T) {
	server, hub := newRAS(t), newLab(t)
	server.forge = hub.URL
	dir := checkout(t, hub, twoWaysIn)

	// Stopping partway sends nothing anywhere.
	answering(t, "", true)
	if _, err := say(t, "attach", "-dir", dir); err == nil || !strings.Contains(err.Error(), "nothing was sent anywhere") || hub.commit != nil || hub.request != nil {
		t.Fatalf("got %v with commit %v, want nothing sent", err, hub.commit)
	}
	// Enter leaves it for the team.
	answering(t, "\n\n\n\n\n", true)
	if _, err := say(t, "attach", "-dir", dir); err != nil {
		t.Fatal(err)
	}
	body := hub.request["description"].(string)
	if strings.Contains(body, "Answered when attaching") || !strings.Contains(body, "listens.public: shop-admin, shop-web are each reached from outside") {
		t.Fatalf("the merge request says:\n%s\nwant the question left for the team", body)
	}
	// Once one is open, nobody is asked again.
	answering(t, "1\n", true)
	said, err := say(t, "attach", "-dir", dir)
	if err != nil || strings.Contains(said, "Answer 1-") || !strings.Contains(said, "already open") {
		t.Fatalf("it said:\n%s\n%v\nwant no questions for a merge request already open", said, err)
	}
}

func TestAFolderAPersonLeavesOutIsNotProposedAndWhatRASCantBuildIsSaid(t *testing.T) {
	server, hub := newRAS(t), newLab(t)
	server.forge = hub.URL
	dir := checkout(t, hub, map[string]string{
		"compose.yaml":     "services:\n  web:\n    build: ./web\n    healthcheck: {test: [\"CMD\", \"curl\", \"-f\", \"http://localhost:8080/up\"]}\n",
		"web/Dockerfile":   "FROM scratch\nEXPOSE 8080\n",
		"tools/Dockerfile": "FROM scratch\n",
	})
	answering(t, "2\n", true) // tools is no service
	if _, err := say(t, "attach", "-dir", dir); err != nil {
		t.Fatal(err)
	}
	for _, f := range hub.commit["actions"].([]any) {
		if name := f.(map[string]any)["file_path"].(string); strings.HasPrefix(name, "tools/") {
			t.Fatalf("proposed %s, which the person left out", name)
		}
	}

	// PetClinic's shape: Compose holds only a database, the app has no Dockerfile.
	server, hub = newRAS(t), newLab(t)
	server.forge = hub.URL
	dir = checkout(t, hub, map[string]string{"compose.yaml": "services:\n  db:\n    image: postgres:18\n", "pom.xml": "<project/>\n"})
	answering(t, "", false)
	said, err := say(t, "attach", "-dir", dir)
	if err != nil || !strings.Contains(said, "Not drafted: Java code in .") || !strings.Contains(hub.request["description"].(string), "Java code in .: no Compose service builds it") {
		t.Fatalf("it said:\n%s\n%v\nwant the app RAS can't build said, in the output and the merge request", said, err)
	}
}

func TestAttachSaysWhichSecretsAPersonPutsOnTheMachinesAndWhere(t *testing.T) {
	server, hub := newRAS(t), newLab(t)
	server.forge = hub.URL
	// No value anywhere: a person puts it there. A secret the machine makes is never listed.
	dir := checkout(t, hub, map[string]string{
		"compose.yaml":   "services:\n  web:\n    build: ./web\n    environment:\n      PAYMENT_KEY: ${PAYMENT_KEY}\n",
		"web/Dockerfile": "FROM scratch\n",
	})
	if _, err := say(t, "attach", "-dir", dir); err != nil {
		t.Fatal(err)
	}
	where := "payment-key (for shop-web): on a machine, the file /etc/ras/secrets/5/payment-key"
	if body := hub.request["description"].(string); !strings.Contains(body, "### Secrets a person puts on the machines") || !strings.Contains(body, where) {
		t.Fatalf("the merge request says:\n%s\nwant the secret to place and where", body)
	}

	// Once the manifests are merged, attaching says it again.
	reviewed := checkout(t, hub, map[string]string{
		"web/ras.yaml":   "service: web\nbuild: {dockerfile: Dockerfile}\nsettings:\n  PAYMENT_KEY: {secret: payment-key}\n  TOKEN: {secret: token, generate: true}\n",
		"web/Dockerfile": "FROM scratch\n",
	})
	said, err := say(t, "attach", "-dir", reviewed)
	if err != nil || !strings.Contains(said, "payment-key (for web): on a machine, the file /etc/ras/secrets/5/payment-key") || strings.Contains(said, "secrets/5/token") {
		t.Fatalf("it said:\n%s\n%v\nwant the secret to place listed, and none the machine makes", said, err)
	}
}

func TestWaitingForAReleaseEndsWhenItWaitsForAPerson(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		waiting := engine.ReleaseView{Release: engine.Release{ID: "r-0007", Status: engine.Progressing},
			Explanation: engine.Explanation{Sentence: "Ready for production. Waiting for a person to approve.", Needs: "approval"}}
		_ = json.NewEncoder(w).Encode(engine.View{Releases: []engine.ReleaseView{waiting}})
	}))
	defer server.Close()
	var out bytes.Buffer
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c := client{Client: config.Client{URL: server.URL, Token: "t"}, out: &out}
	if err := c.follow(ctx, "r-0007"); err != nil {
		t.Fatalf("got %v, want the pipeline's part done while a person is asked", err)
	}
	if !strings.Contains(out.String(), "goes on when a person approves") {
		t.Fatalf("said %q", out.String())
	}
}

func TestPlanWritesADraftIntoAFolderItMakes(t *testing.T) {
	dir := t.TempDir()
	compose := "services:\n  cache:\n    image: redis:7.4-alpine\n"
	if err := os.WriteFile(filepath.Join(dir, "compose.yaml"), []byte(compose), 0o600); err != nil {
		t.Fatal(err)
	}
	if said, err := say(t, "plan", "-write", "-dir", dir); err != nil {
		t.Fatalf("ras plan -write said %q, %v", said, err)
	}
	if written, err := os.ReadFile(filepath.Join(dir, "ras", "cache", "ras.yaml")); err != nil || !strings.Contains(string(written), "image: redis:7.4-alpine") {
		t.Fatalf("the draft of a service run from an image is %q, %v", written, err)
	}
}

func TestAJobOfTheServicesOwnImageIsHandedOverAsThatImage(t *testing.T) {
	server := newRAS(t)
	dir := reviewed(t)
	if err := os.WriteFile(filepath.Join(dir, "ras.yaml"), []byte("service: api\nbuild: {dockerfile: Dockerfile}\nlistens: {port: 8080}\njobs: {migrate: {command: [api, migrate], when: before}}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := say(t, "release", "-service", "api", "-image", pinned, "-dir", dir); err != nil {
		t.Fatal(err)
	}
	v := server.versions[0]
	if v.Parts["migrate"] != pinned || len(v.Jobs) != 1 || strings.Join(v.Jobs[0].Command, " ") != "api migrate" {
		t.Fatalf("version = %+v, want the migration as the service's own image with its command", v)
	}
}
