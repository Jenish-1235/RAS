package agent

import (
	"archive/tar"
	"bytes"
	"cmp"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Jenish-1235/ras/drivers/hosts"
	"github.com/Jenish-1235/ras/pkg/driver"
)

// archive packs files into a .tar.gz and returns it with its SHA-256.
func archive(t *testing.T, files map[string]string) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	zipped := gzip.NewWriter(&buf)
	packed := tar.NewWriter(zipped)
	for name, content := range files {
		if err := packed.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(content)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := packed.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	packed.Close()
	zipped.Close()
	sum := sha256.Sum256(buf.Bytes())
	return buf.Bytes(), hex.EncodeToString(sum[:])
}

// machine is one pretend host: an agent, and a "service" that is healthy
// when the release it was last restarted on contains a file named ok.
type machine struct {
	agent    *Agent
	mu       sync.Mutex
	healthy  bool
	restarts int
	stops    int
	dir      string
}

func (m *machine) Restart(_ context.Context, _ string, _ hosts.Run, current string) error {
	_, err := os.Stat(filepath.Join(current, "ok"))
	m.mu.Lock()
	m.healthy = err == nil
	m.restarts++
	m.mu.Unlock()
	return nil
}

func (m *machine) Stop(context.Context, string, hosts.Run) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.healthy = false
	m.stops++
	return nil
}

func (m *machine) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.healthy {
		w.WriteHeader(http.StatusServiceUnavailable)
	}
}

// site is a fleet behind its real HTTP handler, an artifact server and hosts.
type site struct {
	t         *testing.T
	fleet     *hosts.Fleet
	machines  []*machine
	artifacts map[string][]byte
	base      string
	work      driver.Workload
}

func newSite(t *testing.T, hostCount int) *site {
	t.Helper()
	s := &site{t: t, artifacts: map[string][]byte{}, work: driver.Workload{Target: "vms", Service: "links"}}
	files := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := s.artifacts[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write(body)
	}))
	t.Cleanup(files.Close)
	s.base = files.URL

	s.fleet = hosts.New(map[string]hosts.Run{"links": {Unit: "links.service", Health: "{health}"}}, "", time.Now)
	ras := httptest.NewServer(hosts.Handler(map[string]*hosts.Fleet{"vms": s.fleet}, func(r *http.Request) (string, string, bool) {
		id, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		return id, "vms", ok
	}))
	t.Cleanup(ras.Close)

	for i := range hostCount {
		m := &machine{dir: t.TempDir()}
		health := httptest.NewServer(m)
		t.Cleanup(health.Close)
		m.agent = New(ras.URL, string(rune('a'+i)), m.dir, 0, m, slog.New(slog.NewTextHandler(io.Discard, nil)))
		m.agent.StartTimeout = 300 * time.Millisecond
		// Each host has its own health address, which the fleet's one setting can't hold.
		m.agent.healthOverride = health.URL
		s.machines = append(s.machines, m)
	}
	return s
}

// publish puts a release on the artifact server and returns its version.
func (s *site) publish(name string, files map[string]string) string {
	body, digest := archive(s.t, files)
	s.artifacts["/"+name] = body
	return s.base + "/" + name + "#sha256=" + digest
}

// settle steps every agent and applies the split until the fleet answers
// something other than "still moving".
func (s *site) settle(split driver.Split) error {
	s.t.Helper()
	var err error
	for range 200 {
		for _, m := range s.machines {
			if stepErr := m.agent.Step(context.Background()); stepErr != nil {
				s.t.Fatal(stepErr)
			}
		}
		var pending *driver.Pending
		if err = s.fleet.Apply(context.Background(), s.work, split); !errors.As(err, &pending) {
			return err
		}
		time.Sleep(10 * time.Millisecond) // lets the agents' background switches finish
	}
	s.t.Fatalf("the fleet never settled: %v", err)
	return nil
}

func (s *site) running() map[string]int {
	counts := map[string]int{}
	for _, h := range s.fleet.Hosts() {
		counts[h.Services["links"].Version]++
	}
	return counts
}

func TestAFleetRollsForwardHostByHostAndBack(t *testing.T) {
	s := newSite(t, 4)
	v1 := s.publish("v1.tar.gz", map[string]string{"ok": "", "bin/links": "one"})
	v2 := s.publish("v2.tar.gz", map[string]string{"ok": "", "bin/links": "two"})

	if err := s.settle(driver.Split{Stable: v1}); err != nil {
		t.Fatal(err)
	}
	if got := s.running(); got[v1] != 4 {
		t.Fatalf("after the first release: %v, want all four hosts on v1", got)
	}

	steps := []struct{ weight, onNew int }{{25, 1}, {50, 2}, {100, 4}}
	for _, step := range steps {
		if err := s.settle(driver.Split{Stable: v1, Candidate: v2, Weight: step.weight}); err != nil {
			t.Fatal(err)
		}
		if got := s.running(); got[v2] != step.onNew {
			t.Fatalf("at %d%%: %v, want %d hosts on v2", step.weight, got, step.onNew)
		}
	}
	if content, _ := os.ReadFile(filepath.Join(s.machines[0].dir, "links", "current", "bin", "links")); string(content) != "two" {
		t.Fatalf("host a's current release holds %q, want v2's file", content)
	}

	if err := s.settle(driver.Split{Stable: v1}); err != nil {
		t.Fatal(err)
	}
	if got := s.running(); got[v1] != 4 {
		t.Fatalf("after rolling back: %v, want all four hosts on v1", got)
	}
	for range 2 { // one round to probe, one to report it
		if err := s.settle(driver.Split{Stable: v1}); err != nil {
			t.Fatal(err)
		}
	}
	sample, _ := s.fleet.Sample(context.Background(), s.work, v1, time.Minute)
	if sample.Requests == 0 || sample.ErrorRate != 0 {
		t.Fatalf("sample = %+v, want healthy probes from the hosts", sample)
	}
}

