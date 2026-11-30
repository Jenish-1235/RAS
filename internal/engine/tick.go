package engine

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/Jenish-1235/ras/internal/gates"
	"github.com/Jenish-1235/ras/pkg/driver"
)

// Tick moves every release as far as it can go right now. The caller runs it
// on a timer. Because each move is "make the target look like this" followed
// by an event, a tick that dies halfway is simply repeated by the next one.
//
// The lock is held across driver calls, so a slow target delays reads for up
// to its timeout. Fine for one binary and a handful of targets.
func (e *Engine) Tick(ctx context.Context, now time.Time) {
	e.mu.Lock()
	defer e.mu.Unlock()

	defer e.forget()
	defer e.schedule(ctx, now)
	// A release takes several moves in a row when nothing makes it wait.
	for range 64 {
		moved := false
		for _, r := range e.state.releases {
			switch r.Status {
			case Progressing:
				moved = e.progress(ctx, r, now) || moved
			case RollingBack:
				moved = e.revert(ctx, r, now) || moved
			}
		}
		if !moved {
			return
		}
	}
}

// keptTrends is how many ended releases keep their check numbers in
// memory, for their pages to draw.
const keptTrends = 50

// forget lets go of what was kept in memory for releases that have ended:
// all of it, except the numbers of the last few, which their pages show.
// The caller holds mu.
func (e *Engine) forget() {
	ended := 0
	for i := len(e.state.releases) - 1; i >= 0; i-- {
		r := e.state.releases[i]
		if r.isActive() {
			continue
		}
		delete(e.judged, r.ID)
		delete(e.failures, r.ID)
		delete(e.trouble, r.ID)
		delete(e.applying, r.ID)
		e.forgetWaits(r.ID)
		delete(e.latest, r.ID)
		if ended++; ended > keptTrends {
			delete(e.trend, r.ID)
		}
	}
}

// schedule runs the jobs that live versions want run every so often. A
// job's runs start on the clock: run n is due n intervals after the epoch,
// so one for every 24 hours starts at midnight UTC. Each run is asked for
// under one name until it ends, so it happens once, and a run that is
// still going when the next is due is finished first: runs never overlap.
// How a run ended is recorded; a failed one is not tried again before the
// next is due.
func (e *Engine) schedule(ctx context.Context, now time.Time) {
	for _, name := range e.order {
		svc := e.services[name]
		for _, st := range svc.Path {
			workload := driver.Workload{Target: st.Target, Service: name}
			v, _ := e.state.version(name, e.state.live[workload])
			for _, job := range v.Jobs {
				runner, runs := e.cfg.Drivers[st.Target].(driver.Jobs)
				if job.Every == 0 || !job.runsOn(st.Name) || !runs {
					continue
				}
				key := due{workload, job.Name}
				// A run that started and hasn't ended is asked for again,
				// after a restart too: it is in the ledger. Only then is the
				// next one due.
				slot, started := e.state.started[key]
				if !started {
					slot = now.Unix() / int64(job.Every)
					if e.state.ran[key] >= slot {
						continue
					}
					begun := fmt.Sprintf("The %s job of %s started on %s.", job.Name, name, st.Name)
					if e.emit(now, evJobStarted, System, name, "", begun, payload{Target: st.Target, Job: job.Name, Slot: slot}) != nil {
						continue
					}
				}
				err := runner.Run(ctx, workload, driver.Job{
					ID: fmt.Sprintf("%s/%s/%s/%d", name, job.Name, st.Name, slot), Name: job.Name,
					Image: v.Parts[job.Name], Spec: e.spec(name, v.Tag, st.Target), Command: job.Command,
				})
				var rejected *driver.Rejected
				ended := payload{Target: st.Target, Job: job.Name, Slot: slot}
				// How it ended is recorded, which ends it. Still running, or
				// the target or the ledger couldn't be reached: the same run
				// is asked for again on the next tick.
				switch {
				case err == nil:
					summary := fmt.Sprintf("The %s job of %s ran on %s.", job.Name, name, st.Name)
					_ = e.emit(now, evJobRan, System, name, "", summary, ended)
				case errors.As(err, &rejected):
					ended.Said = rejected.Detail
					summary := fmt.Sprintf("The %s job of %s failed on %s. %s", job.Name, name, st.Name, rejected.Detail)
					_ = e.emit(now, evJobFailed, System, name, "", summary, ended)
				default:
					// Never ended as failed: it may still be running, and
					// the next run would start beside it.
					key := waitKey(name, job.Name, st.Name, strconv.FormatInt(slot, 10))
					summary := fmt.Sprintf("The %s job of %s on %s hasn't ended after %s (%v). The next run starts once it does.", job.Name, name, st.Name, took(jobTimeout), err)
					e.tell(key, jobTimeout, now, evJobStuck, name, "", summary, ended)
					continue
				}
				e.forgetWaits(waitKey(name, job.Name, st.Name, strconv.FormatInt(slot, 10)))
			}
		}
	}
}

