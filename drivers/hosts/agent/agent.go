// Package agent is the program that runs on each host of a hosts target.
//
// It calls RAS once a second, says what this host runs and how healthy it
// is, and is told what it should run. When that changes it fetches the
// release, checks it against its SHA-256, switches a symlink and restarts
// the service. A service that ships as an image is pulled by its digest and
// run as a container instead. It only ever calls out: RAS never connects to
// a host.
package agent

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Jenish-1235/ras/drivers/hosts"
)

const (
	every        = time.Second
	keepProbes   = 60
	maxArtifact  = 2 << 30
	maxExtracted = 8 << 30
	// maxDetail bounds what a failed job contributes to a release's sentence.
	maxDetail = 400
)

// Runner makes a service run the release that `current` now points to.
// ctx lives as long as the agent, so a runner that starts a process may tie
// the process to it.
type Runner interface {
	Restart(ctx context.Context, service string, run hosts.Run, current string) error
	// Stop makes the service run nothing. Stopping what isn't running is fine.
	Stop(ctx context.Context, service string, run hosts.Run) error
}

// Elsewhere is implemented by a Containers whose services are not reached
// on this machine's own address, such as a cluster: it says where a
// service is asked instead.
type Elsewhere interface {
	Reach(ctx context.Context, service, address string) string
}

// Beside is a Containers that can start a new version beside the one that
// runs, so a switch drops no request: Docker. A cluster doesn't need it; it
// swaps pods one for one.
type Beside interface {
	// Slot returns the slot (0 or 1) the service's container runs in, and
	// whether it runs in one: a container from before there were slots doesn't.
	Slot(ctx context.Context, service string) (slot int, slotted bool, err error)
	// StartBeside starts image beside what runs, in slot, reached only on
	// the slot's loopback port (hosts.SlotPort).
	StartBeside(ctx context.Context, service, image, revision string, slot int, how hosts.Container) error
	// Settle makes what StartBeside started the service's container,
	// stopping the one before it; with keep false it removes it instead.
	Settle(ctx context.Context, service string, keep bool) error
}

// Containers runs the services that ship as images. Docker is the real one.
type Containers interface {
	// Running returns the version a service's container was started from, or
	// "" when it has no container or the container isn't running.
	Running(ctx context.Context, service string) (version, revision string, err error)
	// Up reports whether the container runs and has stayed up since it started.
	Up(ctx context.Context, service string) (up bool, restarts int, err error)
	// Pull fetches an image pinned by its digest.
	Pull(ctx context.Context, image string) error
	// Replace stops the service's container, if it has one, and starts one
	// from image.
	Replace(ctx context.Context, service, image, revision string, how hosts.Container) error
	// Finish runs the service's job of that name from image to its end, with
	// the service's settings, and fails when the job does. Told again, the
	// run was ordered before and may have started: it is looked for and
	// waited for, never started, and fails when it can't be found.
	Finish(ctx context.Context, id, service, job, image string, how hosts.Container, again bool) error
	// Remove stops and removes the service's container. Having none is fine.
	Remove(ctx context.Context, service string) error
}

type probe struct {
	ok        bool
	ms        float64
	unreached string // why a public service that answers on its own port wasn't reached through the router
}

type service struct {
	version  string // what runs and answers its health check
	revision string // the way it runs it: the order's Revision
	rejected string // what was tried last and didn't work
	tried    string // the way it was tried
	detail   string
	moving   bool
	stopped  bool // ordered to run nothing, and made to
	run      hosts.Run
	probes   []probe
}

// Agent keeps one host in step with RAS. It is safe for concurrent use.
// Bridge is a Containers whose containers reach the machine at an address
// of their own: Docker, through host-gateway. A service's platform port is
// listened on there and on loopback, and nowhere else.
type Bridge interface {
	Gateway(ctx context.Context) (string, error)
}

type Agent struct {
	url, token, dir string
	port            int
	runner          Runner
	log             *slog.Logger
	client          *http.Client
	// StartTimeout is how long a restarted service has to answer its health check.
	StartTimeout time.Duration
	// Containers runs services that ship as images. Without it the agent
	// refuses them.
	Containers Containers
	// Routes, when set, is the file the machine's router takes its routes
	// from: the agent writes there which hostname leads to which port.
	Routes string
	routed []byte         // the routes as last written
	orders hosts.Orders   // the orders the routes were last written from
	ports  map[string]int // by service reached by name: the port the router sends its requests to
	// Traffic, when set, is the file where the router says what the
	// requests it routed did over the last minute; each service's are
	// added to its probes.
	Traffic string
	slots   map[string]int // by service: the slot its container runs in, when it runs in one
	gateway string         // where containers reach this machine, once found
	lost    bool           // that the gateway couldn't be found has been logged

	healthOverride string // tests point each pretend host at its own health server
	wayIn          string // where the router answers on this machine; tests point it elsewhere

	mu       sync.Mutex
	restarts map[string]int // how often each service had restarted at its last probe
	services map[string]*service
	jobs     map[string]hosts.JobStatus // by job ID: the jobs this host was ordered to run
	moves    sync.WaitGroup
}