func TestAReleaseThatDoesNotAnswerIsRejectedAndTheHostGoesBack(t *testing.T) {
	s := newSite(t, 2)
	v1 := s.publish("v1.tar.gz", map[string]string{"ok": ""})
	bad := s.publish("bad.tar.gz", map[string]string{"broken": ""})
	if err := s.settle(driver.Split{Stable: v1}); err != nil {
		t.Fatal(err)
	}

	var rejected *driver.Rejected
	if err := s.settle(driver.Split{Stable: v1, Candidate: bad, Weight: 50}); !errors.As(err, &rejected) {
		t.Fatalf("err = %v, want the fleet to reject a release that fails its health check", err)
	}
	if err := s.settle(driver.Split{Stable: v1}); err != nil {
		t.Fatal(err)
	}
	if got := s.running(); got[v1] != 2 {
		t.Fatalf("after going back: %v, want both hosts on v1", got)
	}
}

func TestADownloadThatDoesNotMatchItsDigestNeverRuns(t *testing.T) {
	s := newSite(t, 1)
	v1 := s.publish("v1.tar.gz", map[string]string{"ok": ""})
	if err := s.settle(driver.Split{Stable: v1}); err != nil {
		t.Fatal(err)
	}
	v2 := s.publish("v2.tar.gz", map[string]string{"ok": "", "new": ""})
	s.artifacts["/v2.tar.gz"], _ = archive(t, map[string]string{"ok": "", "new": "tampered"})

	var rejected *driver.Rejected
	err := s.settle(driver.Split{Stable: v1, Candidate: v2, Weight: 100})
	if !errors.As(err, &rejected) || !strings.Contains(rejected.Detail, "SHA-256") {
		t.Fatalf("err = %v, want a rejection that names the digest", err)
	}
	if got := s.running(); got[v1] != 1 {
		t.Fatalf("running %v, want the host still on v1: the bad download must never start", got)
	}
}

func TestExtractRefusesAnythingThatCouldEscapeTheRelease(t *testing.T) {
	cases := map[string]tar.Header{
		"a path that climbs out": {Name: "../evil", Typeflag: tar.TypeReg},
		"an absolute path":       {Name: "/etc/cron.d/evil", Typeflag: tar.TypeReg},
		"a symlink":              {Name: "link", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"},
	}
	for name, header := range cases {
		t.Run(name, func(t *testing.T) {
			var buf bytes.Buffer
			zipped := gzip.NewWriter(&buf)
			packed := tar.NewWriter(zipped)
			if err := packed.WriteHeader(&header); err != nil {
				t.Fatal(err)
			}
			packed.Close()
			zipped.Close()
			if err := extract(&buf, t.TempDir()); err == nil {
				t.Fatal("extract accepted it")
			}
		})
	}
}

func TestAVersionWithoutADigestIsRefused(t *testing.T) {
	for _, version := range []string{"https://example.com/a.tar.gz", "https://example.com/a.tar.gz#sha256=abc", "file:///a.tar.gz#sha256=" + strings.Repeat("0", 64), "1.2.0"} {
		if _, _, err := parse(version); err == nil {
			t.Fatalf("parse accepted %q", version)
		}
	}
}

func TestAnAgentThatRestartsLeavesARunningServiceAlone(t *testing.T) {
	s := newSite(t, 1)
	v1 := s.publish("v1.tar.gz", map[string]string{"ok": ""})
	if err := s.settle(driver.Split{Stable: v1}); err != nil {
		t.Fatal(err)
	}
	m := s.machines[0]

	// The agent's process is replaced; the service it started keeps running.
	fresh := New(m.agent.url, m.agent.token, m.dir, 0, m, slog.New(slog.NewTextHandler(io.Discard, nil)))
	fresh.healthOverride = m.agent.healthOverride
	m.agent = fresh
	if err := s.settle(driver.Split{Stable: v1}); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.restarts != 1 {
		t.Fatalf("the service was restarted %d times, want once: the new agent found it already running v1", m.restarts)
	}
}

// box is a pretend host that runs containers: an image is healthy when its
// name starts with "ok".
type box struct {
	mu       sync.Mutex
	pulled   []string
	running  string
	way      string // the revision the running container was started with
	replaced int
	jobs     []string // the images of the jobs that were run to their end
	looked   []string // the images of the jobs looked for, as ordered before
	removed  int
	restarts int // how often the running container was restarted
}

func (b *box) Remove(context.Context, string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.running, b.removed = "", b.removed+1
	return nil
}

// Said is what the running container printed: a broken one crashed.
func (b *box) Said(context.Context, string, hosts.Container) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if strings.Contains(b.running, "broken") {
		return "starting\npanic: environment variable \"CART_ADDR\" not set\n\ngoroutine 1 [running]:\n\t/src/main.go:220\nexit status 2\n", nil
	}
	return "listening on :8080\n", nil
}

// Finish runs a job: one whose image name starts with "ok" succeeds. One
// ordered before is found, and ended well.
func (b *box) Finish(_ context.Context, _, _, _, image string, _ hosts.Container, again bool) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if again {
		b.looked = append(b.looked, image)
		return nil
	}
	b.jobs = append(b.jobs, image)
	if !strings.HasPrefix(image, "ok") {
		return errors.New("exit status 1: relation \"labs\" already exists")
	}
	return nil
}

func (b *box) Running(context.Context, string) (string, string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.running, b.way, nil
}

// Up says the container has stayed up when its image name starts with "ok".
func (b *box) Up(context.Context, string) (bool, int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return strings.HasPrefix(b.running, "ok"), b.restarts, nil
}

func (b *box) Pull(_ context.Context, image string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.pulled = append(b.pulled, image)
	return nil
}

func (b *box) Replace(_ context.Context, _, image, revision string, _ hosts.Container) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.running, b.way, b.replaced = image, revision, b.replaced+1
	return nil
}

func (b *box) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !strings.HasPrefix(b.running, "ok") {
		w.WriteHeader(http.StatusServiceUnavailable)
	}
}

