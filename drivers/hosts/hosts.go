// Package hosts releases to a group of machines: bare metal or VMs.
//
// RAS never reaches into a host and holds no host credentials. Each host
// runs `ras agent`, which calls in every second, says what it runs and how
// healthy it is, and is told what it should run. A split of 25% means a
// quarter of the hosts run the new version: a rolling release.
//
// A version's identifier on this target is where to fetch it and what it
// must hash to: "https://example.com/links-1.4.0.tar.gz#sha256=<hex>".
//
// A service that runs as a container has an image pinned by its digest
// instead: "registry.example.com/links@sha256:<hex>". The host pulls it
// from the registry with its own login, which RAS never sees.
package hosts

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Jenish-1235/ras/pkg/driver"
)

// offlineAfter is how long a host may stay silent before it stops counting.
const offlineAfter = 15 * time.Second

// The states a host reports for a service.
const (
	Running  = "running"
	Updating = "updating"
	Failed   = "failed"
	Stopped  = "stopped" // ordered to run nothing, and running nothing
	Done     = "done"    // a job that ran to its end
)

// Secret is a value a host keeps for a container.
type Secret struct {
	Name     string `json:"name"`               // the environment variable it becomes
	Key      string `json:"key"`                // what the host knows it by, under its owner
	Generate bool   `json:"generate,omitempty"` // whether the host may make it; otherwise a person put it there
	Form     string `json:"form,omitempty"`     // the whole value when the secret is a part of it, with {secret} where it goes
}

// Written returns what the container is given: the secret, or the larger
// value it is a part of.
func (s Secret) Written(value string) string {
	if s.Form == "" {
		return value
	}
	return strings.ReplaceAll(s.Form, driver.SecretPlaceholder, value)
}

// Network is the start of the name of the Docker network a service that
// runs from its manifest joins on its host: one network for each owner, so
// the services of one repository reach each other there by the names their
// code uses, and no other repository's service answers to them.
const Network = "ras-"

// Machine is the name a container knows its own machine by. Every service
// of a target runs on each of its machines, so a service reaches another at
// this name and the other's port: an address that no release changes.
const Machine = "ras-host"

// maxTasks bounds how many jobs the fleet remembers the result of.
const maxTasks = 256

// Run is how a service runs on a host. Exactly one of Unit, Command and
// Container is set.
type Run struct {
	Unit      string     `json:"unit,omitempty"`      // systemd unit to restart; its ExecStart points at <dir>/<service>/current
	Command   []string   `json:"command,omitempty"`   // or a program inside the release that the agent runs itself
	Container *Container `json:"container,omitempty"` // or a Docker container the agent runs from the version's image
	Health    string     `json:"health"`              // URL the agent probes; {port} is replaced by the agent's -port
	Expect    string     `json:"expect,omitempty"`    // a text the health page must show, when answering isn't enough
}

// Container is how a service's image runs on a host. The service's settings
// and secrets stay on the host, in EnvFile: they never pass through RAS.
type Container struct {
	Publish []string `json:"publish,omitempty"` // host port to container port, like "8080:80"
	EnvFile string   `json:"envFile,omitempty"` // a file on the host that holds the service's settings
	Volumes []string `json:"volumes,omitempty"` // host folder to container folder, like "/srv/links:/data"
	Network string   `json:"network,omitempty"` // a Docker network on the host to join, to reach a database beside it
	// What a version that runs from its manifest brings with it.
	Env     map[string]string `json:"env,omitempty"`     // its settings, written out
	Secrets []Secret          `json:"secrets,omitempty"` // what the host fills in itself; RAS never sees a value
	Owner   string            `json:"owner,omitempty"`   // whose secrets those are
	Machine string            `json:"machine,omitempty"` // a name by which the container reaches the machine it runs on
	Aliases []string          `json:"aliases,omitempty"` // the names it is reached by on its network
	Command []string          `json:"command,omitempty"` // what the image is started with, when not its own command
	Data    string            `json:"data,omitempty"`    // a folder inside the container kept in a volume of the service's own, which nothing removes
	Public  bool              `json:"public,omitempty"`  // it is a way in from outside: it answers on the machine's port 80 too
	Host    string            `json:"host,omitempty"`    // the name it answers to there; "" for every name
	// Internal keeps that name inside: the router never answers it to a
	// request through the target's public way in.
	Internal bool `json:"internal,omitempty"`
	// Probe is the path that answers over HTTP on the container's own port
	// when it is healthy, for a way of running containers that asks it
	// itself, as a cluster does. The agent fills it in from its order; it
	// is not part of the order, so it changes nothing about how a version runs.
	Probe string `json:"-"`
}

