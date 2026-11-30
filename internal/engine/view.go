package engine

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/Jenish-1235/ras/internal/gates"
	"github.com/Jenish-1235/ras/internal/ledger"
	"github.com/Jenish-1235/ras/internal/policy"
	"github.com/Jenish-1235/ras/pkg/driver"
)

// View is everything a surface shows, as of one moment.
type View struct {
	At       time.Time         `json:"at"`
	Past     bool              `json:"past"` // a replayed moment, not now
	Headline string            `json:"headline"`
	Me       policy.Actor      `json:"me"`
	Services []ServiceView     `json:"services"`
	Releases []ReleaseView     `json:"releases"` // newest first
	Agents   []AgentView       `json:"agents"`
	Targets  []TargetView      `json:"targets"`
	Names    map[string]string `json:"names"`  // actor ID to display name
	Actors   []policy.Actor    `json:"actors"` // everyone RAS knows, for telling people from agents
	// Acted and Denied count what each actor wrote into the ledger: the
	// changes it made and the requests it was refused. They name everyone
	// who ever acted, RAS itself and machines among them.
	Acted  map[string]int `json:"acted"`
	Denied map[string]int `json:"denied"`
	First  time.Time      `json:"first,omitzero"` // the ledger's first event
	Events int            `json:"events"`
}

// maxTrialsShown is how many of a service's load tests a view carries.
const maxTrialsShown = 40

// ServiceView is a service, what runs on each stage, and what is waiting.
type ServiceView struct {
	Service
	Live    []string `json:"live"`              // tag on each stage of the path; "" when nothing runs
	Latest  string   `json:"latest,omitempty"`  // newest pushed version
	Commit  string   `json:"commit,omitempty"`  // the commit that version was built from, when it said
	Waiting string   `json:"waiting,omitempty"` // newest version, when nobody has released it
	Active  string   `json:"active,omitempty"`  // release under way
	Proof   *Proof   `json:"proof,omitempty"`   // last drill; nil when the path is untested
	Health  *Health  `json:"health,omitempty"`  // how it is doing against its promise; nil until measured
	// Trials are its load tests, oldest first: how each version answered
	// under the same load, release after release.
	Trials []TrialRun `json:"trials,omitempty"`
}

// ReleaseView is a release with its explanation and what the viewer may do.
type ReleaseView struct {
	Release
	Explanation Explanation     `json:"explanation"`
	Actions     []policy.Action `json:"actions"`
	Steps       [][]StepView    `json:"steps"`             // by stage: its steps in order, each with its state
	Reading     []gates.Result  `json:"reading,omitempty"` // check numbers for the step in flight
	Trend       []Reading       `json:"trend,omitempty"`   // those numbers over time
}

// Reading is the check numbers of a release at one moment.
type Reading struct {
	At      time.Time      `json:"at"`
	Stage   int            `json:"stage"`
	Weight  int            `json:"weight"`
	Results []gates.Result `json:"results"`
}

// TargetView is a place code runs and, when it is made of hosts, each host
// with the version tag it runs.
type TargetView struct {
	Name  string        `json:"name"`
	Kind  string        `json:"kind"`
	Hosts []driver.Host `json:"hosts,omitempty"`
}

// AgentView is an agent, what it may do, and how it has behaved.
type AgentView struct {
	policy.Actor
	Grants []policy.Grant `json:"grants"`
	Acted  int            `json:"acted"`
	Denied int            `json:"denied"`
}