// yard is a fleet whose one service runs as a container on one host.
func yard(t *testing.T) (*site, *box) {
	t.Helper()
	s := &site{t: t, work: driver.Workload{Target: "metal", Service: "links"}}
	s.fleet = hosts.New(map[string]hosts.Run{"links": {Container: &hosts.Container{Publish: []string{"8080:80"}}, Health: "{health}"}}, "", time.Now)
	ras := httptest.NewServer(hosts.Handler(map[string]*hosts.Fleet{"metal": s.fleet}, func(r *http.Request) (string, string, bool) {
		id, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		return id, "metal", ok
	}))
	t.Cleanup(ras.Close)

	b := &box{}
	health := httptest.NewServer(b)
	t.Cleanup(health.Close)
	m := &machine{dir: t.TempDir()}
	m.agent = New(ras.URL, "a", m.dir, 0, m, slog.New(slog.NewTextHandler(io.Discard, nil)))
	m.agent.StartTimeout = 300 * time.Millisecond
	m.agent.healthOverride = health.URL
	m.agent.Containers = b
	s.machines = []*machine{m}
	return s, b
}

func pinned(name string) string {
	sum := sha256.Sum256([]byte(name))
	return name + "@sha256:" + hex.EncodeToString(sum[:])
}

func TestAContainerServiceIsPulledReplacedAndRolledBack(t *testing.T) {
	s, b := yard(t)
	v1, v2, bad := pinned("ok/links-1"), pinned("ok/links-2"), pinned("broken/links")

	if err := s.settle(driver.Split{Stable: v1}); err != nil {
		t.Fatal(err)
	}
	if err := s.settle(driver.Split{Stable: v1, Candidate: v2, Weight: 100}); err != nil {
		t.Fatal(err)
	}
	if b.running != v2 || len(b.pulled) != 2 {
		t.Fatalf("running %q after pulling %v, want v2 after pulling both", b.running, b.pulled)
	}

	var rejected *driver.Rejected
	err := s.settle(driver.Split{Stable: v2, Candidate: bad, Weight: 100})
	if !errors.As(err, &rejected) || !strings.Contains(rejected.Detail, "health check") {
		t.Fatalf("err = %v, want the image that doesn't answer rejected", err)
	}
	if err := s.settle(driver.Split{Stable: v2}); err != nil {
		t.Fatal(err)
	}
	if b.running != v2 {
		t.Fatalf("running %q after going back, want v2", b.running)
	}
	if s.machines[0].restarts != 0 {
		t.Fatal("a container service must never go through the archive runner")
	}
}

func TestAContainerServiceRefusesATagAndAnAgentWithoutDocker(t *testing.T) {
	s, b := yard(t)
	v1 := pinned("ok/links-1")
	if err := s.settle(driver.Split{Stable: v1}); err != nil {
		t.Fatal(err)
	}

	var rejected *driver.Rejected
	err := s.settle(driver.Split{Stable: v1, Candidate: "registry.example.com/links:latest", Weight: 100})
	if !errors.As(err, &rejected) || !strings.Contains(rejected.Detail, "pinned by digest") {
		t.Fatalf("err = %v, want a tag refused", err)
	}
	if len(b.pulled) != 1 || b.running != v1 {
		t.Fatalf("pulled %v and running %q, want nothing pulled for a tag and v1 untouched", b.pulled, b.running)
	}

	s.machines[0].agent.Containers = nil
	err = s.settle(driver.Split{Stable: v1, Candidate: pinned("ok/links-2"), Weight: 100})
	if !errors.As(err, &rejected) || !strings.Contains(rejected.Detail, "containers") {
		t.Fatalf("err = %v, want an agent without Docker to say so", err)
	}
}

func TestAnAgentThatRestartsLeavesARunningContainerAlone(t *testing.T) {
	s, b := yard(t)
	v1 := pinned("ok/links-1")
	if err := s.settle(driver.Split{Stable: v1}); err != nil {
		t.Fatal(err)
	}
	m := s.machines[0]
	fresh := New(m.agent.url, m.agent.token, m.dir, 0, m, slog.New(slog.NewTextHandler(io.Discard, nil)))
	fresh.healthOverride, fresh.Containers = m.agent.healthOverride, b
	m.agent = fresh
	if err := s.settle(driver.Split{Stable: v1}); err != nil {
		t.Fatal(err)
	}
	if b.replaced != 1 {
		t.Fatalf("the container was replaced %d times, want once: the new agent found it already running v1", b.replaced)
	}
}

func TestDockerRefusesValuesThatCouldBeReadAsOptions(t *testing.T) {
	image := pinned("ok/links-1")
	for name, how := range map[string]hosts.Container{
		"a port mapping":  {Publish: []string{"--privileged"}},
		"a settings file": {EnvFile: "--volume=/:/host"},
		"a folder":        {Volumes: []string{"links-data:/data"}},
		"a network":       {Network: "--privileged"},
	} {
		if err := (Docker{}).Replace(context.Background(), "links", image, "", how); err == nil || strings.Contains(err.Error(), "docker ") {
			t.Errorf("%s: err = %v, want it refused before docker is run", name, err)
		}
	}
	if err := (Docker{}).Replace(context.Background(), "-links", image, "", hosts.Container{}); err == nil || strings.Contains(err.Error(), "docker ") {
		t.Errorf("a service name: err = %v, want it refused before docker is run", err)
	}
}