// progress makes at most one move on a release and reports whether it did.
func (e *Engine) progress(ctx context.Context, r *Release, now time.Time) bool {
	i := r.current()
	if i < 0 {
		return e.finish(r, now)
	}
	st := &r.Stages[i]
	workload := driver.Workload{Target: st.Target, Service: r.Service}

	if st.Status == StagePending {
		if needed := e.awaits(e.state, r, st.Target); needed != "" {
			return e.missing(r, st, i, needed, now)
		}
		if e.reverting(r.Service) || soakLeft(r, i, now) > 0 {
			return false
		}
		if st.Approval && st.ApprovedBy == "" {
			// The moment it began to wait is recorded once, so people can be
			// told and the wait can be measured.
			if !st.AskedAt.IsZero() {
				return false
			}
			summary := fmt.Sprintf("%s %s is ready for %s and waits for a person to approve.", r.Service, r.Version.Tag, st.Name)
			return e.emit(now, evGateWaiting, System, r.Service, r.ID, summary, payload{Stage: i}) == nil
		}
		// A build this target hasn't seen is uploaded now. That is only ever a
		// workload with nothing live, which is why it waited for the stage.
		if v, _ := e.state.version(r.Service, r.Version.Tag); v.Artifact != "" && v.Ref == "" && v.Refs[st.Target] == "" {
			if _, uploads := e.cfg.Drivers[st.Target].(driver.Preparer); uploads {
				ref, err := e.prepare(ctx, v, st.Target)
				if err != nil {
					return e.stumble(r, fmt.Sprintf("Can't upload %s to %s", v.Tag, st.Target), err, now)
				}
				summary := fmt.Sprintf("RAS uploaded %s to %s.", v.Tag, st.Target)
				return e.emit(now, evPrepared, System, r.Service, r.ID, summary, payload{Tag: v.Tag, Target: st.Target, Ref: ref}) == nil
			}
		}
		previous := e.state.live[workload]
		summary := fmt.Sprintf("%s started: %s replaces %s.", capitalize(st.Name), r.Version.Tag, previous)
		if previous == "" {
			summary = fmt.Sprintf("%s started. Nothing runs there yet, so %s goes straight to 100%%.", capitalize(st.Name), r.Version.Tag)
		}
		started := payload{Stage: i, Previous: previous}
		if previous != "" && len(st.Checks) > 0 {
			// Read the old version before touching it, so even a stage that goes
			// straight to 100% has something to compare the new version with.
			before, err := e.cfg.Meters[st.Target].Sample(ctx, workload, e.ref(r.Service, previous, st.Target), baselineWindow)
			if err == nil && before.Requests > 0 {
				started.Baseline = &before
			}
		}
		return e.emit(now, evStageStarted, System, r.Service, r.ID, summary, started) == nil
	}

	step := st.Steps[st.Step]
	if step.isTrial() {
		return e.runTrial(ctx, r, st, i, now)
	}
	if step.isJob() {
		return e.runJob(ctx, r, st, i, now)
	}
	if !st.Applied {
		if err := e.cfg.Drivers[st.Target].Apply(ctx, workload, e.split(r, st, step.Weight)); err != nil {
			return e.applyFailed(r, st, i, err, now)
		}
		delete(e.trouble, r.ID)
		delete(e.applying, r.ID)
		delete(e.latest, r.ID) // the last step's numbers don't describe this one
		delete(e.judged, r.ID)
		e.failures[r.ID] = 0
		summary := fmt.Sprintf("%s is at %d%% on %s.", r.Version.Tag, step.Weight, st.Name)
		return e.emit(now, evStepApplied, System, r.Service, r.ID, summary, payload{Stage: i}) == nil
	}

	// Look at a step only after a quarter of its hold, so one noisy second
	// can't end a release.
	elapsed := now.Sub(st.Since)
	if elapsed < step.hold()/4 && !st.HoldSkipped {
		return false
	}
	if now.Sub(e.judged[r.ID]) < min(judgeEvery, step.hold()/4) && !st.HoldSkipped {
		return false
	}
	e.judged[r.ID] = now
	results, baseline, seen, need := e.judge(ctx, r, st, min(elapsed, step.hold()))
	enough := seen >= need
	e.latest[r.ID] = results
	if len(results) > 0 {
		e.trend[r.ID] = append(e.trend[r.ID], Reading{At: now, Stage: i, Weight: step.Weight, Results: results})
		if n := len(e.trend[r.ID]); n > maxTrend {
			e.trend[r.ID] = e.trend[r.ID][n-maxTrend:]
		}
	}
	if enough && !gates.Passed(results) {
		cause := fmt.Sprintf("At %d%% on %s, %s.", step.Weight, st.Name, gates.Failure(results))
		if e.emit(now, evStepFailed, System, r.Service, r.ID, cause, payload{Stage: i, Checks: results}) != nil {
			return false
		}
		return e.emit(now, evRollbackStarted, System, r.Service, r.ID, "Rolling back. "+cause, payload{Cause: cause, ByCheck: true}) == nil
	}
	if len(st.Checks) > 0 && len(results) == 0 {
		return false // its numbers couldn't be read, and a step never passes unjudged, a wait ended early or not
	}
	if elapsed < step.hold() && !st.HoldSkipped {
		return false
	}
	if !enough && !st.HoldSkipped {
		// Not enough traffic to trust the numbers; keep holding, a while.
		key := waitKey(r.ID, strconv.Itoa(i), strconv.Itoa(st.Step), "traffic")
		if e.waited(key, now) < waitTimeout {
			return false
		}
		e.forgetWaits(key)
		cause := fmt.Sprintf("Paused: at %d%% on %s, %s after its hold ended, only %d of the %d requests needed to judge it have come in. Resume to keep waiting, skip the wait to pass on what was seen, or roll back.", step.Weight, st.Name, took(waitTimeout), seen, need)
		return e.emit(now, evPaused, System, r.Service, r.ID, cause, payload{Cause: cause}) == nil
	}
	summary := fmt.Sprintf("%s held healthy at %d%% on %s.", r.Version.Tag, step.Weight, st.Name)
	if st.Step == len(st.Steps)-1 {
		summary = fmt.Sprintf("%s is done: %s serves all traffic there.", capitalize(st.Name), r.Version.Tag)
	}
	if !enough {
		summary = fmt.Sprintf("%s passed %d%% on %s unjudged: a person skipped the wait with %d of the %d requests needed.", r.Version.Tag, step.Weight, st.Name, seen, need)
	}
	return e.emit(now, evStepPassed, System, r.Service, r.ID, summary, payload{Stage: i, Checks: results, Baseline: baseline}) == nil
}

