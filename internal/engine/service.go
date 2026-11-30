package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Jenish-1235/ras/internal/gates"
	"github.com/Jenish-1235/ras/internal/ledger"
	"github.com/Jenish-1235/ras/internal/policy"
	"github.com/Jenish-1235/ras/pkg/driver"
)

const (
	maxTag    = 64
	maxRef    = 1024
	maxReason = 500
	maxParts  = 8
	maxHealth = 200
	// A version's environment is bounded like every other input.
	maxSettings = 64
	maxValue    = 4096
	maxCommand  = 32
	// How close together and how far apart, in seconds, the runs of a
	// scheduled job may start.
	minEvery = 60
	maxEvery = 30 * 24 * 60 * 60
	// A load test is bounded: it runs on machines that serve real requests.
	maxTrialRate    = 500
	minTrialSeconds = 5
	maxTrialSeconds = 300
	// What a load test is held to when its version doesn't say.
	defaultSlower = 50
	defaultErrors = 1.0
	// A p95 this close to the one before is the same: small numbers jump
	// by half without anything having changed.
	trialNoise = 5.0
	// maxApplyFailures is how many times in a row a target may refuse a
	// forward step before the release pauses for a person.
	maxApplyFailures = 5
	defaultRequests  = 50
	// baselineWindow is how far back the old version is read before a stage starts.
	baselineWindow = time.Minute
	// applyTimeout is how long a target may take to reach a step before the
	// release pauses for a person.
	applyTimeout = 15 * time.Minute
	// jobTimeout is how long a job may take before the release pauses for a
	// person: longer than a target lets a job run (15 minutes on machines
	// and clusters) and pull its image.
	jobTimeout = 20 * time.Minute
	// waitTimeout is how long a release waits for something that may never
	// come before a person is told: traffic enough to judge a step once its
	// hold is over, a service it needs with nothing on its way, a rollback
	// that can't reach its target.
	waitTimeout = 15 * time.Minute
	// judgeEvery is the most often a target's metrics are read during a hold.
	// Metrics APIs are rate limited, and a limit hit while reading would also
	// block the call that rolls back.
	judgeEvery = 15 * time.Second
	maxTrend   = 120
)

// Ledger is where the engine records events and reads them back at startup.
type Ledger interface {
	Append(ledger.Event) (ledger.Event, error)
	Events() []ledger.Event
}

// Config is everything an engine is built from.
type Config struct {
	Services []Service   // the fixed ones; more are attached while it runs
	Path     []StageSpec // the platform's path: what a service that names none goes through
	// Machines are the machines the settings name. More join while RAS runs.
	Machines []Machine
	// Provides says where each target keeps what services share but RAS
	// doesn't release, by target and then by name: a database's address.
	Provides map[string]map[string]string
	Actors   []policy.Actor
	Ledger   Ledger
	Drivers  map[string]driver.Driver // by target
	Meters   map[string]driver.Meter  // by target; a target without one can't run checks
	Kinds    map[string]string        // by target: what sort of place it is, for display
	// Domains are the names public services are reached under, by target:
	// vote on staging.example.com is vote.staging.example.com. A target
	// with none has one way in, taken by every name.
	Domains map[string]string
	// Edged are the targets that name their edge, where the public way in
	// reaches the machines from: only there can a service be kept inside.
	Edged   map[string]bool
	Formats map[string]string // by target: the kind of build it takes, when RAS uploads builds there
	Builds  Builds            // where builds handed to RAS are kept; nil when it only takes refs
}

// Builds is where the builds handed to RAS are kept, named by their SHA-256.
type Builds interface {
	Has(sha256 string) bool
	Open(sha256 string) (io.ReadCloser, error)
}

// Engine runs releases. It is safe for concurrent use.
type Engine struct {
	mu       sync.Mutex
	cfg      Config
	services map[string]Service // every service, fixed and attached, with its gaps filled
	order    []string           // their names: the fixed ones, then the attached as they came
	names    map[string]string  // actor ID to display name
	state    *state
	events   []ledger.Event

	// What the last tick saw. Not recorded: it is rebuilt within one tick.
	latest   map[string][]gates.Result // in-flight check numbers, by release
	trouble  map[string]string         // why a release can't move right now, by release
	failures map[string]int            // forward steps refused in a row, by release
	applying map[string]time.Time      // when a target began moving to the current step, or running its job, by release
	waits    map[string]time.Time      // when a wait began, by what waits (waitKey); one ending with people told stays, marked told
	judged   map[string]time.Time      // when a release's metrics were last read
	trend    map[string][]Reading      // check numbers over time, by release
	health   map[string]Health         // how each service is doing against its promise
}