func TestWhatAProgramPrintedIsReportedByTheLineThatSaysWhy(t *testing.T) {
	for printed, want := range map[string]string{
		// A job's progress, then why it stopped.
		"skip 001_workspaces\nskip 002_labs\nmigrate failed: apply 006: duplicate key\n": "migrate failed: apply 006: duplicate key",
		// Go says why first, above the goroutines.
		`{"message":"starting"}` + "\npanic: environment variable \"CART_ADDR\" not set\n\ngoroutine 1 [running]:\nmain.mustMapEnv(...)\n\t/src/main.go:220 +0x84\nexit status 2\n": `panic: environment variable "CART_ADDR" not set`,
		// Python says it last, under its traceback.
		"Traceback (most recent call last):\n  File \"/app/server.py\", line 9, in <module>\n    port = os.environ[\"PORT\"]\nKeyError: 'PORT'\n": "KeyError: 'PORT'",
		// Node, above where it happened.
		"node:internal/modules/cjs/loader:1228\nError: Cannot find module 'express'\n    at Module._resolveFilename (node:internal/modules/cjs/loader:1225:15)\n": "Error: Cannot find module 'express'",
		// Java's last cause is the one to fix.
		"Exception in thread \"main\" java.lang.IllegalStateException: startup\n\tat App.main(App.java:3)\nCaused by: java.net.ConnectException: Connection refused\n\t... 1 more\n": "Caused by: java.net.ConnectException: Connection refused",
		// Nothing says what went wrong: the last thing it said.
		"listening on :8080\nwaiting for the database\n": "waiting for the database",
		"\n\n": "",
	} {
		if said := cause(printed); said != want {
			t.Errorf("from %q, cause = %q, want %q", printed, said, want)
		}
	}
	if long := cause(strings.Repeat("x", 2*maxDetail)); len(long) > maxDetail+4 {
		t.Fatalf("cause kept %d characters, want it cut near %d", len(long), maxDetail)
	}
}

// run steps the host until the fleet says how the job ended.
func (s *site) run(job driver.Job) error {
	s.t.Helper()
	var err error
	for range 200 {
		for _, m := range s.machines {
			if stepErr := m.agent.Step(context.Background()); stepErr != nil {
				s.t.Fatal(stepErr)
			}
		}
		var pending *driver.Pending
		if err = s.fleet.Run(context.Background(), s.work, job); !errors.As(err, &pending) {
			return err
		}
		time.Sleep(10 * time.Millisecond) // lets the job in the background finish
	}
	s.t.Fatalf("the job never ended: %v", err)
	return nil
}

func TestAnOrderedJobIsRunToItsEndOnceAndTheServiceIsLeftAlone(t *testing.T) {
	s, b := yard(t)
	v1 := pinned("ok/links-1")
	if err := s.settle(driver.Split{Stable: v1}); err != nil {
		t.Fatal(err)
	}
	job := driver.Job{ID: "r-0007/production/0", Name: "migrate", Image: pinned("ok/migrate-2")}
	for range 2 {
		if err := s.run(job); err != nil {
			t.Fatal(err)
		}
	}
	if len(b.jobs) != 1 || b.jobs[0] != job.Image {
		t.Fatalf("jobs run: %v, want the migration once, however often RAS asks", b.jobs)
	}
	if b.running != v1 || b.replaced != 1 {
		t.Fatalf("running %q after %d starts, want the service untouched by the job", b.running, b.replaced)
	}
}

func TestAnAgentThatStartsAgainLooksForTheJobItWasSentAndNeverStartsIt(t *testing.T) {
	s, b := yard(t)
	job := driver.Job{ID: "r-0009/production/0", Name: "migrate", Image: pinned("ok/migrate-2")}
	m := s.machines[0]
	var pending *driver.Pending
	for range 2 { // the host joins; then it is sent the job
		if err := m.agent.Step(context.Background()); err != nil {
			t.Fatal(err)
		}
		if err := s.fleet.Run(context.Background(), s.work, job); !errors.As(err, &pending) {
			t.Fatalf("err = %v, want the job given to the host", err)
		}
	}
	m.agent.moves.Wait() // the job ran; the agent stops before it says so

	m.agent = New(m.agent.url, "a", m.dir, 0, m, slog.New(slog.NewTextHandler(io.Discard, nil)))
	m.agent.Containers = b
	if err := s.run(job); err != nil {
		t.Fatalf("err = %v, want how the job it found ended", err)
	}
	if len(b.jobs) != 1 || len(b.looked) != 1 {
		t.Fatalf("started %v and looked for %v, want the migration started once and only looked for after the restart", b.jobs, b.looked)
	}
}

func TestAJobThatFailsIsReportedWithItsLastLine(t *testing.T) {
	s, _ := yard(t)
	var rejected *driver.Rejected
	err := s.run(driver.Job{ID: "r-0008/staging/0", Name: "migrate", Image: pinned("broken/migrate-2")})
	if !errors.As(err, &rejected) || !strings.Contains(rejected.Detail, "already exists") {
		t.Fatalf("err = %v, want the job rejected with what it printed", err)
	}
}

func TestAFirstVersionThatFailsIsStoppedAndNeverComesBack(t *testing.T) {
	s, b := yard(t)
	bad := pinned("broken/links-1")
	first := driver.Split{Stable: bad}

	var rejected *driver.Rejected
	if err := s.settle(first); !errors.As(err, &rejected) || !strings.HasSuffix(rejected.Detail, `It last printed: panic: environment variable "CART_ADDR" not set`) {
		t.Fatalf("err = %v, want the first version rejected with why it crashed", err)
	}
	// The release gives up on it: nothing should run.
	if err := s.settle(driver.Split{}); err != nil {
		t.Fatal(err)
	}
	if b.running != "" || b.removed != 1 {
		t.Fatalf("running %q after %d removals, want the failed container stopped", b.running, b.removed)
	}

	// The agent restarts and remembers nothing. It must not start the version again.
	m := s.machines[0]
	fresh := New(m.agent.url, m.agent.token, m.dir, 0, m, slog.New(slog.NewTextHandler(io.Discard, nil)))
	fresh.healthOverride, fresh.Containers = m.agent.healthOverride, b
	fresh.StartTimeout = m.agent.StartTimeout
	m.agent = fresh
	if err := s.settle(driver.Split{}); err != nil {
		t.Fatal(err)
	}
	if b.running != "" || b.replaced != 1 {
		t.Fatalf("running %q after %d starts, want nothing running and the failed version started only the once", b.running, b.replaced)
	}
}