var pinnedImage = regexp.MustCompile(`^[a-z0-9]+([._:/-][a-z0-9]+)*@sha256:[0-9a-f]{64}$`)

// IsImage reports whether a version is a container image pinned by its
// digest. A tag is not enough: it can point at something else tomorrow.
func IsImage(version string) bool {
	return pinnedImage.MatchString(version)
}

// RoutesFile is where the agent writes routes (no secret) and the router
// reads them, in a folder of its own: /etc/ras is root's alone.
const RoutesFile = "/etc/ras-router/routes.json"

// TrafficFile is where the router writes what the requests it routed did
// over the last minute, by the port it sent them to, and the agent reads
// it: counts, no request.
const TrafficFile = "/run/ras-router/traffic.json"

// Traffic is what the requests to one port did over the last minute.
type Traffic struct {
	Requests int64   `json:"requests"`
	Failures int64   `json:"failures"` // a 5xx from the service, or no answer
	P95      float64 `json:"p95"`      // milliseconds until the service began to answer
}

// RouterAnswer is the header the router puts on an answer it gives itself,
// no route or no answer from the service, so a probe through it can tell
// that from the service's own.
const RouterAnswer = "X-Ras-Router"

// Routes is what the router serves: which name leads where, and from where
// an internal name may not be reached.
type Routes struct {
	// Edge is where the target's public way in reaches its machines from,
	// as address ranges. A request from there, or one that says it was
	// forwarded, reaches no internal name.
	Edge   []string `json:"edge"`
	Routes []Route  `json:"routes"`
	// Relays join each service's platform port to the port of the slot
	// that runs it now, so a switch moves the service without a gap.
	Relays []Relay `json:"relays,omitempty"`
	// Gateway is where the machine's containers reach it (Docker's bridge
	// gateway, which host-gateway names). A relay listens there and on
	// loopback, never on every address: a service's port is the machine's
	// own, not the internet's.
	Gateway string `json:"gateway,omitempty"`
}

// Relay joins connections to one port of the machine to another, byte for
// byte, whatever they speak.
type Relay struct {
	Listen int `json:"listen"`
	To     int `json:"to"`
}

// SlotPort is the loopback port of one of a service's two slots on a
// machine, from the platform's port: below 32768, where Linux takes ports
// for outgoing connections. It is 0 for a platform port beyond the slots.
func SlotPort(platform, slot int) int {
	port := 30000 + 2*(platform-20000) + slot
	if platform < 20000 || port >= 32768 {
		return 0
	}
	return port
}

// Route sends the requests for one hostname to a port of the machine
// itself. An empty Host takes every request: the stage's one way in when
// its target names no domain. An Internal one answers only from inside.
type Route struct {
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Internal bool   `json:"internal,omitempty"`
}

// Report is what a host says it runs, sent on every sync.
type Report struct {
	Services map[string]Status    `json:"services"`
	Jobs     map[string]JobStatus `json:"jobs,omitempty"` // by job ID: the jobs it was ordered to run
}

// Status is one service on one host.
type Status struct {
	Version  string `json:"version"`            // what runs now; empty when nothing does
	Revision string `json:"revision,omitempty"` // the way it runs it: the Revision of the order it followed
	State    string `json:"state"`              // Running, Updating or Failed
	Rejected string `json:"rejected,omitempty"` // the version it tried and couldn't run
	// RejectedRevision is the way it tried to run that version. The same
	// image run another way is another try.
	RejectedRevision string  `json:"rejectedRevision,omitempty"`
	Detail           string  `json:"detail,omitempty"` // why
	Probes           int64   `json:"probes"`           // health probes over the last minute
	Failures         int64   `json:"failures"`         // how many of them failed
	P95              float64 `json:"p95"`              // their p95 latency in milliseconds
}

// Orders is what a host should run, sent back on every sync.
type Orders struct {
	Services map[string]Order    `json:"services"`
	Edge     []string            `json:"edge,omitempty"` // the target's edge, for the router
	Jobs     map[string]JobOrder `json:"jobs,omitempty"` // by job ID: jobs this host should run to their end
}

