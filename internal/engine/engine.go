// Package engine owns releases: what a service's path looks like, what state
// each release is in, and the rules for moving it forward or back.
//
// The engine never stores state directly. Every change is an event in the
// ledger, and state is what you get by replaying the events. A restart, a
// rehearsal and a look at last Tuesday all run the same replay.
package engine

import (
	"fmt"
	"regexp"
	"slices"
	"time"

	"github.com/Jenish-1235/ras/internal/gates"
	"github.com/Jenish-1235/ras/pkg/driver"
)

// System is the actor recorded for what RAS decides by itself.
const System = "ras"

// Step is one thing a stage does before going on. It is one of two kinds: a
// job that is run to its end, such as a migration or a test, or a traffic
// weight that the stage moves to and holds at.
type Step struct {
	Run         string `json:"run,omitempty"` // a job's name: the version's part of that name is run to its end
	Weight      int    `json:"weight"`        // or the share of traffic the new version gets
	HoldSeconds int    `json:"holdSeconds"`   // and how long it is watched there
}

func (s Step) hold() time.Duration { return time.Duration(s.HoldSeconds) * time.Second }

// isJob reports whether the step runs a job. Otherwise it moves traffic.
func (s Step) isJob() bool { return s.Run != "" }

// loadTest is the step that puts the new version under load and measures
// it. It is run like a job and is no part of the version: no job a
// manifest names can be called this.
const loadTest = "load test"

// isTrial reports whether the step is the version's load test.
func (s Step) isTrial() bool { return s.Run == loadTest }