// New validates the configuration and rebuilds state from the ledger.
func New(cfg Config) (*Engine, error) {
	e := &Engine{
		cfg:      cfg,
		services: map[string]Service{},
		names:    map[string]string{System: "RAS"},
		latest:   map[string][]gates.Result{},
		trouble:  map[string]string{},
		failures: map[string]int{},
		applying: map[string]time.Time{},
		waits:    map[string]time.Time{},
		judged:   map[string]time.Time{},
		trend:    map[string][]Reading{},
		health:   map[string]Health{},
	}
	for _, s := range cfg.Services {
		if _, dup := e.services[s.Name]; dup {
			return nil, fmt.Errorf("service %s is defined twice", s.Name)
		}
		if err := e.take(s); err != nil {
			return nil, err
		}
	}
	for _, a := range cfg.Actors {
		e.names[a.ID] = a.Name
	}
	e.events = cfg.Ledger.Events()
	state, err := fold(e.events)
	if err != nil {
		return nil, fmt.Errorf("replay the ledger: %w", err)
	}
	for _, s := range state.attached {
		if _, dup := e.services[s.Name]; dup {
			return nil, fmt.Errorf("service %s was attached while RAS ran and is now in its settings as well; take it out of the settings", s.Name)
		}
		if err := e.take(s); err != nil {
			return nil, fmt.Errorf("a service attached earlier can't run with these settings: %w", err)
		}
	}
	e.state = state
	return e, nil
}

// Adopt records that a version already runs on every stage of a service's
// path, without deploying anything. It is how a service that was released
// some other way comes under RAS: without it, the next release would look
// like a first deploy and skip the canary.
func (e *Engine) Adopt(actor policy.Actor, v Version, now time.Time) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	svc, ok := e.services[v.Service]
	if !ok {
		return notFound("There's no service %q.", v.Service)
	}
	if err := e.allow(actor, policy.Adopt, v.Service, "", now); err != nil {
		return err
	}
	if v.Tag == "" || len(v.Tag) > maxTag || len(v.Ref) > maxRef || len(v.Commit) > 64 || len(v.Artifact) > 64 {
		return invalid("A version needs a tag of at most %d characters.", maxTag)
	}
	v.Refs, v.Env, v.Drill = nil, nil, false // RAS's own to set, never a caller's
	if _, exists := e.state.version(v.Service, v.Tag); exists {
		return invalid("%s %s was already pushed.", v.Service, v.Tag)
	}
	// An adopted version runs its scheduled jobs and is what later
	// releases fall back to, so it is held to what any version is.
	if err := e.wellFormed(v, svc); err != nil {
		return err
	}
	for _, r := range e.state.releases {
		if r.Service == v.Service && r.isActive() {
			return invalid("%s has a release under way. Adopt a version when nothing is moving.", v.Service)
		}
	}
	v.PushedAt, v.PushedBy = now, actor.ID
	var targets, names []string
	for _, st := range svc.Path {
		targets, names = append(targets, st.Target), append(names, st.Name)
	}
	summary := fmt.Sprintf("%s told RAS that %s %s already runs on %s. Nothing was deployed.", actor.Name, v.Service, v.Tag, strings.Join(names, " and "))
	return e.emit(now, evAdopted, actor.ID, v.Service, "", summary, payload{Version: &v, Targets: targets})
}

// StartRelease begins releasing a pushed version along its service's path.
func (e *Engine) StartRelease(actor policy.Actor, service, tag, reason string, now time.Time) (*Release, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	svc, ok := e.services[service]
	if !ok {
		return nil, notFound("There's no service %q.", service)
	}
	if err := e.allow(actor, policy.ReleaseStart, service, reason, now); err != nil {
		return nil, err
	}
	v, ok := e.state.version(service, tag)
	if !ok {
		return nil, notFound("%s has no version %q. CI pushes versions with `ras version push`.", service, tag)
	}
	if v.Drill {
		return nil, invalid("%s is a drill build. It can only run as a drill.", tag)
	}
	if len(reason) > maxReason {
		return nil, invalid("Keep the reason under %d characters.", maxReason)
	}
	return e.start(actor, svc, v, strings.TrimSpace(reason), now)
}

