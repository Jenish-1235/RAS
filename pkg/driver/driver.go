// Package driver is the contract between RAS and a deployment target.
//
// A driver knows how to move traffic on one kind of target and nothing else:
// no stages, gates or other targets. Both ports are one method, so a new
// target is one small adapter.
package driver

import (
	"context"
	"io"
	"strings"
	"time"
)

// Artifact is a build RAS holds, named by the SHA-256 of its bytes. Open
// returns those bytes from the start, and may be called more than once.
type Artifact struct {
	SHA256 string
	Open   func() (io.ReadCloser, error)
}

// Options adjust how an artifact becomes a version.
type Options struct {
	Tag string            // the version's name, for the target's own records
	Env map[string]string // settings to override; a drill uses them to make a build misbehave
}

// Preparer is implemented by drivers that can take a build and make it a
// version the target could serve, without serving it to anyone. It is what
// lets a pipeline hand RAS a build and hold no credentials for the target.
//
// Prepare returns the target's own identifier for the version. Preparing the
// same artifact twice may make two versions; the unused one is harmless.
//
// One exception to "without serving it": a workload that doesn't exist yet
// has nobody to serve, so Prepare may create it already running the version.
// RAS only prepares such a workload once its stage has started.
type Preparer interface {
	Prepare(ctx context.Context, w Workload, a Artifact, o Options) (version string, err error)
}

// Pending is the error Apply returns when it has accepted a split and the
// target is still getting there, as a group of hosts does while each one
// installs and restarts. RAS asks again and starts the hold once Apply
// returns nil. Detail reads as a clause: "3 of 8 hosts have switched".
type Pending struct{ Detail string }

func (p *Pending) Error() string { return p.Detail }

// Rejected is the error Apply returns when the target tried the new version
// and it doesn't work there: it won't start, or it fails its health check.
// Waiting won't help, so RAS rolls the release back.
type Rejected struct{ Detail string }

func (r *Rejected) Error() string { return r.Detail }

// Kept is the error Apply returns for an empty split on a target that can't
// stop a workload once it runs: the last version stays. Detail reads as a
// clause: "a Worker can't be taken down by a release".
type Kept struct{ Detail string }

func (k *Kept) Error() string { return k.Detail }

// Workload is one service running on one target.
type Workload struct {
	Target  string
	Service string
}

// Split is the traffic a workload should serve: Weight percent to Candidate,
// the rest to Stable. An empty Candidate means everything goes to Stable.
// An empty split, with no Stable either, means the workload should not run:
// it is what a first version that failed leaves behind.
// Versions are the target's own identifiers (for Workers, a version ID).
//
// StableSpec and CandidateSpec say how each of the two versions runs, for a
// target that has to be told. They travel with the split, so a version and
// the way it runs can never be stated apart.
type Split struct {
	Stable        string
	Candidate     string
	Weight        int
	StableSpec    Spec
	CandidateSpec Spec
}

// RunsNothing reports whether the split says the workload should not run.
func (s Split) RunsNothing() bool { return s.Stable == "" && s.Candidate == "" }

// Spec is how one version of a service runs, for a target made of machines.
// It is what the service's manifest says, with the port the platform gave
// the service. A zero Spec says nothing: the target runs the version the
// way it was set up to.
type Spec struct {
	Port     int    // the port the version answers on inside its container; 0 for one that answers on none, such as a worker
	HostPort int    // the port of each machine the platform gave the service
	Health   string // the path that answers over HTTP when it is healthy; empty when taking a connection is enough
	Expect   string // a text the health page must show; a page that answers without it is not this service
	// Public makes the version a way in from outside: on machines it
	// answers on port 80 too, on a cluster on a load balancer. RAS lets one
	// service of a target be it, or one per Host when the target has a domain.
	Public bool
	Host   string // the name it answers to on port 80, such as vote.staging.example.com; "" for every name
	// Internal keeps that name inside: it is never answered to a request
	// that came through the target's public way in.
	Internal bool
	Command  []string // what its image is started with, when not the image's own command
	// Data is a folder inside its container that must outlive every
	// version: what it holds is never removed by a release, a rollback or a
	// retirement. A target keeps one copy of it, so it can't run such a
	// workload in more than one place at once.
	Data     string
	Settings []Setting // the environment it runs with
	// Secrets are the entries of its environment whose values the target
	// keeps. RAS never sees one.
	Secrets []Secret
	// Alias is another name the workloads of the same owner reach it by,
	// beside its own: the name their code already uses, such as "db".
	Alias string
	// Owner says whose secrets those are. Versions with the same owner
	// that name the same secret get the same value, and no other owner's
	// version can reach it.
	Owner string
}