// goingBack says what a rollback that isn't done yet is waiting for.
func goingBack(r *Release, st *Stage, err error) string {
	var pending *driver.Pending
	switch {
	case !errors.As(err, &pending):
		return fmt.Sprintf("Can't reach %s to roll back: %v. Trying again.", st.Target, err)
	case st.Previous == "":
		return fmt.Sprintf("Stopping %s on %s: %s.", r.Version.Tag, st.Name, pending.Detail)
	}
	return fmt.Sprintf("Rolling %s back to %s: %s.", st.Name, st.Previous, pending.Detail)
}

// runJob has the stage's target run the job of the step the stage is on,
// and moves on once it has finished. It is asked again on every tick, and
// the target runs it once: a job is a migration as often as it is a test.
//
// A job that fails ends the release, and what it changed stays: going back
// restores the version, never the database. So a job must suit the version
// it runs before as well as the one it runs for.
func (e *Engine) runJob(ctx context.Context, r *Release, st *Stage, i int, now time.Time) bool {
	name := st.Steps[st.Step].Run
	v, _ := e.state.version(r.Service, r.Version.Tag)
	job := driver.Job{ID: fmt.Sprintf("%s/%s/%d", r.ID, st.Name, st.Step), Name: name, Image: v.Parts[name], Spec: e.spec(r.Service, r.Version.Tag, st.Target), Command: v.command(name)}
	workload := driver.Workload{Target: st.Target, Service: r.Service}

	// The settings may have changed under a release that is under way.
	runner, runs := e.cfg.Drivers[st.Target].(driver.Jobs)
	if !runs {
		return e.stumble(r, fmt.Sprintf("Can't run the %s job on %s", name, st.Target), errors.New("the target runs no jobs"), now)
	}
	err := runner.Run(ctx, workload, job)
	var pending *driver.Pending
	var rejected *driver.Rejected
	switch {
	case err == nil:
		delete(e.trouble, r.ID)
		delete(e.applying, r.ID)
		e.failures[r.ID] = 0
		summary := fmt.Sprintf("The %s job finished on %s.", name, st.Name)
		return e.emit(now, evStepPassed, System, r.Service, r.ID, summary, payload{Stage: i}) == nil
	case errors.As(err, &pending):
		e.trouble[r.ID] = fmt.Sprintf("Running the %s job on %s: %s.", name, st.Name, pending.Detail)
		if e.applying[r.ID].IsZero() {
			e.applying[r.ID] = now
		}
		if now.Sub(e.applying[r.ID]) < jobTimeout {
			return false
		}
		// Never run elsewhere instead: it may still be running where it is.
		delete(e.applying, r.ID)
		cause := fmt.Sprintf("Paused: the %s job on %s hasn't ended after %s (%s). Resume to keep waiting, or roll back.", name, st.Name, took(jobTimeout), pending.Detail)
		return e.emit(now, evPaused, System, r.Service, r.ID, cause, payload{Cause: cause}) == nil
	case errors.As(err, &rejected):
		delete(e.applying, r.ID)
		cause := fmt.Sprintf("The %s job failed on %s.", name, st.Name)
		if e.emit(now, evStepFailed, System, r.Service, r.ID, cause+" "+rejected.Detail, payload{Stage: i}) != nil {
			return false
		}
		return e.emit(now, evRollbackStarted, System, r.Service, r.ID, "Rolling back. "+cause, payload{Cause: cause, Said: rejected.Detail, ByCheck: true}) == nil
	}
	return e.stumble(r, fmt.Sprintf("Can't run the %s job on %s", name, st.Target), err, now)
}