// start plans and records a release. A release already under way for the
// same service is superseded: the newest version wins.
func (e *Engine) start(actor policy.Actor, svc Service, v Version, reason string, now time.Time) (*Release, error) {
	id := fmt.Sprintf("r-%04d", len(e.state.releases)+1)
	for _, old := range e.state.releases {
		if old.Service != svc.Name || (old.Status != Progressing && old.Status != Paused) {
			continue
		}
		summary := fmt.Sprintf("%s was replaced by %s before it finished. Stages it had completed keep %s.", old.Version.Tag, v.Tag, old.Version.Tag)
		if err := e.emit(now, evSuperseded, System, svc.Name, old.ID, summary, payload{By: id}); err != nil {
			return nil, err
		}
	}

	delete(e.trend, id)
	r := &Release{
		ID: id, Service: svc.Name, Version: v, StartedBy: actor.ID, Reason: reason,
		Drill: v.Drill, Status: Progressing, StartedAt: now, Stages: svc.plan(v),
	}
	// A service that has broken its promise to users has no room for a bad
	// release, so every stage waits for a person. Decided once, here, and
	// recorded with the plan, so a replay sees the same release.
	if h := e.health[svc.Name]; h.State == Spent && !v.Drill {
		r.Guard = h.Sentence + " Every stage needs a person's approval."
		for i := range r.Stages {
			r.Stages[i].Approval = true
		}
	}
	summary := fmt.Sprintf("%s started %s %s in %s.", actor.Name, svc.Name, v.Tag, plural(len(r.Stages), "stage"))
	switch {
	case v.Drill:
		summary = fmt.Sprintf("Drill: releasing a deliberately broken build of %s to prove %s catches it.", svc.Name, r.Stages[0].Name)
	case reason != "":
		summary = fmt.Sprintf("%s started %s %s: %s", actor.Name, svc.Name, v.Tag, reason)
	case actor.Kind == policy.CI:
		summary = fmt.Sprintf("%s releases on push, so %s started in %s.", svc.Name, v.Tag, plural(len(r.Stages), "stage"))
	}
	if r.Guard != "" {
		summary += " " + r.Guard
	}
	if err := e.emit(now, evReleaseStarted, actor.ID, svc.Name, id, summary, payload{Release: r}); err != nil {
		return nil, err
	}
	// A copy: the caller reads it after the lock is gone, while ticks go on
	// changing the release itself.
	started := *e.state.release(id)
	started.Stages = slices.Clone(started.Stages)
	return &started, nil
}

// Approve lets the stage that is waiting for a person begin.
func (e *Engine) Approve(actor policy.Actor, id string, now time.Time) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	r, st, i, err := e.waiting(actor, policy.Approve, id, "", now)
	if err != nil {
		return err
	}
	if r.Status != Progressing || st == nil || st.Status != StagePending || !st.Approval || st.ApprovedBy != "" {
		return invalid("Nothing in %s is waiting for approval.", id)
	}
	summary := fmt.Sprintf("%s approved %s for %s %s.", actor.Name, st.Name, r.Service, r.Version.Tag)
	return e.emit(now, evGateApproved, actor.ID, r.Service, id, summary, payload{Stage: i})
}

// Pause holds a release where it is. Traffic stays as it is.
func (e *Engine) Pause(actor policy.Actor, id, reason string, now time.Time) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	r, _, _, err := e.waiting(actor, policy.Pause, id, reason, now)
	if err != nil {
		return err
	}
	if r.Status != Progressing {
		return invalid("Only a release under way can be paused. %s is %s.", id, r.Status)
	}
	cause := sentence(fmt.Sprintf("Paused by %s", actor.Name), reason)
	return e.emit(now, evPaused, actor.ID, r.Service, id, cause+" Traffic stays where it is.", payload{Cause: cause})
}

// Resume continues a paused release from the step it stopped at.
func (e *Engine) Resume(actor policy.Actor, id, reason string, now time.Time) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	r, _, _, err := e.waiting(actor, policy.Resume, id, reason, now)
	if err != nil {
		return err
	}
	if r.Status != Paused {
		return invalid("%s isn't paused.", id)
	}
	e.failures[id] = 0
	delete(e.applying, id) // a target that was still getting there is given its full time again
	e.forgetWaits(id)
	return e.emit(now, evResumed, actor.ID, r.Service, id, sentence(fmt.Sprintf("Resumed by %s", actor.Name), reason), payload{})
}