// Order is one service a host should run.
type Order struct {
	Version string `json:"version"`
	// Revision names the way the version is to be run. A host that runs
	// the same version another way switches to this one, so a change to a
	// service's settings or command is carried out even when its image is
	// the same as before.
	Revision string `json:"revision,omitempty"`
	Run
}

// JobOrder is a job one host runs to its end, once: a migration before a
// version starts, a test after it has. It runs with the service's settings
// file, folders and network, and publishes no ports.
type JobOrder struct {
	Service   string    `json:"service"`
	Name      string    `json:"name"`
	Image     string    `json:"image"`
	Container Container `json:"container"`
	// Trial makes it a load test the host drives itself, not an image it
	// runs: the host asks the service, on its own address, and measures.
	Trial *TrialOrder `json:"trial,omitempty"`
	// Again says the host was sent this job before, so it may have started
	// it: a host that doesn't know it looks for it, and never starts it.
	Again bool `json:"again,omitempty"`
}

// TrialOrder is a load test for a host to drive at a service it runs.
type TrialOrder struct {
	URL     string `json:"url"`     // what to ask, on the host's own address
	Rate    int    `json:"rate"`    // requests a second
	Seconds int    `json:"seconds"` // for how long
}

// JobStatus is what a host says about a job it was ordered to run.
type JobStatus struct {
	State   string          `json:"state"`             // Running, Done or Failed
	Detail  string          `json:"detail,omitempty"`  // the last line a failed job printed
	Measure *driver.Measure `json:"measure,omitempty"` // how the service answered, for a load test that ended
}

// task is one job the fleet wants run once, the host it gave it to and
// what that host has said about it.
type task struct {
	order  JobOrder
	host   string
	status JobStatus
	sent   bool      // its host has been sent it, so may be running it
	ended  time.Time // when its host said it ended
}

type member struct {
	seen     time.Time
	report   Report
	assigned map[string]string // service to the version this host should run
	// newer says, by service, whether that version is the split's
	// candidate. The two versions of a split can be one image run two
	// ways, so the version alone doesn't say which a host has.
	newer map[string]bool
}

// Fleet is the hosts of one target. It is safe for concurrent use.
type Fleet struct {
	// Edge is where the target's public way in reaches its machines from,
	// told to each machine's router.
	Edge      []string
	publicURL string
	now       func() time.Time

	mu     sync.Mutex
	runs   map[string]Run // by service: as the settings say, or as its newest version said it runs
	hosts  map[string]*member
	splits map[string]driver.Split // by service
	tasks  map[string]*task        // by job ID
}

// New returns a fleet whose services run as runs describes. publicURL is
// where the hosts reach RAS, which is where they fetch builds from.
func New(runs map[string]Run, publicURL string, now func() time.Time) *Fleet {
	if runs = maps.Clone(runs); runs == nil {
		runs = map[string]Run{}
	}
	return &Fleet{runs: runs, publicURL: strings.TrimSuffix(publicURL, "/"), now: now, hosts: map[string]*member{}, splits: map[string]driver.Split{}, tasks: map[string]*task{}}
}

// described is how a version runs when its split says how: a container on
// the network its host's services share, its own port published on the
// port the platform gave the service, its health asked there, and its
// settings written out. Another service's address is this machine and that
// service's port.
func described(spec driver.Spec) Run {
	how := &Container{Network: Network + spec.Owner, Owner: spec.Owner, Machine: Machine, Command: spec.Command, Data: spec.Data}
	if spec.Alias != "" {
		how.Aliases = []string{spec.Alias}
	}
	// A version that answers on no port, such as a worker, publishes none
	// and has no address to ask: it is healthy while it stays up.
	health := ""
	switch {
	case spec.Port == 0:
	case spec.Health != "":
		how.Publish, health = []string{fmt.Sprintf("%d:%d", spec.HostPort, spec.Port)}, fmt.Sprintf("http://127.0.0.1:%d%s", spec.HostPort, spec.Health)
		how.Public, how.Host, how.Internal = spec.Public, spec.Host, spec.Internal
	default:
		how.Publish, health = []string{fmt.Sprintf("%d:%d", spec.HostPort, spec.Port)}, fmt.Sprintf("tcp://127.0.0.1:%d", spec.HostPort)
		how.Public, how.Host, how.Internal = spec.Public, spec.Host, spec.Internal
	}
	for _, s := range spec.Secrets {
		how.Secrets = append(how.Secrets, Secret{Name: s.Name, Key: s.Key, Generate: s.Generate, Form: s.Form})
	}
	for _, s := range spec.Settings {
		if how.Env == nil {
			how.Env = map[string]string{}
		}
		how.Env[s.Name] = s.Value
		if s.Peer != "" {
			how.Env[s.Name] = s.Written(fmt.Sprintf("%s:%d", Machine, s.PeerPort))
		}
	}
	return Run{Container: how, Health: health, Expect: spec.Expect}
}