// Snapshot describes the system for actor. With at set, it describes the
// moment at instead of now, by replaying the ledger up to it.
func (e *Engine) Snapshot(actor policy.Actor, now time.Time, at *time.Time) (View, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	s, events := e.state, e.events
	if at != nil {
		cut, _ := slices.BinarySearchFunc(events, *at, func(ev ledger.Event, t time.Time) int {
			if ev.At.After(t) {
				return 1
			}
			return -1
		})
		events = events[:cut]
		past, err := fold(events)
		if err != nil {
			return View{}, fmt.Errorf("replay the ledger: %w", err)
		}
		s, now = past, *at
	}

	// The lists start empty, not nil, so a RAS with nothing yet sends []:
	// the screen reads them as lists and can't draw null.
	v := View{At: now, Past: at != nil, Me: actor, Names: e.names, Actors: e.cfg.Actors, Events: len(events), Acted: maps.Clone(s.acted), Denied: maps.Clone(s.denied),
		Services: []ServiceView{}, Releases: []ReleaseView{}, Agents: []AgentView{}}
	if len(e.events) > 0 {
		v.First = e.events[0].At
	}
	active := map[string]string{}
	for i := len(s.releases) - 1; i >= 0; i-- {
		r := s.releases[i]
		rv := ReleaseView{Release: *r, Explanation: e.explain(s, r, now), Actions: []policy.Action{}, Steps: sheet(r)}
		rv.Stages = slices.Clone(r.Stages)
		if at == nil {
			rv.Actions = e.actions(actor, r, rv.Explanation, now)
			rv.Reading = e.latest[r.ID]
			rv.Trend = e.trend[r.ID]
		}
		if r.isActive() {
			active[r.Service] = r.ID
		}
		v.Releases = append(v.Releases, rv)
	}
	for _, svc := range e.inOrder() {
		// A retired service is gone: what it did stays in the releases
		// and the ledger, and it comes back when it is worked on again.
		if s.retired[svc.Name] {
			continue
		}
		sv := ServiceView{Service: svc, Active: active[svc.Name]}
		for _, st := range svc.Path {
			sv.Live = append(sv.Live, s.live[driver.Workload{Target: st.Target, Service: svc.Name}])
		}
		for _, ver := range s.versions[svc.Name] {
			if !ver.Drill {
				sv.Latest, sv.Commit = ver.Tag, ver.Commit
			}
		}
		if sv.Latest != "" && sv.Active == "" && sv.Live[len(sv.Live)-1] != sv.Latest && !released(s, svc.Name, sv.Latest) {
			sv.Waiting = sv.Latest
		}
		if proof, ok := s.proof[svc.Name]; ok {
			sv.Proof = &proof
		}
		// The last of its load tests are enough to see where it is heading.
		if runs := s.trials[svc.Name]; len(runs) > 0 {
			sv.Trials = runs[max(0, len(runs)-maxTrialsShown):]
		}
		if health, ok := e.health[svc.Name]; ok && at == nil {
			sv.Health = &health
		}
		v.Services = append(v.Services, sv)
	}
	for _, a := range e.cfg.Actors {
		if a.Kind != policy.Agent {
			continue
		}
		av := AgentView{Actor: a, Grants: []policy.Grant{}, Acted: s.acted[a.ID], Denied: s.denied[a.ID]}
		for _, g := range s.grants {
			if g.Agent == a.ID && g.Live(now) {
				av.Grants = append(av.Grants, g)
			}
		}
		v.Agents = append(v.Agents, av)
	}
	if at == nil {
		v.Targets = e.targets()
	}
	v.Headline = headline(v)
	return v, nil
}

// targets lists every target, and for targets made of hosts what each host
// runs, with the target's own version names turned back into tags.
func (e *Engine) targets() []TargetView {
	tags := map[string]string{}
	for _, versions := range e.state.versions {
		for _, v := range versions {
			if v.Ref != "" {
				tags[v.Ref] = v.Tag
			}
			for _, ref := range v.Refs {
				tags[ref] = v.Tag
			}
		}
	}
	names := make([]string, 0, len(e.cfg.Drivers))
	for name := range e.cfg.Drivers {
		names = append(names, name)
	}
	slices.Sort(names)
	out := make([]TargetView, 0, len(names))
	for _, name := range names {
		t := TargetView{Name: name, Kind: e.cfg.Kinds[name]}
		if inventory, ok := e.cfg.Drivers[name].(driver.Inventory); ok {
			t.Hosts = inventory.Hosts()
			for _, h := range t.Hosts {
				for service, running := range h.Services {
					if tag, known := tags[running.Version]; known {
						running.Version = tag
						h.Services[service] = running
					}
				}
			}
		}
		out = append(out, t)
	}
	return out
}

// Reassert tells every target the split it should be serving, from what the
// ledger says. The caller runs it once at startup: a target that keeps its
// orders in memory, or that drifted while RAS was down, is put right.
func (e *Engine) Reassert(ctx context.Context) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	splits := map[driver.Workload]driver.Split{}
	for workload, tag := range e.state.live {
		splits[workload] = e.whole(workload.Service, tag, workload.Target)
	}
	// A stage under way says what its target runs, a first one included:
	// nothing is live there yet, and the target may remember nothing.
	for _, r := range e.state.releases {
		if i := r.current(); (r.Status == Progressing || r.Status == Paused) && i >= 0 {
			if st := &r.Stages[i]; st.Status == StageProgressing && st.weight() > 0 {
				splits[driver.Workload{Target: st.Target, Service: r.Service}] = e.split(r, st, st.weight())
			}
		}
	}
	var problems []error
	for workload, split := range splits {
		target, ok := e.cfg.Drivers[workload.Target]
		if !ok {
			continue // a target that was removed from the settings
		}
		var pending *driver.Pending
		if err := target.Apply(ctx, workload, split); err != nil && !errors.As(err, &pending) {
			problems = append(problems, fmt.Errorf("%s on %s: %w", workload.Service, workload.Target, err))
		}
	}
	return errors.Join(problems...)
}

// released reports whether any release of this version was ever started.
func released(s *state, service, tag string) bool {
	for _, r := range s.releases {
		if r.Service == service && r.Version.Tag == tag {
			return true
		}
	}
	return false
}