func TestAnArchiveServiceOrderedToRunNothingIsStopped(t *testing.T) {
	s := newSite(t, 1)
	v1 := s.publish("v1.tar.gz", map[string]string{"ok": ""})
	if err := s.settle(driver.Split{Stable: v1}); err != nil {
		t.Fatal(err)
	}
	if err := s.settle(driver.Split{}); err != nil {
		t.Fatal(err)
	}
	if m := s.machines[0]; m.stops != 1 || s.running()[v1] != 0 {
		t.Fatalf("stopped %d times with %v running, want the unit stopped once and nothing running", m.stops, s.running())
	}
}

func TestAServiceThatDoesNotSpeakHTTPIsHealthyWhenItTakesAConnection(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	a := New("http://ras.example.com", "token", t.TempDir(), 0, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if got := a.probe(context.Background(), "links", hosts.Run{Health: "tcp://" + listener.Addr().String()}); !got.ok {
		t.Fatal("a listening port was reported as unhealthy")
	}
	listener.Close()
	if got := a.probe(context.Background(), "links", hosts.Run{Health: "tcp://" + listener.Addr().String()}); got.ok {
		t.Fatal("a port nothing listens on was reported as healthy")
	}
}

// starting returns what a container is started with, and what the file of
// secrets written for docker held.
func starting(t *testing.T, docker Docker, service string, how hosts.Container) (args, secrets string, err error) {
	t.Helper()
	list, done, err := docker.surroundings(context.Background(), service, how)
	defer done()
	for i, arg := range list {
		if arg == "--env-file" && strings.Contains(list[i+1], ".starting") {
			raw, readErr := os.ReadFile(list[i+1])
			if readErr != nil {
				t.Fatal(readErr)
			}
			secrets, list[i+1] = string(raw), "<secrets>"
		}
	}
	return strings.Join(list, " "), secrets, err
}

func TestASecretIsMadeOnTheMachineOnceAndSharedByTheServicesOfOneOwner(t *testing.T) {
	docker := Docker{Secrets: t.TempDir()}
	app := hosts.Container{Owner: "35", Secrets: []hosts.Secret{{Name: "REDIS_TOKEN", Key: "redis-token", Generate: true}}}
	bridge := hosts.Container{Owner: "35", Secrets: []hosts.Secret{{Name: "SRH_TOKEN", Key: "redis-token", Generate: true}}}

	args, first, err := starting(t, docker, "app", app)
	if err != nil || args != "--env-file <secrets>" || !strings.HasPrefix(first, "REDIS_TOKEN=") || len(strings.TrimSpace(first)) != len("REDIS_TOKEN=")+64 {
		t.Fatalf("app is started with %q and a secret of %d characters, %v; want one made of 32 random bytes", args, len(first), err)
	}
	_, shared, err := starting(t, docker, "bridge", bridge)
	if err != nil || strings.TrimPrefix(shared, "SRH_TOKEN=") != strings.TrimPrefix(first, "REDIS_TOKEN=") {
		t.Fatalf("the bridge got a different value for the secret it shares with the app: %v", err)
	}
	// It is made once: the next version gets the same one.
	if _, again, _ := starting(t, docker, "app", app); again != first {
		t.Fatal("the secret changed between two starts")
	}
	// Another owner that uses the same name gets a secret of its own.
	other := app
	other.Owner = "36"
	if _, theirs, _ := starting(t, docker, "app", other); theirs == first {
		t.Fatal("two owners shared a secret by using the same name")
	}
	// What was written for docker to read is gone once the container has started.
	if left, _ := os.ReadDir(filepath.Join(docker.Secrets, ".starting")); len(left) != 0 {
		t.Fatalf("%d files of secrets were left behind", len(left))
	}
	kept, err := os.Stat(filepath.Join(docker.Secrets, "35", "redis-token"))
	if err != nil || kept.Mode().Perm() != 0o600 {
		t.Fatalf("the secret is kept as %v, %v; want a file only its owner reads", kept, err)
	}
}

func TestASecretAPersonMustProvideIsNeverMadeAndItsValueNeverShown(t *testing.T) {
	docker := Docker{Secrets: t.TempDir()}
	how := hosts.Container{Owner: "35", Secrets: []hosts.Secret{{Name: "PAYMENT_KEY", Key: "payment-key"}}}
	_, _, err := starting(t, docker, "shop", how)
	want := filepath.Join(docker.Secrets, "35", "payment-key")
	if err == nil || !strings.Contains(err.Error(), "shop needs the secret payment-key") || !strings.Contains(err.Error(), "put its value in "+want) {
		t.Fatalf("got %v, want the version refused and told where the secret goes", err)
	}
	if _, statErr := os.Stat(want); statErr == nil {
		t.Fatal("a secret that only a person may provide was made")
	}

	if err := os.MkdirAll(filepath.Dir(want), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(want, []byte("sk_live_not-shown-anywhere\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, secrets, err := starting(t, docker, "shop", how); err != nil || secrets != "PAYMENT_KEY=sk_live_not-shown-anywhere\n" {
		t.Fatalf("shop got %q, %v; want the value the person put there", secrets, err)
	}

	// A secret that is a part of a larger value is written into it here,
	// on the machine that keeps it.
	how.Secrets[0].Form = "https://shop:{secret}@pay.example.com"
	if _, secrets, err := starting(t, docker, "shop", how); err != nil || secrets != "PAYMENT_KEY=https://shop:sk_live_not-shown-anywhere@pay.example.com\n" {
		t.Fatalf("shop got %q, %v; want the secret inside the value it is a part of", secrets, err)
	}
	how.Secrets[0].Form = "{secret}\nADMIN=1"
	if _, _, err := starting(t, docker, "shop", how); err == nil {
		t.Fatal("a value of two lines was written, which would set a second entry of the environment")
	}
	if err := os.WriteFile(want, []byte("two\nlines\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := starting(t, docker, "shop", how); err == nil || strings.Contains(err.Error(), "lines") && strings.Contains(err.Error(), "two") {
		t.Fatalf("got %v, want a secret of several lines refused without showing it", err)
	}
	// Neither an owner nor a name can reach outside the folder secrets are kept in.
	for _, bad := range []hosts.Container{
		{Owner: "..", Secrets: how.Secrets},
		{Owner: "35", Secrets: []hosts.Secret{{Name: "X", Key: "../agent.env"}}},
		{Owner: "35", Secrets: []hosts.Secret{{Name: "--privileged", Key: "x"}}},
	} {
		if _, _, err := starting(t, docker, "shop", bad); err == nil {
			t.Errorf("%+v was taken", bad)
		}
	}
}

func TestAContainerGetsItsSettingsItsMachinesNameAndItsDataInAVolumeOfItsOwn(t *testing.T) {
	how := hosts.Container{Env: map[string]string{"REDIS_ADDR": "redis.internal:6379", "CATALOG_ADDR": "ras-host:20000"}, Machine: "ras-host", Data: "/data"}
	args, _, err := starting(t, Docker{}, "cart", how)
	want := "--env CATALOG_ADDR=ras-host:20000 --env REDIS_ADDR=redis.internal:6379 --volume ras-cart:/data --add-host ras-host:host-gateway"
	if err != nil || args != want {
		t.Fatalf("cart is started with %q, %v; want %q", args, err, want)
	}
	for _, bad := range []hosts.Container{
		{Env: map[string]string{"--privileged": "1"}},
		{Data: "data"}, {Data: "/data:/etc"}, {Data: "/da ta"},
		{EnvFile: "cart.env"},
	} {
		if _, _, err := starting(t, Docker{}, "cart", bad); err == nil {
			t.Errorf("%+v was passed to docker", bad)
		}
	}
}

func TestAHealthPageMustAlsoShowTheTextItsServiceNames(t *testing.T) {
	page := "<h1>Master Shop</h1>"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, page) }))
	defer server.Close()
	a := New("http://ras.example.com", "token", t.TempDir(), 0, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	run := hosts.Run{Health: server.URL + "/shop", Expect: "Master Shop"}
	if !a.probe(context.Background(), "shop", run).ok {
		t.Fatal("a page that shows the text was reported as unhealthy")
	}
	// The address answers, but with something that isn't this service.
	page = "<h1>It works!</h1>"
	if a.probe(context.Background(), "shop", run).ok {
		t.Fatal("a page without the text was reported as healthy")
	}
	run.Expect = ""
	if !a.probe(context.Background(), "shop", run).ok {
		t.Fatal("a service that names no text must only answer")
	}
}

func TestAChangeToHowAServiceRunsIsCarriedOutThoughItsImageIsTheSame(t *testing.T) {
	s, b := yard(t)
	image := pinned("ok/links-1")
	before := driver.Spec{Port: 80, HostPort: 20000}
	after := driver.Spec{Port: 80, HostPort: 20000, Command: []string{"serve", "--verbose"}}

	if err := s.settle(driver.Split{Stable: image, StableSpec: before}); err != nil {
		t.Fatal(err)
	}
	first := b.way
	if b.replaced != 1 || first == "" {
		t.Fatalf("started %d times, the way %q; want once, in a way that has a name", b.replaced, first)
	}
	// The next version is the same image with another command.
	if err := s.settle(driver.Split{Stable: image, StableSpec: before, Candidate: image, CandidateSpec: after, Weight: 100}); err != nil {
		t.Fatal(err)
	}
	if b.replaced != 2 || b.way == first {
		t.Fatalf("started %d times, the way %q; want the container replaced to run the new way", b.replaced, b.way)
	}
	// Going back is the same image the old way.
	if err := s.settle(driver.Split{Stable: image, StableSpec: before}); err != nil {
		t.Fatal(err)
	}
	if b.replaced != 3 || b.way != first {
		t.Fatalf("started %d times, the way %q; want it put back the way it ran before", b.replaced, b.way)
	}
	// Asked for what already runs, the host leaves it alone.
	if err := s.settle(driver.Split{Stable: image, StableSpec: before}); err != nil || b.replaced != 3 {
		t.Fatalf("started %d times, %v; want a container that already runs as ordered left alone", b.replaced, err)
	}
}

func TestAServiceWithNoPortIsHealthyWhileItsContainerStaysUp(t *testing.T) {
	_, b := yard(t)
	a := New("http://ras.example.com", "token", t.TempDir(), 0, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	a.Containers = b
	worker := hosts.Run{Container: &hosts.Container{Network: "ras-5"}}

	b.running = "ok/worker"
	if !a.probe(context.Background(), "worker", worker).ok {
		t.Fatal("a worker whose container stays up was reported as unhealthy")
	}
	// Docker restarted it once: that look fails, and the next, with no
	// restart since, doesn't.
	b.restarts = 1
	if a.probe(context.Background(), "worker", worker).ok {
		t.Fatal("a worker that had just restarted was reported as healthy")
	}
	if !a.probe(context.Background(), "worker", worker).ok {
		t.Fatal("a worker that restarted once is still reported as unhealthy, long after")
	}
	// Docker keeps restarting it: it runs for moments, and isn't up.
	b.running = "crashing/worker"
	if a.probe(context.Background(), "worker", worker).ok {
		t.Fatal("a worker that keeps restarting was reported as healthy")
	}
}

func TestAContainerAnswersToItsOwnNameAndToTheNameItsNeighboursUse(t *testing.T) {
	args, err := known("vote-db", hosts.Container{Network: "ras-7", Aliases: []string{"db"}})
	if got := strings.Join(args, " "); err != nil || got != "--network-alias vote-db --network-alias db" {
		t.Fatalf("named %q, %v", got, err)
	}
	if args, _ := known("vote-db", hosts.Container{Aliases: []string{"db"}}); len(args) != 0 {
		t.Fatalf("a container on no network was named %v", args)
	}
	if _, err := known("vote-db", hosts.Container{Network: "ras-7", Aliases: []string{"--privileged"}}); err == nil {
		t.Fatal("a name that could be read as an option was passed to docker")
	}
}

func TestALoadTestAsksOnTheClockAndMeasuresTheAnswers(t *testing.T) {
	var asked atomic.Int64
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// One answer in five fails.
		if asked.Add(1)%5 == 0 {
			http.Error(w, "busy", http.StatusServiceUnavailable)
			return
		}
		_, _ = io.WriteString(w, "ok")
	}))
	defer service.Close()
	a := New("http://ras.invalid", "token", t.TempDir(), 0, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))

	m := a.try(context.Background(), hosts.TrialOrder{URL: service.URL + "/healthz", Rate: 100, Seconds: 1})
	if m.Requests < 80 || m.Requests > 100 || m.ErrorRate < 15 || m.ErrorRate > 25 {
		t.Fatalf("measured %+v, want about a hundred requests with a fifth of them failed", m)
	}
	if m.P50 <= 0 || m.P95 < m.P50 || m.P99 < m.P95 {
		t.Fatalf("measured %+v, want percentiles in order", m)
	}

	// A service that isn't there fails every request, and the test still ends.
	service.Close()
	if gone := a.try(context.Background(), hosts.TrialOrder{URL: service.URL, Rate: 20, Seconds: 1}); gone.ErrorRate != 100 || gone.Requests == 0 {
		t.Fatalf("measured %+v against nothing, want every request failed", gone)
	}
}