// Rollback sends every stage that ran this release back to what ran before.
func (e *Engine) Rollback(actor policy.Actor, id, reason string, now time.Time) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	r, _, _, err := e.waiting(actor, policy.Rollback, id, reason, now)
	if err != nil {
		return err
	}
	if r.Status != Progressing && r.Status != Paused {
		return invalid("Only a release under way can be rolled back. %s is %s.", id, r.Status)
	}
	cause := sentence(fmt.Sprintf("Rolled back by %s", actor.Name), reason)
	return e.emit(now, evRollbackStarted, actor.ID, r.Service, id, cause, payload{Cause: cause})
}

// SkipWait ends the current soak or hold early. Checks still decide: a
// failing check rolls back a skipped hold like any other.
func (e *Engine) SkipWait(actor policy.Actor, id, reason string, now time.Time) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	r, st, i, err := e.waiting(actor, policy.SkipWait, id, reason, now)
	if err != nil {
		return err
	}
	if strings.TrimSpace(reason) == "" {
		return invalid("Say why the wait can end early. It's recorded with the release.")
	}
	soaking := st != nil && st.Status == StagePending && soakLeft(r, i, now) > 0
	holding := st != nil && st.Status == StageProgressing && st.Applied
	if r.Status != Progressing || (!soaking && !holding) {
		return invalid("Nothing in %s is waiting right now.", id)
	}
	what := fmt.Sprintf("the hold at %d%% on %s", st.Steps[st.Step].Weight, st.Name)
	if soaking {
		what = fmt.Sprintf("the soak before %s", st.Name)
	}
	summary := fmt.Sprintf("%s ended %s early: %s", actor.Name, what, strings.TrimSpace(reason))
	return e.emit(now, evWaitSkipped, actor.ID, r.Service, id, summary, payload{Stage: i})
}

// Grant lets an agent act on some services until the grant expires.
func (e *Engine) Grant(actor policy.Actor, g policy.Grant, now time.Time) (policy.Grant, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	if err := e.allow(actor, policy.GrantCreate, "", "", now); err != nil {
		return policy.Grant{}, err
	}
	if err := g.Validate(now); err != nil {
		return policy.Grant{}, invalid("%s.", capitalize(err.Error()))
	}
	if kind := e.kind(g.Agent); kind != policy.Agent {
		return policy.Grant{}, invalid("%q isn't an agent RAS knows.", g.Agent)
	}
	// A grant to attach names services that don't exist yet.
	attaches := slices.Contains(g.Actions, policy.Attach)
	for _, s := range g.Services {
		if _, ok := e.services[s]; !ok && s != "*" && (!attaches || !shortName.MatchString(s)) {
			return policy.Grant{}, invalid("There's no service %q.", s)
		}
	}
	g.ID, g.By, g.Created = fmt.Sprintf("g-%04d", len(e.events)+1), actor.ID, now
	until := "until " + g.Expires.UTC().Format("2 Jan 15:04 UTC")
	if g.Expires.IsZero() {
		until = "until someone takes it back"
	}
	summary := fmt.Sprintf("%s let %s %s on %s %s.", actor.Name, e.names[g.Agent], joinActions(g.Actions), strings.Join(g.Services, ", "), until)
	return g, e.emit(now, evGrantCreated, actor.ID, "", "", summary, payload{Grant: &g})
}

// Revoke ends a grant now.
func (e *Engine) Revoke(actor policy.Actor, grantID string, now time.Time) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	if err := e.allow(actor, policy.GrantRevoke, "", "", now); err != nil {
		return err
	}
	for _, g := range e.state.grants {
		if g.ID == grantID {
			summary := fmt.Sprintf("%s took back %s's grant on %s.", actor.Name, e.names[g.Agent], strings.Join(g.Services, ", "))
			return e.emit(now, evGrantRevoked, actor.ID, "", "", summary, payload{GrantID: grantID})
		}
	}
	return notFound("There's no grant %q.", grantID)
}

// waiting finds a release and its current stage, and checks the actor may
// take the action on it.
func (e *Engine) waiting(actor policy.Actor, action policy.Action, id, reason string, now time.Time) (*Release, *Stage, int, error) {
	r := e.state.release(id)
	if r == nil {
		return nil, nil, 0, notFound("There's no release %q.", id)
	}
	if len(reason) > maxReason {
		return nil, nil, 0, invalid("Keep the reason under %d characters.", maxReason)
	}
	if err := e.allow(actor, action, r.Service, reason, now); err != nil {
		return nil, nil, 0, err
	}
	i := r.current()
	if i < 0 {
		return r, nil, 0, nil
	}
	return r, &r.Stages[i], i, nil
}