// runTrial has the stage's target put the new version under load, and
// judges what it measured: too many failures, or a 95th percentile slower
// than the version before by more than the version allows, ends the
// release. It is asked on every tick under one name, so it runs once.
func (e *Engine) runTrial(ctx context.Context, r *Release, st *Stage, i int, now time.Time) bool {
	v, _ := e.state.version(r.Service, r.Version.Tag)
	t := v.Trial
	// The settings may have changed under a release that is under way.
	trier, tries := e.cfg.Drivers[st.Target].(driver.Trier)
	if t == nil || !tries {
		return e.stumble(r, fmt.Sprintf("Can't put %s under load on %s", r.Version.Tag, st.Target), errors.New("the target runs no load tests, or the version asks for none"), now)
	}
	trial := driver.Trial{ID: fmt.Sprintf("%s/%s/trial", r.ID, st.Name), Path: t.Path, Rate: t.Rate, Seconds: t.Seconds, Spec: e.spec(r.Service, r.Version.Tag, st.Target)}
	measure, err := trier.Try(ctx, driver.Workload{Target: st.Target, Service: r.Service}, trial)
	var pending *driver.Pending
	var rejected *driver.Rejected
	switch {
	case errors.As(err, &pending):
		e.trouble[r.ID] = fmt.Sprintf("Load testing %s on %s: %d requests a second for %d seconds.", r.Version.Tag, st.Name, t.Rate, t.Seconds)
		return false
	case errors.As(err, &rejected):
		cause := fmt.Sprintf("The load test couldn't run on %s.", st.Name)
		if e.emit(now, evStepFailed, System, r.Service, r.ID, cause+" "+rejected.Detail, payload{Stage: i}) != nil {
			return false
		}
		return e.emit(now, evRollbackStarted, System, r.Service, r.ID, "Rolling back. "+cause, payload{Cause: cause, Said: rejected.Detail, ByCheck: true}) == nil
	case err != nil:
		return e.stumble(r, fmt.Sprintf("Can't load test on %s", st.Target), err, now)
	}
	delete(e.trouble, r.ID)
	e.failures[r.ID] = 0

	run := TrialRun{Release: r.ID, Tag: r.Version.Tag, Stage: st.Name, At: now, Measure: measure}
	// It is held against the last other version that passed on this stage.
	history := e.state.trials[r.Service]
	for j := len(history) - 1; j >= 0 && run.Before == nil; j-- {
		if was := history[j]; was.Stage == st.Name && was.Passed && was.Tag != r.Version.Tag {
			run.Before = &was.Measure
		}
	}
	slower, failing := defaultSlower, defaultErrors
	if t.Slower != nil {
		slower = *t.Slower
	}
	if t.Errors != nil {
		failing = *t.Errors
	}
	said := fmt.Sprintf("%d requests, %.2f%% failed, p95 %.1f ms", measure.Requests, measure.ErrorRate, measure.P95)
	cause := ""
	switch {
	case measure.Requests == 0:
		cause = fmt.Sprintf("The load test on %s got no request through.", st.Name)
	case measure.ErrorRate > failing:
		cause = fmt.Sprintf("Under load on %s, %.2f%% of requests failed, limit %.2f%%.", st.Name, measure.ErrorRate, failing)
	case run.Before != nil && measure.P95 > run.Before.P95*(1+float64(slower)/100) && measure.P95-run.Before.P95 > trialNoise:
		cause = fmt.Sprintf("Under load on %s, p95 was %.1f ms, and %.1f ms for the version before: more than %d%% slower.", st.Name, measure.P95, run.Before.P95, slower)
	}
	if cause != "" {
		if e.emit(now, evStepFailed, System, r.Service, r.ID, cause, payload{Stage: i, Trial: &run}) != nil {
			return false
		}
		return e.emit(now, evRollbackStarted, System, r.Service, r.ID, "Rolling back. "+cause, payload{Cause: cause, Said: said, ByCheck: true}) == nil
	}
	run.Passed = true
	summary := fmt.Sprintf("The load test passed on %s: %s.", st.Name, said)
	if run.Before != nil {
		summary = fmt.Sprintf("The load test passed on %s: %s, against %.1f ms for the version before.", st.Name, said, run.Before.P95)
	}
	return e.emit(now, evStepPassed, System, r.Service, r.ID, summary, payload{Stage: i, Trial: &run}) == nil
}