func TestTheRoutesLeadToTheServiceThatIsTheWayIn(t *testing.T) {
	a := New("https://ras.example.com", "token", t.TempDir(), 0, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	a.Routes = filepath.Join(t.TempDir(), "ras-router", "routes.json")
	public := &hosts.Container{Publish: []string{"20006:8080"}, Public: true}
	orders := hosts.Orders{Edge: []string{"100.80.1.5/32"}, Services: map[string]hosts.Order{
		"frontend": {Version: "v1", Run: hosts.Run{Container: public}},
		"admin":    {Version: "v1", Run: hosts.Run{Container: &hosts.Container{Publish: []string{"20007:80"}, Internal: true, Host: "admin.staging.example.com"}}},
		"cart":     {Version: "v1", Run: hosts.Run{Container: &hosts.Container{Publish: []string{"20002:7070"}}}},
		"gone":     {Version: "", Run: hosts.Run{Container: &hosts.Container{Publish: []string{"20009:80"}, Public: true}}},
	}}
	if err := a.route(orders); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(a.Routes)
	info, _ := os.Stat(a.Routes)
	folder, _ := os.Stat(filepath.Dir(a.Routes))
	if string(raw) != `{"edge":["100.80.1.5/32"],"routes":[{"host":"admin.staging.example.com","port":20007,"internal":true},{"host":"","port":20006}]}` || info.Mode().Perm() != 0o644 || folder.Mode().Perm()&0o005 != 0o005 {
		t.Fatalf("routes %s (mode %o, folder %o), want only the running public service, which the router's user can reach and read", raw, info.Mode().Perm(), folder.Mode().Perm())
	}
	public.Public = false
	delete(orders.Services, "admin")
	if err := a.route(orders); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(a.Routes); string(raw) != `{"edge":["100.80.1.5/32"],"routes":[]}` {
		t.Fatalf("routes %s, want none once no service is the way in", raw)
	}
}

// bridged is a box whose containers reach the machine at a gateway, as
// Docker's do, once it can be found.
type bridged struct {
	*box
	gateway string
}

func (b bridged) Gateway(context.Context) (string, error) {
	if b.gateway == "" {
		return "", errors.New("no bridge network")
	}
	return b.gateway, nil
}

func TestTheRoutesSayWhereContainersReachTheMachineOnceItIsFound(t *testing.T) {
	a := New("https://ras.example.com", "token", t.TempDir(), 0, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	a.Routes = filepath.Join(t.TempDir(), "routes.json")
	orders := hosts.Orders{Services: map[string]hosts.Order{}}
	ctx := context.Background()

	a.Containers = bridged{box: &box{}}
	a.findGateway(ctx)
	if err := a.route(orders); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(a.Routes); string(raw) != `{"edge":[],"routes":[]}` {
		t.Fatalf("routes %s, want no gateway while it can't be found: relays on loopback alone", raw)
	}
	a.Containers = bridged{box: &box{}, gateway: "172.17.0.1"}
	a.findGateway(ctx)
	if err := a.route(orders); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(a.Routes); string(raw) != `{"edge":[],"routes":[],"gateway":"172.17.0.1"}` {
		t.Fatalf("routes %s, want the gateway, once found, for the relays to listen on too", raw)
	}
}

func TestAPublicServiceIsHealthyOnlyWhenTheRouterReachesIt(t *testing.T) {
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "ok") }))
	defer service.Close()
	routed, asked := true, ""
	router := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = r.Host
		if !routed {
			w.Header().Set(hosts.RouterAnswer, "no route")
			http.NotFound(w, nil)
		}
	}))
	defer router.Close()
	a := New("https://ras.example.com", "token", t.TempDir(), 0, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	a.Routes, a.wayIn = "routes.json", strings.TrimPrefix(router.URL, "http://")
	run := hosts.Run{Health: service.URL + "/health", Container: &hosts.Container{Publish: []string{"20006:8080"}, Public: true, Host: "shop.staging.example.com"}}
	if !a.probe(context.Background(), "frontend", run).ok || asked != "shop.staging.example.com" {
		t.Fatalf("a public service the router reaches failed its probe, or was asked as %q, not by its name", asked)
	}
	routed = false
	if p := a.probe(context.Background(), "frontend", run); p.ok || p.unreached != "the router has no route for it" {
		t.Fatalf("got %+v, want a public service the router has no route for to fail, saying so", p)
	}
	a.StartTimeout = 0
	if err := a.answers(context.Background(), "frontend", run); err == nil || !strings.Contains(err.Error(), "not through this machine's router on port 80 (the router has no route for it)") {
		t.Fatalf("a release would say %v, want why people can't reach it", err)
	}
	run.Container.Public = false
	if !a.probe(context.Background(), "frontend", run).ok {
		t.Fatal("a service that isn't the way in was asked through the router")
	}
}