// keptOnOne says what ties the service to one machine, or "": data on that
// machine's disk, or a secret that machine makes for itself.
func (r Run) keptOnOne() string {
	switch {
	case r.Container == nil:
	case r.Container.Data != "":
		return "data on disk"
	case slices.ContainsFunc(r.Container.Secrets, func(s Secret) bool { return s.Generate }):
		return "a secret each machine makes for itself"
	}
	return ""
}

// heldElsewhere reports whether another host was given the service. The
// caller holds mu.
func (f *Fleet) heldElsewhere(service, hostID string) bool {
	for id, other := range f.hosts {
		if id != hostID && other.assigned[service] != "" {
			return true
		}
	}
	return false
}

// run is how a host runs the version it was assigned: as the split says
// that version runs, or else as the service is known to run. The caller
// holds mu.
func (f *Fleet) run(service string, host *member) Run {
	split := f.splits[service]
	switch {
	case host.assigned[service] == "":
	case host.newer[service] && split.CandidateSpec.Told():
		return described(split.CandidateSpec)
	case !host.newer[service] && split.StableSpec.Told():
		return described(split.StableSpec)
	}
	return f.runs[service]
}

// revision names a way of running a version, so that two ways of running
// one image can be told apart.
func revision(run Run) string {
	// Which name leads to it, and from where, is the router's business: a
	// container isn't started again because its stage gained a domain.
	if run.Container != nil && (run.Container.Host != "" || run.Container.Internal) {
		how := *run.Container
		how.Host, how.Internal = "", false
		run.Container = &how
	}
	raw, err := json.Marshal(run)
	if err != nil {
		return "" // a Run is plain data; this can't happen
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:8])
}

// Prepare names a build RAS holds so that a host can fetch it from RAS and
// check it: where it is, and what it must hash to. Nothing is uploaded: the
// hosts pull.
func (f *Fleet) Prepare(_ context.Context, w driver.Workload, a driver.Artifact, o driver.Options) (string, error) {
	f.mu.Lock()
	container := f.runs[w.Service].Container != nil
	f.mu.Unlock()
	if container {
		return "", fmt.Errorf("%s runs as a container, so hand RAS its image and not a folder: ras release -service %s -image <image>@sha256:<digest>", w.Service, w.Service)
	}
	if len(o.Env) > 0 {
		return "", errors.New("hosts can't override a build's settings yet, so a drill needs a broken build pushed with -drill")
	}
	if f.publicURL == "" {
		return "", fmt.Errorf("target %s doesn't know where its hosts reach RAS; set publicUrl in the settings", w.Target)
	}
	if raw, err := hex.DecodeString(a.SHA256); err != nil || len(raw) != 32 {
		return "", errors.New("a build is named by its SHA-256")
	}
	return fmt.Sprintf("%s/artifacts/%s#sha256=%s", f.publicURL, a.SHA256, a.SHA256), nil
}