// actions lists what actor may do to a release right now. Policy is asked
// without recording anything: looking is not asking.
func (e *Engine) actions(actor policy.Actor, r *Release, x Explanation, now time.Time) []policy.Action {
	var possible []policy.Action
	switch r.Status {
	case Progressing:
		if x.Needs == "approval" {
			possible = append(possible, policy.Approve)
		}
		if !x.NextAt.IsZero() {
			possible = append(possible, policy.SkipWait)
		}
		possible = append(possible, policy.Pause, policy.Rollback)
	case Paused:
		possible = append(possible, policy.Resume, policy.Rollback)
	}
	allowed := []policy.Action{}
	for _, action := range possible {
		req := policy.Request{Actor: actor, Action: action, Service: r.Service, Reason: "asked"}
		if policy.Decide(req, e.state.grants, now) == nil {
			allowed = append(allowed, action)
		}
	}
	return allowed
}

// headline answers "what's going on?" in one sentence.
func headline(v View) string {
	var flying []ReleaseView
	for _, r := range v.Releases {
		if r.Explanation.Needs == "approval" {
			return fmt.Sprintf("%s %s is waiting for approval.", r.Service, r.Version.Tag)
		}
		if r.isActive() {
			flying = append(flying, r)
		}
	}
	switch len(flying) {
	case 0:
	case 1:
		r := flying[0]
		if r.Status == Paused {
			return fmt.Sprintf("%s %s is paused.", r.Service, r.Version.Tag)
		}
		if r.Drill {
			return fmt.Sprintf("A drill is running on %s.", r.Service)
		}
		return fmt.Sprintf("%s %s is rolling out.", r.Service, r.Version.Tag)
	default:
		return fmt.Sprintf("%d releases are under way.", len(flying))
	}
	for _, s := range v.Services {
		if s.Health != nil && (s.Health.State == Spent || s.Health.State == Burning) {
			return fmt.Sprintf("%s is %s.", s.Name, map[string]string{Spent: "out of error budget", Burning: "burning its error budget"}[s.Health.State])
		}
	}
	for _, s := range v.Services {
		if s.Waiting != "" {
			return fmt.Sprintf("All quiet. %s %s is built and waiting to be released.", s.Name, s.Waiting)
		}
	}
	return fmt.Sprintf("All quiet. %s, each on its latest version.", plural(len(v.Services), "service"))
}

// Events returns the newest events first, at most limit of them: all of
// them, or only those of one release, or only those one actor caused. at,
// when given, leaves out what was recorded after that moment. Anyone may
// read what happened; only who may read the whole ledger gets what each
// event holds beyond its sentence.
func (e *Engine) Events(reader policy.Actor, release, actor string, limit int, at *time.Time) []ledger.Event {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := e.history(release, actor, limit, at)
	// Reading the whole ledger is never granted, so no grant and no
	// moment can change the answer.
	if policy.Decide(policy.Request{Actor: reader, Action: policy.LedgerRead}, nil, time.Time{}) != nil {
		for i := range out {
			out[i].Data = nil
		}
	}
	return out
}

// history is Events for the engine's own use. The caller holds mu.
func (e *Engine) history(release, actor string, limit int, at *time.Time) []ledger.Event {
	out := []ledger.Event{}
	for i := len(e.events) - 1; i >= 0 && len(out) < limit; i-- {
		ev := e.events[i]
		if (release != "" && ev.Release != release) || (actor != "" && ev.Actor != actor) || (at != nil && ev.At.After(*at)) {
			continue
		}
		out = append(out, ev)
	}
	return out
}

// news is what people are told about as it happens: the moments of a
// release someone may have to act on, how it ended, and a scheduled job
// that failed. A rollback that can't get through and a scheduled job that
// doesn't end are told once each.
var news = []string{evReleaseStarted, evGateWaiting, evPaused, evRollbackStarted, evRollbackStuck, evRolledBack, evCompleted, evJobFailed, evJobStuck}

// News returns the events recorded after the one numbered after that
// people are told about, oldest first.
func (e *Engine) News(after int64) []ledger.Event {
	e.mu.Lock()
	defer e.mu.Unlock()

	var out []ledger.Event
	for i := len(e.events) - 1; i >= 0 && e.events[i].Seq > after; i-- {
		if slices.Contains(news, e.events[i].Type) {
			out = append(out, e.events[i])
		}
	}
	slices.Reverse(out)
	return out
}

// Ledger returns every event recorded, oldest first: all that RAS knows,
// and all a second RAS needs to know the same. Only a person may have it,
// and a refusal is recorded.
func (e *Engine) Ledger(actor policy.Actor, now time.Time) ([]ledger.Event, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.allow(actor, policy.LedgerRead, "", "", now); err != nil {
		return nil, err
	}
	return slices.Clone(e.events), nil
}

// Recorded returns the number of the last event recorded, or 0.
func (e *Engine) Recorded() int64 {
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.events) == 0 {
		return 0
	}
	return e.events[len(e.events)-1].Seq
}

// VerifyLedger checks that no recorded event was changed or removed.
func (e *Engine) VerifyLedger() (int, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.events), ledger.Verify(e.events)
}