// pair is a pretend Docker that can run a version beside another: what it
// was asked, in order, and which slot runs now.
type pair struct {
	box
	slot    int
	slotted bool
	next    string // the image started beside, until settled
	steps   []string
}

func (p *pair) Slot(context.Context, string) (int, bool, error) { return p.slot, p.slotted, nil }

func (p *pair) StartBeside(_ context.Context, _, image, _ string, slot int, _ hosts.Container) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.next = image
	p.steps = append(p.steps, fmt.Sprintf("start %s in slot %d", image, slot))
	return nil
}

func (p *pair) Settle(_ context.Context, _ string, keep bool) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if keep {
		p.running, p.slot, p.slotted = p.next, 1-p.slot, true
		if len(p.steps) == 1 { // the first: from no slot to slot 0
			p.slot = 0
		}
		p.steps = append(p.steps, "stop the old one")
	} else {
		p.steps = append(p.steps, "remove "+p.next)
	}
	p.next = ""
	return nil
}

func TestASwitchStartsBesideMovesTheRouterAndOnlyThenStopsTheOldOne(t *testing.T) {
	p := &pair{box: box{running: "ok-v1"}}
	health := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		p.mu.Lock()
		defer p.mu.Unlock()
		if now := cmp.Or(p.next, p.running); !strings.HasPrefix(now, "ok") {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer health.Close()
	router := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer router.Close()
	a := New("https://ras.example.com", "token", t.TempDir(), 0, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	a.Containers, a.Routes, a.wayIn, a.healthOverride, a.StartTimeout = p, filepath.Join(t.TempDir(), "routes.json"), strings.TrimPrefix(router.URL, "http://"), health.URL, time.Second
	how := hosts.Container{Publish: []string{"20006:8080"}, Public: true}
	order := func(image string) hosts.Order {
		return hosts.Order{Version: image, Run: hosts.Run{Container: &how, Health: "http://127.0.0.1:20006/"}}
	}
	a.mu.Lock()
	_ = a.route(hosts.Orders{Services: map[string]hosts.Order{"frontend": order("ok-v1")}})
	a.mu.Unlock()

	if err := a.switchBeside(context.Background(), p, "frontend", 0, order("ok-v2"), how); err != nil {
		t.Fatal(err)
	}
	routes, _ := os.ReadFile(a.Routes)
	if strings.Join(p.steps, "; ") != "start ok-v2 in slot 0; stop the old one" || !strings.Contains(string(routes), `"relays":[{"listen":20006,"to":30012}]`) || !strings.Contains(string(routes), `"port":30012`) {
		t.Fatalf("steps %v, routes %s: want the new one beside in slot 0, the router moved to it, then the old one stopped", p.steps, routes)
	}

	p.steps = nil
	if err := a.switchBeside(context.Background(), p, "frontend", 1, order("broken-v3"), how); err == nil {
		t.Fatal("a version that doesn't answer was switched to")
	}
	if strings.Join(p.steps, "; ") != "start broken-v3 in slot 1; remove broken-v3" || p.running != "ok-v2" {
		t.Fatalf("steps %v, running %s: want the broken one removed and the one before never stopped", p.steps, p.running)
	}
	if now, _ := os.ReadFile(a.Routes); string(now) != string(routes) || a.slots["frontend"] != 0 {
		t.Fatalf("routes %s, slot %d: want the router left on the version that works", now, a.slots["frontend"])
	}
}

func TestAContainerFromBeforeSlotsMovesIntoOneWhenTheAgentStarts(t *testing.T) {
	v1 := "ok.example/catalog@sha256:" + strings.Repeat("1", 64)
	p := &pair{box: box{running: v1}}
	health := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer health.Close()
	router := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer router.Close()
	a := New("https://ras.example.com", "token", t.TempDir(), 0, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	a.Containers, a.Routes, a.wayIn, a.healthOverride, a.StartTimeout = p, filepath.Join(t.TempDir(), "routes.json"), strings.TrimPrefix(router.URL, "http://"), health.URL, time.Second
	how := hosts.Container{Publish: []string{"20008:3550"}}
	order := hosts.Order{Version: v1, Run: hosts.Run{Container: &how, Health: "http://127.0.0.1:20008/"}}
	switched, err := a.switchImage(context.Background(), "catalog", order)
	if err != nil || switched || strings.Join(p.steps, "; ") != "start "+v1+" in slot 0; stop the old one" || a.slots["catalog"] != 0 {
		t.Fatalf("switched %v, %v, steps %v: want the running version moved into slot 0, reported as no switch", switched, err, p.steps)
	}
}

func TestAServicesRealRequestsCountWithItsProbes(t *testing.T) {
	var told hosts.Report
	ras := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&told)
		_, _ = io.WriteString(w, `{"services":{}}`)
	}))
	defer ras.Close()
	a := New(ras.URL, "token", t.TempDir(), 0, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	a.Traffic = filepath.Join(t.TempDir(), "traffic.json")
	if err := os.WriteFile(a.Traffic, []byte(`{"30012":{"requests":200,"failures":3,"p95":41.5},"30013":{"requests":9,"failures":9,"p95":1}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	a.services["frontend"] = &service{version: "v1", probes: []probe{{ok: true, ms: 2}, {ok: false}}}
	a.ports = map[string]int{"frontend": 30012}
	if _, err := a.sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := told.Services["frontend"]; got.Probes != 202 || got.Failures != 4 || got.P95 != 41.5 {
		t.Fatalf("reported %+v, want 2 probes and the 200 requests sent to its version's port, with their failures and p95", got)
	}
}