// Sync records what a host runs and returns what it should run. A service
// RAS has never released is left alone.
func (f *Fleet) Sync(hostID string, report Report) Orders {
	f.mu.Lock()
	defer f.mu.Unlock()

	host, known := f.hosts[hostID]
	if !known {
		host = &member{assigned: map[string]string{}, newer: map[string]bool{}}
		f.hosts[hostID] = host
	}
	host.seen, host.report = f.now(), report
	for id, status := range report.Jobs {
		// Only the host a job was given to is believed about it.
		if t := f.tasks[id]; t != nil && t.host == hostID {
			if ended := status.State == Done || status.State == Failed; ended && t.ended.IsZero() {
				t.ended = f.now()
			}
			t.status = status
		}
	}

	orders := Orders{Services: map[string]Order{}, Jobs: map[string]JobOrder{}, Edge: f.Edge}
	for id, t := range f.tasks {
		if t.host == hostID && t.status.State != Done && t.status.State != Failed {
			order := t.order
			order.Again, t.sent = t.sent, true
			orders.Jobs[id] = order
		}
	}
	for service, split := range f.splits {
		// A host that joins, or comes back from being away, missed the Apply
		// that would have assigned it. When the whole fleet is on one version
		// that is its version; part-way through a release it stays, or starts,
		// on the old one, and the next Apply counts it in.
		// A service that keeps data stays on the machine that has it. One
		// that joins later is never given an empty copy of its own.
		if f.runs[service].keptOnOne() != "" && host.assigned[service] == "" && f.heldElsewhere(service, hostID) {
			continue
		}
		switch {
		case split.Candidate == "" || split.Weight <= 0:
			host.assigned[service], host.newer[service] = split.Stable, false
		case split.Weight >= 100:
			host.assigned[service], host.newer[service] = split.Candidate, true
		case host.assigned[service] == "":
			host.assigned[service], host.newer[service] = split.Stable, false
		}
		run := f.run(service, host)
		orders.Services[service] = Order{Version: host.assigned[service], Revision: revision(run), Run: run}
	}
	return orders
}

// Apply assigns the new version to Weight percent of the online hosts and
// the old one to the rest. It returns *driver.Pending until every online
// host runs what it was assigned, and *driver.Rejected if one couldn't.
func (f *Fleet) Apply(_ context.Context, w driver.Workload, s driver.Split) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	// A version that says how it runs needs no setting up. What the newest
	// one said is kept as how the service runs, for the day the service is
	// told to run nothing.
	for _, spec := range []driver.Spec{s.StableSpec, s.CandidateSpec} {
		if spec.Told() {
			f.runs[w.Service] = described(spec)
		}
	}
	run, ok := f.runs[w.Service]
	if !ok {
		// A service this target was never told how to run, and that no host
		// says it runs, already runs nothing: a first release that was
		// replaced or rolled back before its version started anywhere.
		if s.RunsNothing() && !f.reported(w.Service) {
			return nil
		}
		return fmt.Errorf("target %s doesn't know how %s runs: its version came without its manifest, and it isn't in the target's services in the settings", w.Target, w.Service)
	}
	online := f.online()
	// What one machine keeps for a service, two machines would each keep
	// differently, and the service's users would get one or the other.
	if what := run.keptOnOne(); what != "" && !s.RunsNothing() && len(online) > 1 {
		return &driver.Rejected{Detail: fmt.Sprintf("%s has %s and %s has %d machines, which would each have their own; a stage it runs on has one machine", w.Service, what, w.Target, len(online))}
	}
	if len(online) == 0 {
		return fmt.Errorf("no host of %s is online; start `ras agent` on each one", w.Target)
	}
	f.splits[w.Service] = s

	// Hosts that already have the new version keep it, so a step from 25% to
	// 50% adds hosts and never swaps them.
	want := 0
	if s.Candidate != "" && s.Weight > 0 {
		want = max(1, (len(online)*s.Weight+99)/100)
	}
	slices.SortStableFunc(online, func(a, b string) int {
		hasA, hasB := f.hosts[a].assigned[w.Service] == s.Candidate, f.hosts[b].assigned[w.Service] == s.Candidate
		if hasA == hasB {
			return 0
		}
		if hasA {
			return -1
		}
		return 1
	})
	switched := 0
	for i, id := range online {
		host := f.hosts[id]
		host.assigned[w.Service], host.newer[w.Service] = s.Stable, false
		if i < want {
			host.assigned[w.Service], host.newer[w.Service] = s.Candidate, true
		}
		status, way := host.report.Services[w.Service], revision(f.run(w.Service, host))
		switch {
		case status.Rejected != "" && status.Rejected == host.assigned[w.Service] && status.RejectedRevision == way:
			return &driver.Rejected{Detail: fmt.Sprintf("host %s couldn't run it: %s", id, status.Detail)}
		case host.assigned[w.Service] == "" && status.State == Stopped:
			switched++ // told to run nothing, and it says it has stopped
		case status.Version == host.assigned[w.Service] && status.Revision == way && status.State == Running:
			switched++
		}
	}
	if switched < len(online) {
		return &driver.Pending{Detail: fmt.Sprintf("%d of %d hosts are ready", switched, len(online))}
	}
	return nil
}