// finish closes a release that has no stage left. A drill that gets this far
// has failed: the broken build passed, so it is taken back out.
func (e *Engine) finish(r *Release, now time.Time) bool {
	if r.Drill {
		cause := "The drill failed: a deliberately broken build passed every check. Tighten this stage's checks."
		return e.emit(now, evRollbackStarted, System, r.Service, r.ID, cause, payload{Cause: cause, Missed: true}) == nil
	}
	summary := fmt.Sprintf("%s %s is live on every stage.", r.Service, r.Version.Tag)
	return e.emit(now, evCompleted, System, r.Service, r.ID, summary, payload{}) == nil
}

// revert undoes one stage of a release that is rolling back, newest first.
// A superseded release only undoes the stage it was in the middle of.
func (e *Engine) revert(ctx context.Context, r *Release, now time.Time) bool {
	for i := len(r.Stages) - 1; i >= 0; i-- {
		st := &r.Stages[i]
		if st.Status != StageProgressing && (st.Status != StageCompleted || r.SupersededBy != "") {
			continue
		}
		// Going back to nothing is an order too. Left alone, the target would
		// keep being told to run a version this release has given up on.
		workload := driver.Workload{Target: st.Target, Service: r.Service}
		back, summary := driver.Split{}, fmt.Sprintf("%s runs nothing again: %s was the first version there.", capitalize(st.Name), r.Version.Tag)
		if st.Previous != "" {
			back, summary = e.whole(r.Service, st.Previous, st.Target), fmt.Sprintf("%s is back on %s.", capitalize(st.Name), st.Previous)
		}
		var kept *driver.Kept
		stopped := st.Previous == ""
		switch err := e.cfg.Drivers[st.Target].Apply(ctx, workload, back); {
		case err == nil:
		case errors.As(err, &kept):
			stopped = false
			summary = fmt.Sprintf("%s keeps %s: nothing ran there before it, and %s.", capitalize(st.Name), r.Version.Tag, kept.Detail)
		default:
			// A rollback never gives up: it retries on every tick.
			e.trouble[r.ID] = goingBack(r, st, err)
			summary := fmt.Sprintf("Rolling %s back hasn't got through for %s (%v). RAS keeps trying.", st.Name, took(waitTimeout), err)
			e.tell(waitKey(r.ID, strconv.Itoa(i), "rollback"), waitTimeout, now, evRollbackStuck, r.Service, r.ID, summary, payload{Stage: i})
			return false
		}
		e.forgetWaits(waitKey(r.ID, strconv.Itoa(i), "rollback"))
		delete(e.trouble, r.ID)
		return e.emit(now, evStageReverted, System, r.Service, r.ID, summary, payload{Stage: i, Stopped: stopped}) == nil
	}
	summary := fmt.Sprintf("%s %s is rolled back.", r.Service, r.Version.Tag)
	switch {
	case r.SupersededBy != "":
		summary = fmt.Sprintf("%s made way for %s.", r.Version.Tag, r.SupersededBy)
	case r.Drill && r.ByCheck:
		summary = fmt.Sprintf("Drill passed: %s caught the broken build and rolled it back.", r.Stages[0].Name)
	}
	delete(e.latest, r.ID)
	return e.emit(now, evRolledBack, System, r.Service, r.ID, summary, payload{}) == nil
}

