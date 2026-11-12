package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/Jenish-1235/ras/internal/ledger"
	"github.com/Jenish-1235/ras/internal/policy"
	"github.com/Jenish-1235/ras/pkg/driver"
)

// Rehearsal is a release played out ahead of time, twice: once with a
// healthy version and once with a broken one.
type Rehearsal struct {
	Service string `json:"service"`
	Version string `json:"version"`
	Healthy Run    `json:"healthy"`
	Broken  Run    `json:"broken"`
}

// Run is how one rehearsed release went.
type Run struct {
	Outcome   Status  `json:"outcome"`
	Seconds   int     `json:"seconds"`
	Approvals int     `json:"approvals"` // times a person has to act
	Answer    string  `json:"answer"`    // the run in one sentence
	Exposure  float64 `json:"exposure"`  // minutes of full traffic the new version served
	Lines     []Line  `json:"lines"`
}

// Line is one thing that happened in a rehearsed release.
type Line struct {
	AtSeconds int    `json:"atSeconds"`
	Text      string `json:"text"`
}

// Rehearse plays a release of tag through the real engine on a copy of the
// ledger, with a clock that jumps and targets that only pretend. Nothing is
// recorded and no target is touched. An empty tag means the newest version.
func (e *Engine) Rehearse(ctx context.Context, service, tag string, now time.Time) (Rehearsal, error) {
	e.mu.Lock()
	svc, ok := e.services[service]
	events := append([]ledger.Event(nil), e.events...)
	if tag == "" {
		for _, v := range e.state.versions[service] {
			if !v.Drill {
				tag = v.Tag
			}
		}
	}
	version, found := e.state.version(service, tag)
	// A version that already runs somewhere can't be compared with itself, so
	// what is rehearsed is the build that would come after it.
	for _, st := range svc.Path {
		if ok && found && e.state.live[driver.Workload{Target: st.Target, Service: service}] == tag {
			version = Version{Service: service, Tag: "the next build", Ref: "rehearsal:next"}
		}
	}
	e.mu.Unlock()

	if !ok {
		return Rehearsal{}, notFound("There's no service %q.", service)
	}
	if !found || version.Drill {
		return Rehearsal{}, notFound("%s has no version %q to rehearse.", service, tag)
	}

	out := Rehearsal{Service: service, Version: tag}
	var err error
	if out.Healthy, err = e.rehearse(ctx, svc, version, events, now, false); err != nil {
		return Rehearsal{}, err
	}
	if out.Broken, err = e.rehearse(ctx, svc, version, events, now, true); err != nil {
		return Rehearsal{}, err
	}
	return out, nil
}

func (e *Engine) rehearse(ctx context.Context, svc Service, v Version, events []ledger.Event, now time.Time, broken bool) (Run, error) {
	// The broken run reports bad numbers for the rehearsed version, whatever
	// name a target knows it by.
	stage := pretend{}
	if broken {
		stage.bad = map[string]bool{v.Tag: true, v.Ref: true}
		for _, ref := range v.Refs {
			stage.bad[ref] = true
		}
	}
	drivers, meters := map[string]driver.Driver{}, map[string]driver.Meter{}
	for target := range e.cfg.Drivers {
		drivers[target], meters[target] = stage, stage
	}
	director := policy.Actor{ID: "rehearsal", Name: "Rehearsal", Kind: policy.Person}
	sandbox, err := New(Config{
		Services: e.cfg.Services, Path: e.cfg.Path, Provides: e.cfg.Provides, Actors: append([]policy.Actor{director}, e.cfg.Actors...),
		Ledger: ledger.Memory(events...), Drivers: drivers, Meters: meters,
	})
	if err != nil {
		return Run{}, err
	}
	e.mu.Lock()
	for name, h := range e.health {
		sandbox.health[name] = h
	}
	e.mu.Unlock()
	var r *Release
	if _, known := sandbox.state.version(svc.Name, v.Tag); !known {
		r, err = sandbox.PushVersion(ctx, director, v, now)
	}
	if err == nil && r == nil {
		r, err = sandbox.StartRelease(director, svc.Name, v.Tag, "", now)
	}
	if err != nil {
		return Run{}, err
	}
	end, approvals := sandbox.FastForward(ctx, r.ID, now, &director)
	// What was handed back is a copy from when the release started. The
	// sandbox is this function's own, so its state can be read directly.
	r = sandbox.state.release(r.ID)

	sandbox.mu.Lock()
	history := sandbox.history(r.ID, "", 10_000, nil)
	sandbox.mu.Unlock()
	slices.Reverse(history)
	run := Run{Outcome: r.Status, Seconds: int(end.Sub(now).Seconds()), Approvals: approvals}
	for _, ev := range history {
		run.Lines = append(run.Lines, Line{AtSeconds: int(ev.At.Sub(now).Seconds()), Text: ev.Summary})
	}
	last, served := exposure(history, r, end)
	run.Exposure = served
	run.Answer = answer(r, run, last)
	return run, nil
}