// New returns an agent that syncs with the RAS at url as the host token
// identifies, and keeps releases under dir.
func New(url, token, dir string, port int, runner Runner, log *slog.Logger) *Agent {
	return &Agent{
		url: strings.TrimSuffix(url, "/"), token: token, dir: dir, port: port, runner: runner, log: log,
		client: &http.Client{Timeout: 10 * time.Minute}, StartTimeout: 30 * time.Second,
		services: map[string]*service{}, jobs: map[string]hosts.JobStatus{}, restarts: map[string]int{},
		wayIn: "127.0.0.1:80", slots: map[string]int{},
	}
}

// Run syncs once a second until ctx ends, then waits for any switch under way.
func (a *Agent) Run(ctx context.Context) error {
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	defer a.moves.Wait()
	for {
		if err := a.Step(ctx); err != nil && ctx.Err() == nil {
			a.log.Warn("sync with RAS failed; trying again", "err", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

// Step does one round: report, take orders, start any switch they call for,
// and probe what runs.
func (a *Agent) Step(ctx context.Context) error {
	orders, err := a.sync(ctx)
	if err != nil {
		return err
	}
	a.findGateway(ctx)
	a.mu.Lock()
	for name, order := range orders.Services {
		a.follow(ctx, name, order)
	}
	a.takeJobs(ctx, orders.Jobs)
	routes := a.route(orders)
	running := map[string]hosts.Run{}
	for name, s := range a.services {
		if s.version != "" && !s.moving {
			running[name] = s.run
		}
	}
	a.mu.Unlock()
	if err := routes; err != nil {
		a.log.Warn("the router's routes couldn't be written", "err", err)
	}

	for name, run := range running {
		result := a.probe(ctx, name, run)
		a.mu.Lock()
		s := a.services[name]
		s.probes = append(s.probes, result)
		if len(s.probes) > keepProbes {
			s.probes = s.probes[len(s.probes)-keepProbes:]
		}
		a.mu.Unlock()
	}
	return nil
}

// route writes the router's routes: a public or internal container ordered to run is
// reached on the port the platform gave it. Written only when they change,
// and whole, so the router never reads half a file. The caller holds mu.
func (a *Agent) route(orders hosts.Orders) error {
	if a.Routes == "" {
		return nil
	}
	a.orders, a.ports = orders, map[string]int{}
	routes := hosts.Routes{Edge: append([]string{}, orders.Edge...), Routes: []hosts.Route{}, Gateway: a.gateway}
	for _, name := range slices.Sorted(maps.Keys(orders.Services)) {
		order := orders.Services[name]
		how := order.Run.Container
		if order.Version == "" || how == nil || len(how.Publish) == 0 {
			continue
		}
		platform, _, err := platformPort(*how)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		// A service in a slot is reached through the router on its
		// platform port too; one from before slots publishes that port itself.
		port := platform
		if slot, ok := a.slots[name]; ok {
			port = hosts.SlotPort(platform, slot)
			routes.Relays = append(routes.Relays, hosts.Relay{Listen: platform, To: port})
		}
		if how.Public || how.Internal {
			routes.Routes = append(routes.Routes, hosts.Route{Host: how.Host, Port: port, Internal: how.Internal})
			a.ports[name] = port
		}
	}
	raw, err := json.Marshal(routes)
	if err != nil || bytes.Equal(raw, a.routed) {
		return err
	}
	next := a.Routes + ".next"
	if err := os.MkdirAll(filepath.Dir(a.Routes), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(next, raw, 0o644); err != nil {
		return err
	}
	if err := os.Rename(next, a.Routes); err != nil {
		return err
	}
	a.routed = raw
	return nil
}

// findGateway asks once where containers reach this machine, until it is
// found. Until then relays listen on loopback only: other repositories'
// containers can't reach a service yet, but nothing outside can either.
func (a *Agent) findGateway(ctx context.Context) {
	bridge, bridged := a.Containers.(Bridge)
	a.mu.Lock()
	found := a.gateway != ""
	a.mu.Unlock()
	if found || !bridged || a.Routes == "" {
		return
	}
	gateway, err := bridge.Gateway(ctx)
	a.mu.Lock()
	defer a.mu.Unlock()
	if err != nil {
		if !a.lost {
			a.log.Warn("where containers reach this machine can't be found, so services' ports answer on loopback only until it is", "err", err)
		}
		a.lost = true
		return
	}
	a.gateway = gateway
}

// follow starts whatever one service's order calls for: a switch to another
// version, a stop, or nothing. The caller holds mu.
func (a *Agent) follow(ctx context.Context, name string, order hosts.Order) {
	s := a.services[name]
	if s == nil {
		s = &service{}
		a.services[name] = s
	}
	s.run = order.Run
	switch {
	case s.moving:
	case order.Version == "":
		// Nothing should run: a first version that failed. A leftover from
		// it, or from before this agent started, is stopped once.
		if !s.stopped {
			s.moving = true
			a.moves.Go(func() { a.halt(ctx, name, order) })
		}
	// The same version run another way is something new to switch to.
	case order.Version == s.version && order.Revision == s.revision, order.Version == s.rejected && order.Revision == s.tried:
	default:
		s.moving, s.stopped = true, false
		a.moves.Go(func() { a.move(ctx, name, order) })
	}
}

// takeJobs starts every job that is new to this host, and forgets the ones
// RAS no longer orders: those are the ones whose result it has heard. The
// caller holds mu.
func (a *Agent) takeJobs(ctx context.Context, ordered map[string]hosts.JobOrder) {
	for id, order := range ordered {
		if _, known := a.jobs[id]; !known {
			a.jobs[id] = hosts.JobStatus{State: hosts.Running}
			a.moves.Go(func() { a.finish(ctx, id, order) })
		}
	}
	for id, status := range a.jobs {
		if _, still := ordered[id]; !still && status.State != hosts.Running {
			delete(a.jobs, id)
		}
	}
}

// move switches one service to the ordered version and records how it went.
func (a *Agent) move(ctx context.Context, name string, order hosts.Order) {
	switched, err := a.switchTo(ctx, name, order)

	a.mu.Lock()
	defer a.mu.Unlock()
	s := a.services[name]
	s.moving = false
	if err == nil {
		s.version, s.revision, s.rejected, s.tried, s.detail, s.probes = order.Version, order.Revision, "", "", "", nil
		a.log.Info("switched", "service", name, "version", order.Version)
		return
	}
	s.rejected, s.tried, s.detail = order.Version, order.Revision, err.Error()
	if switched {
		s.version, s.revision, s.probes = "", "", nil // the old version was stopped and the new one doesn't answer
	}
	a.log.Error("switch failed", "service", name, "version", order.Version, "err", err)
}

// finish runs one job to its end and keeps how it ended, to report it.
func (a *Agent) finish(ctx context.Context, id string, order hosts.JobOrder) {
	status := hosts.JobStatus{State: hosts.Done}
	if order.Trial != nil && order.Again {
		// What a load test measured lived in the agent that ran it.
		status = hosts.JobStatus{State: hosts.Failed, Detail: "the agent started again during the load test, and what it measured is gone"}
	} else if order.Trial != nil {
		order.Trial.URL = a.reach(ctx, order.Service, order.Trial.URL)
		measure := a.try(ctx, *order.Trial)
		status.Measure = &measure
		a.log.Info("load test finished", "service", order.Service, "requests", measure.Requests, "p95", measure.P95, "errors", measure.ErrorRate)
	} else if err := a.runJob(ctx, id, order); err != nil {
		status = hosts.JobStatus{State: hosts.Failed, Detail: cause(err.Error())}
		a.log.Error("job failed", "service", order.Service, "job", order.Name, "err", err)
	} else {
		a.log.Info("job finished", "service", order.Service, "job", order.Name)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.jobs[id] = status
}

// runJob pulls a job's image and runs it to its end.
func (a *Agent) runJob(ctx context.Context, id string, order hosts.JobOrder) error {
	switch {
	case a.Containers == nil:
		return errors.New("this agent has no way to run containers")
	case !hosts.IsImage(order.Image):
		return fmt.Errorf("the %s job's image must be pinned by digest", order.Name)
	}
	if err := a.Containers.Pull(ctx, order.Image); err != nil {
		return fmt.Errorf("pull the %s job's image: %w", order.Name, err)
	}
	return a.Containers.Finish(ctx, id, order.Service, order.Name, order.Image, order.Container, order.Again)
}

// halt makes one service run nothing. It is tried again on the next round
// if it fails.
func (a *Agent) halt(ctx context.Context, name string, order hosts.Order) {
	var err error
	switch {
	case order.Container != nil && a.Containers == nil:
		err = errors.New("this agent has no way to run containers")
	case order.Container != nil:
		err = a.Containers.Remove(ctx, name)
	default:
		err = a.runner.Stop(ctx, name, order.Run)
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	s := a.services[name]
	s.moving = false
	if err != nil {
		a.log.Error("stop failed", "service", name, "err", err)
		return
	}
	s.version, s.probes, s.stopped = "", nil, true
	a.log.Info("stopped", "service", name)
}

// switchTo fetches, switches and restarts. switched reports whether the
// service was already pointed at the new release when it failed.
func (a *Agent) switchTo(ctx context.Context, name string, order hosts.Order) (switched bool, err error) {
	if order.Container != nil || hosts.IsImage(order.Version) {
		return a.switchImage(ctx, name, order)
	}
	release, err := a.fetch(ctx, name, order.Version)
	if err != nil {
		return false, err
	}
	current := filepath.Join(a.dir, name, "current")
	// After the agent itself restarts it remembers nothing, but the service
	// is usually still running the ordered release. Restarting it would be an
	// outage nobody asked for.
	if target, err := os.Readlink(current); err == nil && target == release && a.probe(ctx, name, order.Run).ok {
		return false, nil
	}
	staged := current + ".new"
	// A leftover from a switch that died halfway; Symlink needs the name free.
	_ = os.Remove(staged)
	if err := os.Symlink(release, staged); err != nil {
		return false, fmt.Errorf("stage the release: %w", err)
	}
	if err := os.Rename(staged, current); err != nil {
		return false, fmt.Errorf("switch to the release: %w", err)
	}
	if err := a.runner.Restart(ctx, name, order.Run, current); err != nil {
		return true, fmt.Errorf("restart: %w", err)
	}
	return true, a.answers(ctx, name, order.Run)
}

// switchImage pulls an image and replaces the service's container with one
// started from it. switched reports whether the old container was already
// stopped when it failed.
func (a *Agent) switchImage(ctx context.Context, name string, order hosts.Order) (switched bool, err error) {
	switch {
	case order.Container == nil:
		return false, fmt.Errorf("the version is an image, and RAS's settings don't say how %s runs as a container", name)
	case !hosts.IsImage(order.Version):
		return false, fmt.Errorf("%s runs as a container, so its version must be an image pinned by digest, like registry.example.com/%s@sha256:<hex>", name, name)
	case a.Containers == nil:
		return false, errors.New("this agent has no way to run containers")
	}
	// After the agent itself restarts it remembers nothing, but the container
	// is usually still running the ordered image. Replacing it would be an
	// outage nobody asked for.
	beside, _ := a.Containers.(Beside)
	if version, way, err := a.Containers.Running(ctx, name); err == nil && version == order.Version && way == order.Revision && a.probe(ctx, name, order.Run).ok {
		if beside != nil && !a.slotOf(ctx, beside, name) {
			a.intoSlot(ctx, beside, name, order)
		}
		return false, nil
	}
	if err := a.Containers.Pull(ctx, order.Version); err != nil {
		return false, fmt.Errorf("pull the image: %w", err)
	}
	how := *order.Container
	if at, err := url.Parse(order.Health); err == nil && strings.HasPrefix(at.Scheme, "http") {
		how.Probe = at.Path
	}
	if next, ok := a.besideSlot(ctx, beside, name, how); ok {
		return true, a.switchBeside(ctx, beside, name, next, order, how)
	}
	// Stopped before the new one starts: a gap. A service that kept a
	// slot and now can't, such as one that gained data, gives its platform
	// port back to the container first.
	a.unslot(ctx, name)
	if err := a.Containers.Replace(ctx, name, order.Version, order.Revision, how); err != nil {
		return true, fmt.Errorf("start the container: %w", err)
	}
	return true, a.answers(ctx, name, order.Run)
}

// settle is how long the agent waits after writing routes for the router
// to take them: it reads them every second.
const settle = 2 * time.Second

// besideSlot returns the slot a switch can start the new version in, while
// the old one goes on: only with a router to move traffic, for a service
// that keeps no data (two containers can't share it) and has a port with
// slots of its own.
func (a *Agent) besideSlot(ctx context.Context, beside Beside, name string, how hosts.Container) (int, bool) {
	if beside == nil || a.Routes == "" || how.Data != "" {
		return 0, false
	}
	platform, _, err := platformPort(how)
	if err != nil || hosts.SlotPort(platform, 1) == 0 {
		return 0, false
	}
	now, slotted, err := beside.Slot(ctx, name)
	switch {
	case err != nil:
		return 0, false
	case slotted:
		return 1 - now, true
	}
	return 0, true
}

// switchBeside starts the new version in slot next beside the old one,
// asks its health on the slot's own port, moves the router to it, asks
// again the way people reach it, and only then stops the old one. Until
// that last step going back costs nothing: the routes move back and the
// new one is removed.
func (a *Agent) switchBeside(ctx context.Context, beside Beside, name string, next int, order hosts.Order, how hosts.Container) error {
	if err := beside.StartBeside(ctx, name, order.Version, order.Revision, next, how); err != nil {
		return fmt.Errorf("start the container: %w", err)
	}
	platform, _, _ := platformPort(how)
	alone := order.Run
	alone.Health = strings.Replace(alone.Health, fmt.Sprintf(":%d", platform), fmt.Sprintf(":%d", hosts.SlotPort(platform, next)), 1)
	besideHow := how
	besideHow.Public, besideHow.Internal = false, false // not reached through the router yet
	alone.Container = &besideHow
	if err := a.answers(ctx, name+".next", alone); err != nil {
		a.discard(ctx, beside, name)
		return err
	}
	a.mu.Lock()
	before, had := a.slots[name]
	a.slots[name] = next
	err := a.route(a.orders)
	a.mu.Unlock()
	if err == nil {
		err = sleep(ctx, settle)
	}
	if err == nil {
		err = a.answers(ctx, name, order.Run)
	}
	if err != nil {
		a.mu.Lock()
		if had {
			a.slots[name] = before
		} else {
			delete(a.slots, name)
		}
		_ = a.route(a.orders) // logged on the next sync if it fails again
		a.mu.Unlock()
		_ = sleep(ctx, settle)
		a.discard(ctx, beside, name)
		return err
	}
	if err := beside.Settle(ctx, name, true); err != nil {
		return fmt.Errorf("the new version runs and takes the traffic, but the one before couldn't be stopped: %w", err)
	}
	return nil
}

// slotOf learns the slot of a container that runs, after the agent
// started, and reports whether it runs in one.
func (a *Agent) slotOf(ctx context.Context, beside Beside, name string) bool {
	slot, slotted, err := beside.Slot(ctx, name)
	if err == nil && slotted {
		a.mu.Lock()
		a.slots[name] = slot
		a.mu.Unlock()
	}
	return err == nil && slotted
}

// intoSlot moves a container from before there were slots into one, when
// the agent starts: the same version, switched beside itself. Moving it
// hands its platform port from the container to the router, which drops
// requests for a moment once; done here, that moment falls outside any
// release, so it can't fail one. When it can't be moved, it runs as it was.
func (a *Agent) intoSlot(ctx context.Context, beside Beside, name string, order hosts.Order) {
	how := *order.Container
	if at, err := url.Parse(order.Health); err == nil && strings.HasPrefix(at.Scheme, "http") {
		how.Probe = at.Path
	}
	next, ok := a.besideSlot(ctx, beside, name, how)
	if !ok {
		return
	}
	if err := a.switchBeside(ctx, beside, name, next, order, how); err != nil {
		a.log.Warn("couldn't move into a slot; it runs as it was, and moves at its next release", "service", name, "err", err)
		return
	}
	a.log.Info("moved into a slot", "service", name, "slot", next)
}

// unslot forgets a service's slot and gives its platform port back.
func (a *Agent) unslot(ctx context.Context, name string) {
	a.mu.Lock()
	_, had := a.slots[name]
	delete(a.slots, name)
	if had {
		_ = a.route(a.orders) // logged on the next sync if it fails again
	}
	a.mu.Unlock()
	if had {
		_ = sleep(ctx, settle)
	}
}

func (a *Agent) discard(ctx context.Context, beside Beside, name string) {
	if err := beside.Settle(ctx, name, false); err != nil {
		a.log.Warn("the new version couldn't be removed; the next switch removes it", "service", name, "err", err)
	}
}

func sleep(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

// hidden returns what a program printed with each value it was given in
// secret replaced by the secret's name. A program that fails to connect
// often prints the address it was given, password and all, and what it
// printed is reported. A value too short to be told from ordinary text is
// left alone: no secret RAS makes is that short.
func hidden(output string, secrets map[string]string) string {
	for key, value := range secrets {
		if len(value) >= minHidden {
			output = strings.ReplaceAll(output, value, "[secret "+key+"]")
		}
	}
	return output
}

// minHidden is the shortest secret value hidden is sure to find.
const minHidden = 6

// exited is the line a program's runner adds when it ends, which says
// nothing of why.
var exited = regexp.MustCompile(`^exit status [0-9]+$`)

// failing is how a line of output says something went wrong.
var failing = regexp.MustCompile(`(?i)\b(error|exception|fail(ed|ure|s)?|refused|denied|not set|not found)\b`)

// cause returns the line of what a program printed that says why it
// stopped. Go says it first, in its panic; most others say it last, under
// their progress, often above a stack of where it happened. A frame of
// that stack is never the cause: it is indented, or names a goroutine or
// how the program exited.
func cause(output string) string {
	var lines []string
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimRight(line, " \r\t")
		if line == "" || line != strings.TrimLeft(line, " \t") || strings.HasPrefix(line, "goroutine ") || exited.MatchString(line) {
			continue
		}
		lines = append(lines, line)
	}
	if len(lines) == 0 {
		return ""
	}
	said := lines[len(lines)-1]
	if i := slices.IndexFunc(lines, func(l string) bool { return strings.HasPrefix(l, "panic: ") || strings.HasPrefix(l, "fatal error: ") }); i >= 0 {
		said = lines[i]
	} else {
		for _, line := range slices.Backward(lines) {
			if failing.MatchString(line) {
				said = line
				break
			}
		}
	}
	if len(said) > maxDetail {
		said = said[:maxDetail] + "…"
	}
	return said
}

// answers waits for a service that was just started to pass its health check.
func (a *Agent) answers(ctx context.Context, name string, run hosts.Run) error {
	deadline := time.Now().Add(a.StartTimeout)
	for {
		last := a.probe(ctx, name, run)
		if last.ok {
			return nil
		}
		if time.Now().After(deadline) {
			if last.unreached != "" {
				// The service is well; what it printed says nothing about why people can't reach it.
				return fmt.Errorf("it answers on its own port, but not through this machine's router on port 80 (%s) within %s, so people can't reach it", last.unreached, a.StartTimeout)
			}
			return a.because(ctx, name, run, fmt.Errorf("it didn't answer its health check within %s", a.StartTimeout))
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
}

// Teller is a way of running containers that can show what a service's
// container last printed, with the values of the secrets how names taken
// out: what it says goes to RAS, into the ledger and the pipeline's log.
type Teller interface {
	Said(ctx context.Context, service string, how hosts.Container) (string, error)
}

// because adds to why a service didn't come up what the service itself
// said, when the way it runs can show it: a crash's own words are what
// tells a person what to fix.
func (a *Agent) because(ctx context.Context, name string, run hosts.Run, err error) error {
	teller, ok := a.Containers.(Teller)
	if !ok || run.Container == nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if output, failed := teller.Said(ctx, name, *run.Container); failed == nil {
		if said := cause(output); said != "" {
			return fmt.Errorf("%w. It last printed: %s", err, said)
		}
	}
	return err
}

// fetch downloads a release, checks its digest and unpacks it. A release
// already on disk is reused, which makes going back instant.
func (a *Agent) fetch(ctx context.Context, name, version string) (string, error) {
	source, digest, err := parse(version)
	if err != nil {
		return "", err
	}
	releases := filepath.Join(a.dir, name, "releases")
	release := filepath.Join(releases, digest[:16])
	if _, err := os.Stat(release); err == nil {
		return release, nil
	}
	if err := os.MkdirAll(releases, 0o755); err != nil {
		return "", err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, source, nil)
	if err != nil {
		return "", err
	}
	// RAS only gives builds to its hosts. The token goes to RAS and nowhere else.
	if strings.HasPrefix(source, a.url+"/") {
		req.Header.Set("Authorization", "Bearer "+a.token)
	}
	res, err := a.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("download the release: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download the release: the server answered %s", res.Status)
	}
	// To a file, not to memory: a build can be larger than the host's memory.
	archive, err := os.CreateTemp(releases, "download-")
	if err != nil {
		return "", err
	}
	defer os.Remove(archive.Name())
	defer archive.Close()
	hash := sha256.New()
	if _, err := io.Copy(io.MultiWriter(archive, hash), io.LimitReader(res.Body, maxArtifact)); err != nil {
		return "", fmt.Errorf("download the release: %w", err)
	}
	if got := hex.EncodeToString(hash.Sum(nil)); got != digest {
		return "", fmt.Errorf("the download's SHA-256 is %s, not the %s RAS was told; refusing to run it", got[:12], digest[:12])
	}
	if _, err := archive.Seek(0, io.SeekStart); err != nil {
		return "", err
	}

	unpacking, err := os.MkdirTemp(releases, "unpacking-")
	if err != nil {
		return "", err
	}
	if err := extract(archive, unpacking); err != nil {
		// Best effort: a leftover folder is harmless and has a name that says so.
		_ = os.RemoveAll(unpacking)
		return "", fmt.Errorf("unpack the release: %w", err)
	}
	return release, os.Rename(unpacking, release)
}

// parse splits a version into where to fetch it and what it must hash to.
func parse(version string) (source, digest string, err error) {
	u, err := url.Parse(version)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return "", "", fmt.Errorf("a host version must be an http(s) URL ending in #sha256=<hex>, got %q", version)
	}
	digest, ok := strings.CutPrefix(u.Fragment, "sha256=")
	if raw, err := hex.DecodeString(digest); !ok || err != nil || len(raw) != sha256.Size {
		return "", "", errors.New("a host version must end in #sha256=<64 hex characters>, so the download can be checked")
	}
	u.Fragment = ""
	return u.String(), strings.ToLower(digest), nil
}

// extract unpacks a .tar.gz of plain files and folders into dir. Anything
// that could land outside dir, and anything that isn't a file or folder, is
// refused.
func extract(archive io.Reader, dir string) error {
	unzipped, err := gzip.NewReader(archive)
	if err != nil {
		return err
	}
	files := tar.NewReader(unzipped)
	var written int64
	for {
		header, err := files.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if !filepath.IsLocal(header.Name) {
			return fmt.Errorf("%q would land outside the release", header.Name)
		}
		path := filepath.Join(dir, header.Name)
		switch header.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(path, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				return err
			}
			file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_EXCL, header.FileInfo().Mode().Perm()&0o755)
			if err != nil {
				return err
			}
			n, err := io.Copy(file, io.LimitReader(files, maxExtracted-written+1))
			written += n
			if closeErr := file.Close(); err == nil {
				err = closeErr
			}
			if err != nil {
				return err
			}
			if written > maxExtracted {
				return errors.New("the release unpacks to more than 8 GB")
			}
		default:
			return fmt.Errorf("%q is not a plain file or folder", header.Name)
		}
	}
}

func (a *Agent) health(run hosts.Run) string {
	if a.healthOverride != "" {
		return a.healthOverride
	}
	return strings.ReplaceAll(run.Health, "{port}", strconv.Itoa(a.port))
}

// reach returns where a service is asked from here: the address as RAS
// wrote it, or where the agent's way of running containers says it is.
func (a *Agent) reach(ctx context.Context, service, address string) string {
	if far, ok := a.Containers.(Elsewhere); ok {
		return far.Reach(ctx, service, address)
	}
	return address
}

// maxPage is how much of a health page is read to look for the text a
// service must show.
const maxPage = 256 << 10

// probe asks a service's health address once. A service that names a text
// is healthy only when its page also shows it: a page that answers with an
// error screen, or with another service's page, is not this service.
func (a *Agent) probe(ctx context.Context, name string, run hosts.Run) probe {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	// A container with no address to ask, such as a worker, is healthy
	// while it stays up: that is all a host can see of it.
	if run.Container != nil && run.Health == "" && a.Containers != nil {
		start := time.Now()
		up, restarts, err := a.Containers.Up(ctx, name)
		// A restart since the last look is one failed probe, not a mark it
		// carries until it is replaced. A new container counts from zero.
		a.mu.Lock()
		before, seen := a.restarts[name]
		a.restarts[name] = restarts
		a.mu.Unlock()
		steady := !seen || restarts <= before
		return probe{ok: err == nil && up && steady, ms: float64(time.Since(start).Microseconds()) / 1000}
	}
	target := a.reach(ctx, name, a.health(run))
	if address, plain := strings.CutPrefix(target, "tcp://"); plain {
		// A service that doesn't speak HTTP is healthy when it takes a
		// connection: that it listens is all RAS can ask of it.
		start := time.Now()
		conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", address)
		if err != nil {
			return probe{}
		}
		_ = conn.Close() // nothing was sent, so nothing can be lost
		unreached := a.reachedThroughRouter(ctx, run, "/")
		return probe{ok: unreached == "", unreached: unreached, ms: float64(time.Since(start).Microseconds()) / 1000}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return probe{}
	}
	start := time.Now()
	res, err := a.client.Do(req)
	if err != nil {
		return probe{}
	}
	defer res.Body.Close()
	ok := res.StatusCode < 400
	if ok && run.Expect != "" {
		page, err := io.ReadAll(io.LimitReader(res.Body, maxPage))
		ok = err == nil && strings.Contains(string(page), run.Expect)
	}
	if !ok {
		return probe{ms: float64(time.Since(start).Microseconds()) / 1000}
	}
	unreached := a.reachedThroughRouter(ctx, run, req.URL.Path)
	return probe{ok: unreached == "", unreached: unreached, ms: float64(time.Since(start).Microseconds()) / 1000}
}

// reachedThroughRouter asks a public service the way people reach it,
// through the machine's router on port 80: a service that answers on its
// own port but not there isn't the way in, and mustn't pass as healthy. It
// returns why it couldn't be reached, or "" when it was, or when it isn't
// the way in, or the machine has no router.
func (a *Agent) reachedThroughRouter(ctx context.Context, run hosts.Run, path string) string {
	if a.Routes == "" || run.Container == nil || !(run.Container.Public || run.Container.Internal) {
		return ""
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+a.wayIn+path, nil)
	if err != nil {
		return err.Error()
	}
	req.Host = run.Container.Host // asked by its name, as people ask; any name reaches the one way in
	res, err := a.client.Do(req)
	if err != nil {
		return "the router isn't answering"
	}
	_ = res.Body.Close() // only whose answer it was matters: the service's health was asked on its own port
	if mine := res.Header.Get(hosts.RouterAnswer); mine != "" {
		return "the router has " + mine + " for it"
	}
	return ""
}

// traffic reads what the router says the requests it routed did, by port.
// Without it the hosts report probes alone, as before there was a router.
func (a *Agent) traffic() map[string]hosts.Traffic {
	if a.Traffic == "" {
		return nil
	}
	raw, err := os.ReadFile(a.Traffic)
	var by map[string]hosts.Traffic
	if err == nil {
		err = json.Unmarshal(raw, &by)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		a.log.Warn("the router's traffic couldn't be read; probes alone count", "err", err)
		return nil
	}
	return by
}

// sync reports what runs and returns what should.
func (a *Agent) sync(ctx context.Context) (hosts.Orders, error) {
	traffic := a.traffic()
	a.mu.Lock()
	report := hosts.Report{Services: map[string]hosts.Status{}, Jobs: maps.Clone(a.jobs)}
	for name, s := range a.services {
		status := hosts.Status{Version: s.version, Revision: s.revision, State: hosts.Running, Rejected: s.rejected, RejectedRevision: s.tried, Detail: s.detail, Probes: int64(len(s.probes))}
		switch {
		case s.moving:
			status.State = hosts.Updating
		case s.stopped:
			status.State = hosts.Stopped
		case s.version == "":
			status.State = hosts.Failed
		}
		var latencies []float64
		for _, p := range s.probes {
			if !p.ok {
				status.Failures++
				continue
			}
			latencies = append(latencies, p.ms)
		}
		if len(latencies) > 0 {
			slices.Sort(latencies)
			status.P95 = latencies[len(latencies)*95/100]
		}
		// Real requests count with the probes, never instead of them: a
		// service nobody calls yet must still be judged.
		if real, ok := traffic[strconv.Itoa(a.ports[name])]; ok && a.ports[name] != 0 {
			status.Probes += real.Requests
			status.Failures += real.Failures
			status.P95 = max(status.P95, real.P95)
		}
		report.Services[name] = status
	}
	a.mu.Unlock()

	body, err := json.Marshal(report)
	if err != nil {
		return hosts.Orders{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.url+"/agent/sync", bytes.NewReader(body))
	if err != nil {
		return hosts.Orders{}, err
	}
	req.Header.Set("Authorization", "Bearer "+a.token)
	res, err := a.client.Do(req)
	if err != nil {
		return hosts.Orders{}, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return hosts.Orders{}, fmt.Errorf("RAS answered %s", res.Status)
	}
	var orders hosts.Orders
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&orders); err != nil {
		return hosts.Orders{}, fmt.Errorf("RAS sent orders this agent can't read: %w", err)
	}
	return orders, nil
}