// applyFailed handles a target that didn't take a step. A target that is
// still getting there is waited for, one that says the version doesn't work
// is rolled back, and anything else is retried a few times and then paused.
func (e *Engine) applyFailed(r *Release, st *Stage, i int, err error, now time.Time) bool {
	weight := st.Steps[st.Step].Weight
	var pending *driver.Pending
	if errors.As(err, &pending) {
		if e.applying[r.ID].IsZero() {
			e.applying[r.ID] = now
		}
		e.trouble[r.ID] = fmt.Sprintf("Moving %s to %d%%: %s.", st.Name, weight, pending.Detail)
		if now.Sub(e.applying[r.ID]) < applyTimeout {
			return false
		}
		delete(e.applying, r.ID)
		cause := fmt.Sprintf("Paused: %s took more than %s to reach %d%% (%s). Resume to keep waiting, or roll back.", st.Name, took(applyTimeout), weight, pending.Detail)
		return e.emit(now, evPaused, System, r.Service, r.ID, cause, payload{Cause: cause}) == nil
	}
	var rejected *driver.Rejected
	if errors.As(err, &rejected) {
		// The sentence stays short. What the target said goes beside it, as it
		// said it, for whoever wants to read it.
		cause := fmt.Sprintf("At %d%% on %s, the new version couldn't run.", weight, st.Name)
		if e.emit(now, evStepFailed, System, r.Service, r.ID, cause+" "+rejected.Detail, payload{Stage: i}) != nil {
			return false
		}
		return e.emit(now, evRollbackStarted, System, r.Service, r.ID, "Rolling back. "+cause, payload{Cause: cause, Said: rejected.Detail, ByCheck: true}) == nil
	}
	return e.stumble(r, "Can't reach "+st.Target, err, now)
}

// stumble records a call to a target whose outcome is unknown. It is tried
// again on the next ticks, and after a few failures in a row the release
// pauses for a person.
func (e *Engine) stumble(r *Release, what string, err error, now time.Time) bool {
	e.failures[r.ID]++
	e.trouble[r.ID] = fmt.Sprintf("%s: %v. Trying again.", what, err)
	if e.failures[r.ID] < maxApplyFailures {
		return false
	}
	e.failures[r.ID] = 0
	cause := fmt.Sprintf("Paused: %s, %d times in a row (%v). Resume to try again, or roll back.", strings.ToLower(what[:1])+what[1:], maxApplyFailures, err)
	return e.emit(now, evPaused, System, r.Service, r.ID, cause, payload{Cause: cause}) == nil
}