// exposure finds the last stage the release put traffic on and how much it
// served there, in minutes of full traffic: 10% for five minutes is half a
// minute.
func exposure(history []ledger.Event, r *Release, end time.Time) (stage int, minutes float64) {
	served := map[int]float64{}
	step, open := map[int]int{}, map[int]time.Time{}
	closeOut := func(i int, at time.Time) {
		if since, ok := open[i]; ok {
			served[i] += float64(r.Stages[i].Steps[step[i]].Weight) / 100 * at.Sub(since).Minutes()
			delete(open, i)
		}
	}
	for _, ev := range history {
		var p payload
		if json.Unmarshal(ev.Data, &p) != nil {
			continue // the engine wrote this payload itself a moment ago
		}
		switch ev.Type {
		case evStepApplied:
			open[p.Stage], stage = ev.At, p.Stage
		case evStepPassed:
			closeOut(p.Stage, ev.At)
			if step[p.Stage] < len(r.Stages[p.Stage].Steps)-1 {
				step[p.Stage]++
			} else {
				open[p.Stage] = ev.At // a finished stage keeps serving the version
			}
		case evStageReverted:
			closeOut(p.Stage, ev.At)
		}
	}
	for i := range open {
		closeOut(i, end)
	}
	return stage, served[stage]
}

func answer(r *Release, run Run, last int) string {
	switch r.Status {
	case Completed:
		people := "Nobody has to do anything."
		if run.Approvals > 0 {
			people = fmt.Sprintf("A person approves %s.", times(run.Approvals))
		}
		return fmt.Sprintf("Live everywhere in %s. %s", took(time.Duration(run.Seconds)*time.Second), people)
	case RolledBack:
		spared := ""
		for _, st := range r.Stages[last+1:] {
			spared += fmt.Sprintf(" %s never sees it.", capitalize(st.Name))
		}
		served := took(time.Duration(run.Exposure * float64(time.Minute)))
		return fmt.Sprintf("Caught and rolled back after %s. %s%s On %s it serves the equivalent of %s of full traffic first.",
			took(time.Duration(run.Seconds)*time.Second), r.Cause, spared, r.Stages[last].Name, served)
	}
	return fmt.Sprintf("Ends %s.", r.Status)
}

func times(n int) string {
	if n == 1 {
		return "once"
	}
	return fmt.Sprintf("%d times", n)
}

// FastForward runs one release to its end on a clock that jumps from one
// moment something can happen to the next. With an approver, approvals are
// given the moment they are asked for. It returns when the release ended and
// how many approvals it took. Only for rehearsals and seeding sample history:
// against real targets, time has to pass by itself.
func (e *Engine) FastForward(ctx context.Context, id string, now time.Time, approver *policy.Actor) (time.Time, int) {
	approvals := 0
	for range 100_000 {
		e.Tick(ctx, now)

		e.mu.Lock()
		r := e.state.release(id)
		x := e.explain(e.state, r, now)
		active := r.isActive()
		e.mu.Unlock()

		switch {
		case !active:
			return now, approvals
		case x.Needs == "approval" && approver != nil:
			if e.Approve(*approver, id, now) != nil {
				return now, approvals
			}
			approvals++
		case x.Needs != "":
			return now, approvals
		case x.NextAt.After(now):
			now = x.NextAt
		default:
			now = now.Add(time.Second)
		}
	}
	return now, approvals
}

// pretend is a target that accepts every split and reports steady numbers,
// except for one version it reports as badly broken.
type pretend struct{ bad map[string]bool }

func (pretend) Apply(context.Context, driver.Workload, driver.Split) error { return nil }

// Run finishes every job at once: a rehearsal shows the order of things,
// and can't know what a real job would do.
func (pretend) Run(context.Context, driver.Workload, driver.Job) error { return nil }

// Try measures what a steady version would: the rehearsal shows where a
// load test comes in the order of things, and can't know its numbers.
func (pretend) Try(context.Context, driver.Workload, driver.Trial) (driver.Measure, error) {
	return driver.Measure{Requests: 1000, P50: 20, P95: 50, P99: 80}, nil
}

func (p pretend) Sample(_ context.Context, _ driver.Workload, version string, _ time.Duration) (driver.Sample, error) {
	if version != "" && p.bad[version] {
		return driver.Sample{Requests: 1_000_000, ErrorRate: 50, P95: 5000}, nil
	}
	return driver.Sample{Requests: 1_000_000, ErrorRate: 0.1, P95: 100}, nil
}