// reported reports whether some host says it has the service, running or not.
func (f *Fleet) reported(service string) bool {
	for _, host := range f.hosts {
		if status, has := host.report.Services[service]; has && status.State != Stopped {
			return true
		}
	}
	return false
}

// Run has one host run the job to its end, once for the whole target: what
// a job changes, such as a database, is usually shared by the hosts. It
// returns *driver.Pending until that host says the job has finished, and
// *driver.Rejected, with the last line the job printed, when it failed.
func (f *Fleet) Run(_ context.Context, w driver.Workload, job driver.Job) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	// A job runs the way its version does, with no port. One whose version
	// says nothing runs the way the settings describe the service.
	beside := Container{Network: Network + w.Service}
	if run, fixed := f.runs[w.Service]; job.Spec.Told() {
		beside = *described(job.Spec).Container
	} else if fixed {
		if run.Container == nil {
			return fmt.Errorf("%s doesn't run as a container on %s, and a job is an image run beside one", w.Service, w.Target)
		}
		beside = *run.Container
	}
	// It gets no port, and neither the service's command nor its data: a
	// job is its own program, and it must not write beside a running store.
	// A job that is the service's own image run another way says how.
	beside.Publish, beside.Command, beside.Data, beside.Aliases = nil, job.Command, "", nil
	if !IsImage(job.Image) {
		return fmt.Errorf("the %s job's image must be pinned by its digest", job.Name)
	}
	_, err := f.given(job.ID, JobOrder{Service: w.Service, Name: job.Name, Image: job.Image, Container: beside}, w.Target)
	return err
}

// Try has one host put the service under load on its own address and
// measure how it answers. It returns *driver.Pending until that host says
// the trial has ended.
func (f *Fleet) Try(_ context.Context, w driver.Workload, t driver.Trial) (driver.Measure, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if !t.Spec.Told() || t.Spec.Port == 0 || !strings.HasPrefix(t.Path, "/") {
		return driver.Measure{}, &driver.Rejected{Detail: fmt.Sprintf("%s answers on no port a load test could ask", w.Service)}
	}
	order := JobOrder{Service: w.Service, Name: "load test", Trial: &TrialOrder{
		URL: fmt.Sprintf("http://127.0.0.1:%d%s", t.Spec.HostPort, t.Path), Rate: t.Rate, Seconds: t.Seconds,
	}}
	status, err := f.given(t.ID, order, w.Target)
	if err != nil {
		return driver.Measure{}, err
	}
	if status.Measure == nil {
		return driver.Measure{}, &driver.Rejected{Detail: "the host ended the load test without a measure; its agent is older than this RAS"}
	}
	return *status.Measure, nil
}

// given hands a job to one host, once, and returns what that host said
// when it has ended: nil and its status when it finished, *driver.Rejected
// when it failed, *driver.Pending while it runs. The caller holds mu.
func (f *Fleet) given(id string, order JobOrder, target string) (JobStatus, error) {
	t := f.tasks[id]
	if t == nil {
		f.forgetFinished()
		t = &task{order: order}
		f.tasks[id] = t
	}
	switch t.status.State {
	case Done:
		return t.status, nil
	case Failed:
		return t.status, &driver.Rejected{Detail: fmt.Sprintf("host %s: %s", t.host, t.status.Detail)}
	}
	online := f.online()
	switch {
	case slices.Contains(online, t.host):
		return JobStatus{}, &driver.Pending{Detail: fmt.Sprintf("host %s is running it", t.host)}
	case t.sent:
		// It may still be running there: given to another host too, a
		// migration would run twice at once. Its host says how it ended
		// when it is back.
		return JobStatus{}, &driver.Pending{Detail: fmt.Sprintf("host %s went quiet while running it; waiting for it", t.host)}
	case len(online) == 0:
		return JobStatus{}, fmt.Errorf("no host of %s is online to run the %s; start `ras agent` on one", target, order.Name)
	}
	// Its host went quiet before it was sent the job, so never started it.
	t.host, t.status = online[0], JobStatus{}
	return JobStatus{}, &driver.Pending{Detail: fmt.Sprintf("host %s is running it", t.host)}
}