// missing holds a stage until a service its version needs is live there,
// and pauses the release when nothing is bringing it: a service started
// before what it depends on would only fail, and one that never comes would
// hold the release for good. Nothing on its way is given a while, since the
// pipelines of one push hand their versions over one after the other.
func (e *Engine) missing(r *Release, st *Stage, i int, needed string, now time.Time) bool {
	key := waitKey(r.ID, strconv.Itoa(i), "needs")
	if e.onItsWay(needed, st.Target) {
		e.forgetWaits(key)
		return false
	}
	if e.waited(key, now) < waitTimeout {
		return false
	}
	e.forgetWaits(key)
	cause := fmt.Sprintf("Paused: %s has no %s, and no release of %s is on its way there. Release %s first, then resume.", st.Name, needed, needed, needed)
	return e.emit(now, evPaused, System, r.Service, r.ID, cause, payload{Cause: cause}) == nil
}

// onItsWay reports whether a release of service that hasn't given up still
// has target ahead of it. One that is paused is on its way: a person has
// been told it needs them.
func (e *Engine) onItsWay(service, target string) bool {
	for _, r := range e.state.releases {
		if r.Service != service || (r.Status != Progressing && r.Status != Paused) {
			continue
		}
		for _, st := range r.Stages {
			if st.Target == target && (st.Status == StagePending || st.Status == StageProgressing) {
				return true
			}
		}
	}
	return false
}

// waitKey names one wait: its release or scheduled job, then what it waits for.
func waitKey(parts ...string) string {
	return strings.Join(parts, "/")
}

// waited returns how long the wait named key has gone on, starting it now
// if it hadn't begun. A wait starts again when RAS does: never shorter.
func (e *Engine) waited(key string, now time.Time) time.Duration {
	since, begun := e.waits[key]
	if !begun {
		e.waits[key] = now
		return 0
	}
	return now.Sub(since)
}

// tell records an event that people are told about, once, when the wait
// named key has gone on for after.
func (e *Engine) tell(key string, after time.Duration, now time.Time, kind, service, release, summary string, p payload) {
	if _, told := e.waits[key+" told"]; told || e.waited(key, now) < after {
		return
	}
	if e.emit(now, kind, System, service, release, summary, p) == nil {
		e.waits[key+" told"] = now
	}
}

// forgetWaits ends the wait named key and every wait under it: a release's
// ID ends all of the release's.
func (e *Engine) forgetWaits(key string) {
	for k := range e.waits {
		if k == key || k == key+" told" || strings.HasPrefix(k, key+"/") {
			delete(e.waits, k)
		}
	}
}

// judge reads the new version's numbers and compares them with the old
// version's. There is the traffic to trust them once seen reaches need.
func (e *Engine) judge(ctx context.Context, r *Release, st *Stage, window time.Duration) (results []gates.Result, baseline *driver.Sample, seen, need int64) {
	if len(st.Checks) == 0 {
		return nil, nil, 0, 0
	}
	meter := e.cfg.Meters[st.Target]
	workload := driver.Workload{Target: st.Target, Service: r.Service}
	candidate, err := meter.Sample(ctx, workload, e.ref(r.Service, r.Version.Tag, st.Target), window)
	if err != nil {
		e.trouble[r.ID] = fmt.Sprintf("Can't read metrics from %s: %v.", st.Target, err)
		return nil, nil, 0, 1
	}
	delete(e.trouble, r.ID)
	// At 100% the old version serves nothing, so compare with its last numbers.
	baseline = st.Baseline
	if st.Previous != "" && st.Steps[st.Step].Weight < 100 {
		if stable, err := meter.Sample(ctx, workload, e.ref(r.Service, st.Previous, st.Target), window); err == nil && stable.Requests > 0 {
			baseline = &stable
		}
	}
	need = st.MinRequests
	if need == 0 {
		need = defaultRequests
	}
	return gates.Evaluate(st.Checks, candidate, baseline), baseline, candidate.Requests, need
}