// Secret is one entry of a version's environment that the target fills in.
type Secret struct {
	Name string // the environment variable it becomes
	Key  string // what the target knows the secret by
	// Generate lets the target make the secret the first time it is
	// needed. Otherwise a person must have put it there, and a version is
	// rejected where it is missing.
	Generate bool
	// Form is the whole value when the secret is only a part of it, with
	// {secret} where it goes: "postgres://app:{secret}@db/app". The target
	// writes it, so the secret still never leaves the target.
	Form string
}

// SecretPlaceholder is where a secret goes in its Form.
const SecretPlaceholder = "{secret}"

// Setting is one entry of a version's environment: a value, or the
// address of another service of the platform. Only the target can write
// such an address, because only it knows how its workloads reach each other.
type Setting struct {
	Name     string
	Value    string
	Peer     string // or the service whose address this is
	PeerPort int    // and the port of each machine the platform gave that service
	// Form is how the address is written when a bare one won't do, with
	// {address} where it goes: "redis://{address}", "http://{address}/v1".
	Form string
}

// Placeholder is where an address goes in a setting's Form.
const Placeholder = "{address}"

// Written returns address as the setting wants it written.
func (s Setting) Written(address string) string {
	if s.Form == "" {
		return address
	}
	return strings.ReplaceAll(s.Form, Placeholder, address)
}

// Told reports whether the spec says how the version runs. One that does
// always carries the port the platform gave the service.
func (s Spec) Told() bool { return s.HostPort != 0 }

// Job is something a target runs to its end for a release: a migration
// before the new version starts, a test after it has.
type Job struct {
	ID    string // names this run of the job; asking again with the same ID never runs it twice
	Name  string // what the service calls it, such as "migrate"
	Image string // what to run: the version's part of that name
	Spec  Spec   // how the version it belongs to runs; the job runs with the same settings
	// Command is what Image is started with, when not its own command: a
	// job that is the service's own image, run another way.
	Command []string
}

// Jobs is implemented by targets that can run a job beside a workload.
//
// Run states that the job should have run, so calling it again with the same
// ID is the same as calling it once. It returns nil once the job has
// finished, *Pending while it is running and *Rejected when it failed, with
// what the job said. A job runs once for the target, not once for each
// machine of it: what a job changes is usually shared.
type Jobs interface {
	Run(ctx context.Context, w Workload, job Job) error
}

// Trial is a load test of one version of a workload: so many requests a
// second at one path, for so long.
type Trial struct {
	ID      string // names this run; asking again with the same ID never runs it twice
	Path    string // what is asked for, such as /healthz
	Rate    int    // requests a second
	Seconds int    // for how long
	Spec    Spec   // how the version under test runs, which says where it is reached
}

// Measure is how a workload answered while it was under a trial.
type Measure struct {
	Requests  int64   `json:"requests"`
	ErrorRate float64 `json:"errorRate"` // percent of requests that failed or went unanswered
	P50       float64 `json:"p50"`       // milliseconds
	P95       float64 `json:"p95"`
	P99       float64 `json:"p99"`
}

// Trier is implemented by targets that can put a workload under load from
// where it runs and say how it answered.
//
// Try states that the trial should have run, so calling it again with the
// same ID is the same as calling it once. It returns the measure once the
// trial has ended, *Pending while it runs, and *Rejected when it could not
// be run at all.
type Trier interface {
	Try(ctx context.Context, w Workload, t Trial) (Measure, error)
}

// Driver sets a workload's traffic split.
//
// Apply states the split that should exist, so calling it twice with the same
// split is the same as calling it once. RAS relies on that to retry after a
// timeout or a crash, when it can't know whether the first call landed.
//
// Apply returns nil once the target serves the split, *Pending while it is
// still moving to it, *Rejected when the new version doesn't work there, and
// any other error when the outcome is unknown and worth retrying.
type Driver interface {
	Apply(ctx context.Context, w Workload, s Split) error
}

// Sample is what one version served over a window of time.
type Sample struct {
	Requests  int64   `json:"requests"`
	ErrorRate float64 `json:"errorRate"` // percent of requests that failed
	P95       float64 `json:"p95"`       // milliseconds
}

// Host is one machine of a target that is made of machines.
type Host struct {
	ID       string                 `json:"id"`
	Online   bool                   `json:"online"`
	Services map[string]HostService `json:"services"`
}

// HostService is what one host runs of one service.
type HostService struct {
	Version string `json:"version"`          // the target's own identifier; empty when nothing runs
	State   string `json:"state"`            // "running", "updating" or "failed"
	Detail  string `json:"detail,omitempty"` // why it failed
}

// Inventory is implemented by drivers whose target is a group of hosts, so
// surfaces can show each one.
type Inventory interface {
	Hosts() []Host
}

// Meter reads how one version of a workload behaved over the last window.
// An empty version means the whole workload, whatever versions served it.
type Meter interface {
	Sample(ctx context.Context, w Workload, version string, window time.Duration) (Sample, error)
}