// shortName is what a job or an attached service may be called. A job's
// name is also the name of a version's part, and a service's becomes part
// of an image's and a container's name.
var shortName = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,29}[a-z0-9])?$`)

// StageSpec is one stop on a service's path: a target, how traffic moves
// there, what must stay healthy, and what has to happen before it starts.
type StageSpec struct {
	Name        string        `json:"name"`
	Target      string        `json:"target"`
	Steps       []Step        `json:"steps,omitempty"`       // 10%, 50%, 100% for five minutes each when left out
	Checks      []gates.Check `json:"checks,omitempty"`      // "not noticeably worse than what it replaces" when left out
	MinRequests int64         `json:"minRequests,omitempty"` // traffic needed before checks are trusted
	SoakSeconds int           `json:"soakSeconds,omitempty"` // wait after the stage before
	Approval    bool          `json:"approval,omitempty"`    // a person must approve
	Drill       bool          `json:"drill,omitempty"`       // drills run here
}

// Service is one independently released piece of software and its path. A
// name is enough where the platform has a path of its own: the rest has
// defaults.
type Service struct {
	Name      string      `json:"name"`
	Owner     string      `json:"owner,omitempty"`
	ReleaseOn string      `json:"releaseOn,omitempty"` // "push" (the default) or "manual"
	Path      []StageSpec `json:"path,omitempty"`      // the platform's path when left out
	// Stages names the stages of the platform's path the service goes
	// through, when not all of them. A service that keeps data runs on
	// stages that have one machine, and names those.
	Stages []string `json:"stages,omitempty"`
	Origin *Origin  `json:"origin,omitempty"` // the project it is built from, when a forge builds it
	// Port is the port of every machine the platform gave the service when
	// it was attached. Two services never share one, so both may listen on
	// 8080 inside their containers.
	Port  int        `json:"port,omitempty"`
	SLO   *Objective `json:"slo,omitempty"`   // what the service promises; measured on the last stage
	Drill *DrillSpec `json:"drill,omitempty"` // how to make a build misbehave on purpose
	// Host is the name the service's manifest asks to be reached by, and
	// Internal whether only from inside, given when it is attached so a
	// name another service holds, or a stage that can't keep it inside, is
	// refused then, not when a build is handed over. Neither is kept: each
	// build says what it is.
	Host     string `json:"host,omitempty"`
	Internal bool   `json:"internal,omitempty"`
}

// Origin is the forge project a service is built from. That project's
// pipelines may hand RAS versions of the service, and of no other.
type Origin struct {
	ID   string `json:"id"`   // the forge's own name for the project: what it is called can pass to another, this can't
	Path string `json:"path"` // what people call it, such as "platform/links"; only a label
}

// DrillSpec is how RAS makes a deliberately broken copy of the running
// build: the same build with these settings overridden.
type DrillSpec struct {
	Env map[string]string `json:"env"`
}

// Version is one immutable build. It arrives one of two ways: as an Artifact
// that RAS holds and uploads to each target itself, or as a Ref, the
// target's own name for a build something else uploaded.
type Version struct {
	Service  string            `json:"service"`
	Tag      string            `json:"tag"`
	Digest   string            `json:"digest,omitempty"`
	Commit   string            `json:"commit,omitempty"`
	Artifact string            `json:"artifact,omitempty"` // SHA-256 of the build RAS holds
	Ref      string            `json:"ref,omitempty"`      // the same name on every target; defaults to Tag
	Refs     map[string]string `json:"refs,omitempty"`     // by target: the name RAS got when it uploaded the build there
	Parts    map[string]string `json:"parts,omitempty"`    // what else was built with it, by name: a migration's image
	Listens  *Listens          `json:"listens,omitempty"`  // where it answers, as its manifest says; nil when its target was set up by hand
	Jobs     []Job             `json:"jobs,omitempty"`     // its parts that stages run to their end: a migration, a test
	Trial    *Trial            `json:"trial,omitempty"`    // the load test it asks for, and where
	Settings []Setting         `json:"settings,omitempty"` // the environment it runs with, as its manifest says
	// Needs names the services that must be live on a stage before this
	// version starts there, beside those whose address it takes.
	Needs []string `json:"needs,omitempty"`
	// Alias is another name the services built from the same project reach
	// it by, beside its own: the name their code already uses.
	Alias string `json:"alias,omitempty"`
	// OnRequest keeps the version from releasing when it is handed over:
	// it waits for a person, or an agent with a grant, to start it.
	OnRequest bool              `json:"onRequest,omitempty"`
	Command   []string          `json:"command,omitempty"` // what its image is started with, when not the image's own command
	Data      string            `json:"data,omitempty"`    // a folder inside its container that outlives every version
	Env       map[string]string `json:"env,omitempty"`     // settings overridden in this build; a drill's faults
	Drill     bool              `json:"drill,omitempty"`   // deliberately broken, to prove the path catches it
	PushedAt  time.Time         `json:"pushedAt"`
	PushedBy  string            `json:"pushedBy"`
}

// command is what the version's job of that name is started with, or nil
// for one that runs as its image says.
func (v Version) command(job string) []string {
	for _, j := range v.Jobs {
		if j.Name == job {
			return j.Command
		}
	}
	return nil
}

// Job is one of a version's parts that a stage runs to its end.
type Job struct {
	Name string `json:"name"`
	// Command is what the job's image is started with, when not its own
	// command: a job that is the service's own image, run another way.
	Command []string `json:"command,omitempty"`
	// After runs it once the stage has moved all its traffic: a test of
	// the new version. Otherwise it runs before any traffic moves: a
	// migration.
	After bool `json:"after,omitempty"`
	// On names the stages that run it. Every stage does when left out. A
	// load test belongs on staging and nowhere near production.
	On []string `json:"on,omitempty"`
	// Every makes it a job no release runs: each stage runs it against
	// the version that is live there, this many seconds apart.
	Every int `json:"every,omitempty"`
}

// Trial is the load test a version asks for: once a stage it names has
// moved all its traffic, the stage's target asks the new version for Path,
// Rate times a second for Seconds, and measures the answers. The release
// goes back when too many fail, or when the 95th percentile is slower
// than the version before by more than Slower percent.
type Trial struct {
	Path    string   `json:"path"`
	Rate    int      `json:"rate"`
	Seconds int      `json:"seconds"`
	On      []string `json:"on"`               // the stages that run it: load belongs where it can do no harm
	Slower  *int     `json:"slower,omitempty"` // percent the p95 may worsen against the version before; 50 when left out, and 0 means not at all
	Errors  *float64 `json:"errors,omitempty"` // percent of requests that may fail; 1 when left out, and 0 means none
}

// TrialRun is one load test of one version on one stage, and how it went.
type TrialRun struct {
	Release string          `json:"release"`
	Tag     string          `json:"tag"`
	Stage   string          `json:"stage"`
	At      time.Time       `json:"at"`
	Passed  bool            `json:"passed"`
	Measure driver.Measure  `json:"measure"`
	Before  *driver.Measure `json:"before,omitempty"` // the last version's that passed there, which it was held against
}

// runsOn reports whether the stage runs the job.
func (j Job) runsOn(stage string) bool {
	return len(j.On) == 0 || slices.Contains(j.On, stage)
}

// Listens is where a version answers, inside its container.
type Listens struct {
	Port     int    `json:"port,omitempty"`     // 0 for a version that answers on no port: a worker
	Health   string `json:"health,omitempty"`   // the path that answers over HTTP when it is healthy
	Expect   string `json:"expect,omitempty"`   // a text that page must show
	Public   bool   `json:"public,omitempty"`   // it is a way in from outside: port 80 of each machine
	Internal bool   `json:"internal,omitempty"` // it is reached by its name only from inside, never through the stage's edge
	Host     string `json:"host,omitempty"`     // its name under a stage's domain, when not the service's own
}

// named is whether the version is reached by a name on port 80.
func (l Listens) named() bool { return l.Public || l.Internal }

// name is what a public version is called under a stage's domain.
func (l Listens) name(service string) string {
	if l.Host != "" {
		return l.Host
	}
	return service
}

// Setting is one entry of a version's environment: a plain value, the
// address of what From names, or a secret the platform keeps.
type Setting struct {
	Name   string `json:"name"`
	Value  string `json:"value,omitempty"`
	From   string `json:"from,omitempty"`   // a service, or something a target provides: the setting is its address
	As     string `json:"as,omitempty"`     // the whole value when the address or secret is a part of it, with {address} or {secret} where it goes
	Secret string `json:"secret,omitempty"` // the name of a secret the target keeps; its value never reaches RAS
	// Generate lets the target make the secret when it isn't there yet.
	// Otherwise a person must have put it there.
	Generate bool `json:"generate,omitempty"`
}

// settingName is what an entry of a version's environment may be called.
var settingName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)

// Status is where a release stands.
type Status string

const (
	Progressing Status = "progressing"
	Paused      Status = "paused"
	RollingBack Status = "rolling-back"
	RolledBack  Status = "rolled-back"
	Completed   Status = "completed"
	Superseded  Status = "superseded"
)

// StageStatus is where one stage of a release stands.
type StageStatus string

const (
	StagePending     StageStatus = "pending"
	StageProgressing StageStatus = "progressing"
	StageCompleted   StageStatus = "completed"
	StageRolledBack  StageStatus = "rolled-back"
	StageHalted      StageStatus = "halted"
)

// Stage is one stage of a release: its spec, frozen when the release
// started, and how far it has got.
type Stage struct {
	StageSpec
	Status      StageStatus    `json:"status"`
	Previous    string         `json:"previous,omitempty"` // tag it replaces; empty on a first deploy
	AskedAt     time.Time      `json:"askedAt,omitzero"`   // when it stood ready and began to wait for approval
	ApprovedBy  string         `json:"approvedBy,omitempty"`
	SoakSkipped bool           `json:"soakSkipped,omitempty"`
	HoldSkipped bool           `json:"holdSkipped,omitempty"`
	Step        int            `json:"step"`
	Applied     bool           `json:"applied"` // the current step's split is on the target
	Since       time.Time      `json:"since,omitzero"`
	StartedAt   time.Time      `json:"startedAt,omitzero"`
	Passed      []time.Time    `json:"passed,omitempty"`   // when each step so far was passed, in order
	Results     []gates.Result `json:"results,omitempty"`  // the last verdict on this stage
	Trial       *TrialRun      `json:"trial,omitempty"`    // its load test, once it has ended
	Baseline    *driver.Sample `json:"baseline,omitempty"` // the old version's last numbers
	CompletedAt time.Time      `json:"completedAt,omitzero"`
}

// Release is one version of one service moving along its path.
type Release struct {
	ID           string    `json:"id"`
	Service      string    `json:"service"`
	Version      Version   `json:"version"`
	StartedBy    string    `json:"startedBy"`
	Reason       string    `json:"reason,omitempty"`
	Drill        bool      `json:"drill,omitempty"`
	Status       Status    `json:"status"`
	Cause        string    `json:"cause,omitempty"`   // why it paused or rolled back, in one short sentence
	Said         string    `json:"said,omitempty"`    // what the target or a job said when it failed, as it said it
	ByCheck      bool      `json:"byCheck,omitempty"` // a failed check rolled it back
	Missed       bool      `json:"missed,omitempty"`  // a drill whose broken build passed every check
	SupersededBy string    `json:"supersededBy,omitempty"`
	Guard        string    `json:"guard,omitempty"` // why every stage was planned with an approval
	Reviews      []Review  `json:"reviews,omitempty"`
	StartedAt    time.Time `json:"startedAt"`
	FinishedAt   time.Time `json:"finishedAt,omitzero"`
	Stages       []Stage   `json:"stages"`
}

// Review is what someone who looked at a release said about it.
type Review struct {
	By   string    `json:"by"`
	Go   bool      `json:"go"` // false is an objection
	Note string    `json:"note"`
	At   time.Time `json:"at"`
}

// current is the stage the release is on, or -1 when none is left.
func (r *Release) current() int {
	for i := range r.Stages {
		if s := r.Stages[i].Status; s == StagePending || s == StageProgressing {
			return i
		}
	}
	return -1
}

func (r *Release) isActive() bool {
	return r.Status == Progressing || r.Status == Paused || r.Status == RollingBack
}

// Proof records the last drill of a service's path.
type Proof struct {
	At      time.Time `json:"at"`
	Release string    `json:"release"`
	Caught  bool      `json:"caught"`
}

// withDefaults fills in what a service left out, so the least a service has
// to say is its name. One without a path takes the platform's. Applying it
// twice changes nothing.
func (s Service) withDefaults(platform []StageSpec, hasMeter func(target string) bool) Service {
	if s.ReleaseOn == "" {
		s.ReleaseOn = "push"
	}
	if len(s.Path) == 0 {
		s.Path = platform
		if len(s.Stages) > 0 {
			s.Path = nil
			for _, st := range platform {
				if slices.Contains(s.Stages, st.Name) {
					s.Path = append(s.Path, st)
				}
			}
		}
	}
	s.Path = slices.Clone(s.Path)
	for i := range s.Path {
		st := &s.Path[i]
		if len(st.Steps) == 0 {
			st.Steps = []Step{{Weight: 10, HoldSeconds: 300}, {Weight: 50, HoldSeconds: 300}, {Weight: 100, HoldSeconds: 300}}
		}
		switch {
		case st.Checks != nil:
		case hasMeter(st.Target):
			// Worse than what it replaces, by enough to matter. The floors keep
			// a jump between two tiny numbers from ending a healthy release.
			st.Checks = []gates.Check{
				{Metric: gates.ErrorRate, MaxIncreasePercent: 50, IgnoreBelow: 1},
				{Metric: gates.P95Latency, MaxIncreasePercent: 100, IgnoreBelow: 100},
			}
		default:
			st.Checks = []gates.Check{}
		}
	}
	return s
}

func (s Service) validate(hasDriver, hasMeter, runsJobs func(target string) bool) error {
	if s.Name == "" {
		return fmt.Errorf("a service needs a name")
	}
	if s.ReleaseOn != "push" && s.ReleaseOn != "manual" {
		return fmt.Errorf("service %s: releaseOn must be push or manual", s.Name)
	}
	if len(s.Path) == 0 {
		return fmt.Errorf("service %s: it names no path and the platform has none; give it one, or set path in RAS's settings to the stages every service takes", s.Name)
	}
	for _, st := range s.Path {
		where := fmt.Sprintf("service %s, stage %s", s.Name, st.Name)
		if st.Name == "" || !hasDriver(st.Target) {
			return fmt.Errorf("%s: needs a name and a target that exists (got %q)", where, st.Target)
		}
		last := 0
		for _, step := range st.Steps {
			if step.isJob() {
				switch {
				case !shortName.MatchString(step.Run) || step.Weight != 0 || step.HoldSeconds != 0:
					return fmt.Errorf("%s: a step that runs a job has only its name, such as {\"run\": \"migrate\"}", where)
				case !runsJobs(st.Target):
					return fmt.Errorf("%s: target %s can't run jobs, so the %s job can't run there", where, st.Target, step.Run)
				}
				continue
			}
			if step.Weight <= last || step.HoldSeconds < 0 {
				return fmt.Errorf("%s: step weights must rise and holds can't be negative", where)
			}
			if step.HoldSeconds == 0 && len(st.Checks) > 0 {
				return fmt.Errorf("%s: a step with checks needs a hold, so there is something to measure; give the %d%% step holdSeconds, or set checks to []", where, step.Weight)
			}
			last = step.Weight
		}
		if last != 100 {
			return fmt.Errorf("%s: the traffic steps must end at 100", where)
		}
		for _, c := range st.Checks {
			if err := c.Validate(); err != nil {
				return fmt.Errorf("%s: %w", where, err)
			}
		}
		if s.SLO != nil && (s.SLO.Availability <= 0 || s.SLO.Availability >= 100 || s.SLO.WindowDays < 0 || s.SLO.WindowDays > 90) {
			return fmt.Errorf("service %s: an SLO needs an availability between 0 and 100, such as 99.9, over at most 90 days", s.Name)
		}
		if len(st.Checks) > 0 && !hasMeter(st.Target) {
			return fmt.Errorf("%s: target %s can't read metrics yet, so it can't run checks; remove them or add an approval", where, st.Target)
		}
	}
	return nil
}

// plan turns a service's path into the stages of a release of v. A drill
// runs only where the path says drills run, or on the first stage. Each
// stage runs the version's own jobs that belong on it: those that come
// before traffic ahead of the stage's steps, and those that come after
// behind them.
func (s Service) plan(v Version) []Stage {
	specs := s.Path
	if v.Drill {
		specs = nil
		for _, st := range s.Path {
			if st.Drill {
				specs = append(specs, st)
			}
		}
		if specs == nil {
			specs = s.Path[:1]
		}
	}
	stages := make([]Stage, len(specs))
	for i, spec := range specs {
		if v.Drill {
			spec.Approval, spec.SoakSeconds = false, 0
		}
		var before, after []Step
		for _, job := range v.Jobs {
			switch {
			case !job.runsOn(spec.Name) || job.Every > 0:
			case job.After:
				after = append(after, Step{Run: job.Name})
			default:
				before = append(before, Step{Run: job.Name})
			}
		}
		var trial []Step
		if v.Trial != nil && slices.Contains(v.Trial.On, spec.Name) {
			trial = []Step{{Run: loadTest}}
		}
		spec.Steps = slices.Concat(before, spec.Steps, trial, after)
		stages[i] = Stage{StageSpec: spec, Status: StagePending}
	}
	return stages
}