// split is the traffic a stage should serve at weight. A first deploy has no
// older version, so the new one is simply what runs.
func (e *Engine) split(r *Release, st *Stage, weight int) driver.Split {
	if st.Previous == "" {
		return e.whole(r.Service, r.Version.Tag, st.Target)
	}
	split := e.whole(r.Service, st.Previous, st.Target)
	split.Candidate, split.CandidateSpec, split.Weight = e.ref(r.Service, r.Version.Tag, st.Target), e.spec(r.Service, r.Version.Tag, st.Target), weight
	return split
}

// whole is the split that gives one version all of a target's traffic.
func (e *Engine) whole(service, tag, target string) driver.Split {
	return driver.Split{Stable: e.ref(service, tag, target), StableSpec: e.spec(service, tag, target)}
}

// spec is how a version runs on a target that has to be told: where its
// manifest says it listens, on the port the platform gave its service, with
// its environment. An address the target itself provides is written here;
// the address of another service is left to the target, which knows how its
// workloads reach each other. A version that came without where it listens,
// or a service that has no port, gets no spec: such a target was set up by
// hand.
func (e *Engine) spec(service, tag, target string) driver.Spec {
	v, ok := e.state.version(service, tag)
	if !ok || v.Listens == nil {
		return driver.Spec{}
	}
	spec := driver.Spec{Port: v.Listens.Port, HostPort: e.services[service].Port, Health: v.Listens.Health, Expect: v.Listens.Expect, Public: v.Listens.Public, Command: v.Command, Data: v.Data}
	if domain := e.cfg.Domains[target]; v.Listens.named() && domain != "" {
		spec.Host, spec.Internal = v.Listens.name(service)+"."+domain, v.Listens.Internal
	}
	spec.Owner, spec.Alias = e.owner(service), v.Alias
	for _, s := range v.Settings {
		at, provided := e.cfg.Provides[target][s.From]
		switch {
		case s.Secret != "":
			spec.Secrets = append(spec.Secrets, driver.Secret{Name: s.Name, Key: s.Secret, Generate: s.Generate, Form: s.As})
		case s.From == "":
			spec.Settings = append(spec.Settings, driver.Setting{Name: s.Name, Value: s.Value})
		case provided:
			spec.Settings = append(spec.Settings, driver.Setting{Name: s.Name, Value: driver.Setting{Form: s.As}.Written(at)})
		default:
			spec.Settings = append(spec.Settings, driver.Setting{Name: s.Name, Peer: s.From, PeerPort: e.services[s.From].Port, Form: s.As})
		}
	}
	return spec
}

// ref is a target's own name for a version: what RAS got when it uploaded
// the build there, else the name the version was pushed with, else its tag.
func (e *Engine) ref(service, tag, target string) string {
	v, ok := e.state.version(service, tag)
	switch {
	case !ok:
		return tag
	case v.Refs[target] != "":
		return v.Refs[target]
	case v.Ref != "":
		return v.Ref
	}
	return tag
}

// awaits returns a service whose address the release's version takes and
// which isn't live on target yet, or "". A stage waits for it: a service
// started before what it depends on would only fail. So one push that
// brings a database, a bridge and an app comes up in that order.
func (e *Engine) awaits(s *state, r *Release, target string) string {
	for _, setting := range r.Version.Settings {
		if _, provided := e.cfg.Provides[target][setting.From]; setting.From == "" || setting.From == r.Service || provided {
			continue
		}
		if s.live[driver.Workload{Target: target, Service: setting.From}] == "" {
			return setting.From
		}
	}
	for _, needed := range r.Version.Needs {
		if s.live[driver.Workload{Target: target, Service: needed}] == "" {
			return needed
		}
	}
	return ""
}

// owner says whose a service's secrets and private names are: the project
// it is built from, so the services of one repository share them, or the
// service itself when no project builds it.
func (e *Engine) owner(service string) string {
	if origin := e.services[service].Origin; origin != nil {
		return origin.ID
	}
	return service
}

// reverting reports whether a release of the service is still undoing its
// traffic. A new stage waits for that, so the two never fight over a target.
func (e *Engine) reverting(service string) bool {
	for _, r := range e.state.releases {
		if r.Service == service && r.Status == RollingBack {
			return true
		}
	}
	return false
}