// Retire takes a service down: every target on its path is told to run
// nothing, and none of it counts as live any more. It is how a service
// leaves, and how its stages are cleared before they are used afresh. What
// its jobs changed, such as a database, is left as it is.
//
// A target is recorded as stopped once it has been told. Hosts stop within
// a second or two of that; retiring again tells them again.
func (e *Engine) Retire(ctx context.Context, actor policy.Actor, service, reason string, now time.Time) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	svc, ok := e.services[service]
	if !ok {
		return notFound("There's no service %q.", service)
	}
	if err := e.allow(actor, policy.Retire, service, reason, now); err != nil {
		return err
	}
	if reason = strings.TrimSpace(reason); reason == "" || len(reason) > maxReason {
		return invalid("Say why %s is being retired, in at most %d characters. It's recorded.", service, maxReason)
	}
	for _, r := range e.state.releases {
		if r.Service == service && r.isActive() {
			return invalid("%s has a release under way. Roll it back, or let it finish, then retire.", service)
		}
	}

	var stopped, kept []string
	for _, st := range svc.Path {
		if slices.Contains(stopped, st.Target) {
			continue
		}
		var pending *driver.Pending
		var keeps *driver.Kept
		switch err := e.cfg.Drivers[st.Target].Apply(ctx, driver.Workload{Target: st.Target, Service: service}, driver.Split{}); {
		case err == nil || errors.As(err, &pending):
			stopped = append(stopped, st.Target)
		case errors.As(err, &keeps):
			kept = append(kept, fmt.Sprintf("%s (%s)", st.Name, keeps.Detail))
		default:
			return invalid("Can't reach %s to stop %s there: %v. Nothing was recorded. Try again.", st.Target, service, err)
		}
	}
	summary := fmt.Sprintf("%s retired %s: %s", actor.Name, service, reason)
	if len(kept) > 0 {
		summary += fmt.Sprintf(" It keeps running on %s.", strings.Join(kept, " and "))
	}
	return e.emit(now, evRetired, actor.ID, service, "", summary, payload{Targets: stopped})
}

// allow asks policy, and records a refusal so it is never silent.
func (e *Engine) allow(actor policy.Actor, action policy.Action, service, reason string, now time.Time) error {
	err := policy.Decide(policy.Request{Actor: actor, Action: action, Service: service, Reason: reason}, e.state.grants, now)
	if err == nil {
		return nil
	}
	on := ""
	if service != "" {
		on = " on " + service
	}
	summary := fmt.Sprintf("%s asked to %s%s and was refused: %s.", actor.Name, action.Phrase(), on, err)
	if recordErr := e.emit(now, evDenied, actor.ID, service, "", summary, payload{Action: action}); recordErr != nil {
		return recordErr
	}
	return &Error{Kind: Denied, Msg: capitalize(err.Error()) + "."}
}

// emit writes one event and applies it. State never changes any other way.
func (e *Engine) emit(now time.Time, typ, actor, service, release, summary string, p payload) error {
	data, err := json.Marshal(p)
	if err != nil {
		return fmt.Errorf("encode %s: %w", typ, err)
	}
	event, err := e.cfg.Ledger.Append(ledger.Event{
		At: now, Type: typ, Actor: actor, Service: service, Release: release, Summary: summary, Data: data,
	})
	if err != nil {
		// A tick has nobody to return this to, so the release says it.
		if release != "" {
			e.trouble[release] = fmt.Sprintf("RAS can't write its ledger, so nothing moves until it can: %v.", err)
		}
		return fmt.Errorf("record %s: %w", typ, err)
	}
	e.events = append(e.events, event)
	return e.state.apply(event)
}

func (e *Engine) kind(actorID string) policy.Kind {
	for _, a := range e.cfg.Actors {
		if a.ID == actorID {
			return a.Kind
		}
	}
	return ""
}

// soakLeft is how long stage i must still wait after the stage before it.
func soakLeft(r *Release, i int, now time.Time) time.Duration {
	st := r.Stages[i]
	if i == 0 || st.SoakSkipped || st.SoakSeconds == 0 {
		return 0
	}
	ready := r.Stages[i-1].CompletedAt.Add(time.Duration(st.SoakSeconds) * time.Second)
	return max(ready.Sub(now), 0)
}

func sentence(what, reason string) string {
	if reason = strings.TrimSpace(reason); reason != "" {
		return what + ": " + strings.TrimSuffix(reason, ".") + "."
	}
	return what + "."
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

func joinActions(actions []policy.Action) string {
	words := make([]string, len(actions))
	for i, a := range actions {
		words[i] = a.Phrase()
	}
	return strings.Join(words, ", ")
}