// forgetFinished drops the jobs that ended a while ago once there are too
// many to keep. One that just ended is kept: the engine hasn't read how it
// ended yet, and asked again it would run again. The caller holds mu.
func (f *Fleet) forgetFinished() {
	if len(f.tasks) < maxTasks {
		return
	}
	for id, t := range f.tasks {
		if !t.ended.IsZero() && f.now().Sub(t.ended) > keepEnded {
			delete(f.tasks, id)
		}
	}
}

// keepEnded is how long a job that ended is remembered for the engine to
// read: the engine asks every second.
const keepEnded = 10 * time.Minute

// Sample adds up the health probes of every online host running version.
// The agents report the last minute, whatever window is asked for.
func (f *Fleet) Sample(_ context.Context, w driver.Workload, version string, _ time.Duration) (driver.Sample, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	var sample driver.Sample
	var failures int64
	for _, id := range f.online() {
		status := f.hosts[id].report.Services[w.Service]
		if version != "" && status.Version != version {
			continue
		}
		sample.Requests += status.Probes
		failures += status.Failures
		sample.P95 = max(sample.P95, status.P95)
	}
	if sample.Requests > 0 {
		sample.ErrorRate = float64(failures) / float64(sample.Requests) * 100
	}
	return sample, nil
}

// Hosts lists every host that has ever called in, in order.
func (f *Fleet) Hosts() []driver.Host {
	f.mu.Lock()
	defer f.mu.Unlock()

	ids := make([]string, 0, len(f.hosts))
	for id := range f.hosts {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	out := make([]driver.Host, len(ids))
	for i, id := range ids {
		host := f.hosts[id]
		out[i] = driver.Host{ID: id, Online: f.now().Sub(host.seen) < offlineAfter, Services: map[string]driver.HostService{}}
		for service, status := range host.report.Services {
			out[i].Services[service] = driver.HostService{Version: status.Version, State: status.State, Detail: status.Detail}
		}
	}
	return out
}

// online returns the hosts heard from lately, in order. The caller holds mu.
func (f *Fleet) online() []string {
	var ids []string
	for id, host := range f.hosts {
		if f.now().Sub(host.seen) < offlineAfter {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}

// JoinScript is what a machine runs to join: it fetches the ras program
// from RAS, checks it against the checksum RAS publishes beside it, and
// hands over to `ras join`, which makes the machine's token on the machine.
// It takes the one-time join code as its only argument.
func JoinScript(ras string) []byte {
	return []byte(strings.ReplaceAll(joinScript, "{ras}", strings.TrimSuffix(ras, "/")))
}

const joinScript = `#!/bin/sh
# Served by RAS. Makes this machine one that RAS releases to:
#   curl -fsSL {ras}/join.sh | sudo sh -s -- CODE
set -eu
[ $# -eq 1 ] || { echo "usage: join.sh CODE, with the code that 'ras host add' printed" >&2; exit 2; }
case "$(uname -m)" in aarch64|arm64) arch=arm64 ;; *) arch=amd64 ;; esac
curl -fsSL --retry 3 -o /usr/local/bin/ras.new "{ras}/cli/ras-linux-$arch"
want=$(curl -fsSL "{ras}/cli/SHA256SUMS" | awk -v file="ras-linux-$arch" '$2 == file { print $1 }')
[ -n "$want" ] && [ "$(sha256sum < /usr/local/bin/ras.new | cut -d' ' -f1)" = "$want" ] || {
  rm -f /usr/local/bin/ras.new
  echo "the ras program that was fetched does not match its checksum" >&2
  exit 1
}
chmod 755 /usr/local/bin/ras.new
mv /usr/local/bin/ras.new /usr/local/bin/ras
exec /usr/local/bin/ras join "{ras}" "$1"
`

// ClusterManifest is what a person applies to a Kubernetes cluster to make
// it one that RAS releases to: an agent that runs in the cluster, fetches
// the ras program from RAS, checks it, and calls in. It holds nothing
// secret. The one-time code that lets the cluster join is given to the
// agent afterwards, as the Secret ras-join.
//
// The agent may make namespaces and, in any namespace, the kinds of
// object a service is made of. It touches only what it made.
func ClusterManifest(ras string) []byte {
	return []byte(strings.ReplaceAll(clusterManifest, "{ras}", strings.TrimSuffix(ras, "/")))
}

const clusterManifest = `# Served by RAS. Makes this cluster one that RAS releases to:
#   kubectl apply -f {ras}/cluster.yaml
#   kubectl -n ras-system create secret generic ras-join --from-literal=code=CODE
apiVersion: v1
kind: Namespace
metadata:
  name: ras-system
---
apiVersion: v1
kind: ServiceAccount
metadata:
  name: ras-agent
  namespace: ras-system
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: ras-agent
rules:
  # Only what the agent asks. An object stated for the first time is
  # created, so what it states needs create as well as patch. Secrets are
  # read by name and never listed.
  - apiGroups: [""]
    resources: [namespaces, persistentvolumeclaims]
    verbs: [create, patch]
  - apiGroups: [""]
    resources: [secrets]
    verbs: [get, create, patch]
  - apiGroups: [""]
    resources: [services]
    verbs: [list, create, patch, delete]
  - apiGroups: [""]
    resources: [pods]
    verbs: [list]
  - apiGroups: [""]
    resources: [pods/log]
    verbs: [get]
  - apiGroups: [apps]
    resources: [deployments]
    verbs: [get, list, create, patch, delete]
  - apiGroups: [batch]
    resources: [jobs]
    verbs: [get, create, patch]
  - apiGroups: [networking.k8s.io]
    resources: [networkpolicies]
    verbs: [create, patch]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata:
  name: ras-agent
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: ClusterRole
  name: ras-agent
subjects:
  - kind: ServiceAccount
    name: ras-agent
    namespace: ras-system
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: ras-agent
  namespace: ras-system
spec:
  replicas: 1
  strategy:
    type: Recreate
  selector:
    matchLabels: {app: ras-agent}
  template:
    metadata:
      labels: {app: ras-agent}
    spec:
      serviceAccountName: ras-agent
      containers:
        - name: agent
          image: alpine:3.20
          env:
            - {name: RAS_URL, value: "{ras}"}
            - name: RAS_JOIN_CODE
              valueFrom:
                secretKeyRef: {name: ras-join, key: code, optional: true}
          command:
            - sh
            - -ec
            - |
              case "$(uname -m)" in aarch64|arm64) arch=arm64 ;; *) arch=amd64 ;; esac
              wget -q -O /tmp/ras "$RAS_URL/cli/ras-linux-$arch"
              want=$(wget -q -O - "$RAS_URL/cli/SHA256SUMS" | awk -v file="ras-linux-$arch" '$2 == file { print $1 }')
              [ -n "$want" ] && [ "$(sha256sum < /tmp/ras | cut -d' ' -f1)" = "$want" ] || { echo "the ras program that was fetched does not match its checksum" >&2; exit 1; }
              chmod 755 /tmp/ras
              exec /tmp/ras agent -cluster -dir /tmp/ras-agent
          securityContext:
            allowPrivilegeEscalation: false
            seccompProfile: {type: RuntimeDefault}
          resources:
            requests: {cpu: 20m, memory: 32Mi}
            limits: {memory: 256Mi}
`

// Builds is the endpoint hosts fetch builds from. It answers only hosts: a
// build is a company's code.
func Builds(open func(sha256 string) (io.ReadCloser, error), identify func(*http.Request) (hostID, target string, ok bool)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, _, ok := identify(r); !ok {
			http.Error(w, "Send this host's token in the Authorization header.", http.StatusUnauthorized)
			return
		}
		build, err := open(r.PathValue("sha256"))
		if err != nil {
			http.Error(w, "RAS doesn't hold that build.", http.StatusNotFound)
			return
		}
		defer build.Close()
		w.Header().Set("Content-Type", "application/gzip")
		// The host checks the hash of what it got, so a cut-off copy is refused there.
		_, _ = io.Copy(w, build)
	})
}

// Handler is the endpoint agents sync with. identify says which host of
// which target a request comes from, from its token.
func Handler(fleets map[string]*Fleet, identify func(*http.Request) (hostID, target string, ok bool)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hostID, target, ok := identify(r)
		fleet := fleets[target]
		if !ok || fleet == nil {
			http.Error(w, "Send this host's token in the Authorization header.", http.StatusUnauthorized)
			return
		}
		var report Report
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&report); err != nil {
			http.Error(w, "The report isn't the JSON RAS expects.", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		// The agent has gone if this fails; it will sync again in a second.
		_ = json.NewEncoder(w).Encode(fleet.Sync(hostID, report))
	})
}
