package engine_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Jenish-1235/ras/drivers/simulator"
	"github.com/Jenish-1235/ras/internal/engine"
	"github.com/Jenish-1235/ras/internal/gates"
	"github.com/Jenish-1235/ras/internal/ledger"
	"github.com/Jenish-1235/ras/internal/policy"
	"github.com/Jenish-1235/ras/pkg/driver"
)

const (
	healthy = "sim:err=0.2,p95=80"
	broken  = "sim:err=9,p95=400"
)

var (
	you   = policy.Actor{ID: "you", Name: "You", Kind: policy.Person}
	ci    = policy.Actor{ID: "ci", Name: "gitlab-ci", Kind: policy.CI}
	agent = policy.Actor{ID: "agent", Name: "release-agent", Kind: policy.Agent}
	start = time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC)
)

// world is an engine wired to two simulated targets and a clock the test moves.
type world struct {
	t       *testing.T
	engine  *engine.Engine
	log     *ledger.Log
	staging *simulator.Target
	prod    *simulator.Target
	now     time.Time
}

func checks() []gates.Check {
	return []gates.Check{{Metric: gates.ErrorRate, Max: 1}, {Metric: gates.P95Latency, MaxIncreasePercent: 50, IgnoreBelow: 10}}
}

func services() []engine.Service {
	return []engine.Service{{
		Name: "links", Owner: "edge", ReleaseOn: "push",
		Path: []engine.StageSpec{
			{Name: "staging", Target: "staging", Steps: []engine.Step{{Weight: 100, HoldSeconds: 20}}, Checks: checks(), Drill: true},
			{Name: "production", Target: "production", Steps: []engine.Step{{Weight: 10, HoldSeconds: 20}, {Weight: 100, HoldSeconds: 20}},
				Checks: checks(), SoakSeconds: 30, Approval: true},
		},
	}}
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{t: t, log: ledger.Memory(), staging: simulator.New(100), prod: simulator.New(1000), now: start}
	w.boot()
	return w
}

// boot builds an engine from the ledger, as a restart would.
func (w *world) boot() {
	w.t.Helper()
	e, err := engine.New(engine.Config{
		Services: services(), Actors: []policy.Actor{you, ci, agent}, Ledger: w.log,
		Drivers: map[string]driver.Driver{"staging": w.staging, "production": w.prod},
		Meters:  map[string]driver.Meter{"staging": w.staging, "production": w.prod},
	})
	if err != nil {
		w.t.Fatal(err)
	}
	w.engine = e
}

func (w *world) push(tag, ref string, drill bool) *engine.Release {
	w.t.Helper()
	r, err := w.engine.PushVersion(context.Background(), ci, engine.Version{Service: "links", Tag: tag, Ref: ref, Drill: drill}, w.now)
	if err != nil {
		w.t.Fatal(err)
	}
	return r
}

// run plays a release to its end, approving as you, and moves the clock there.
func (w *world) run(id string) {
	w.now, _ = w.engine.FastForward(context.Background(), id, w.now, &you)
	w.now = w.now.Add(time.Minute)
}

func (w *world) release(id string) engine.ReleaseView {
	w.t.Helper()
	view, err := w.engine.Snapshot(you, w.now, nil)
	if err != nil {
		w.t.Fatal(err)
	}
	for _, r := range view.Releases {
		if r.ID == id {
			return r
		}
	}
	w.t.Fatalf("no release %s", id)
	return engine.ReleaseView{}
}

func (w *world) live() []string {
	view, _ := w.engine.Snapshot(you, w.now, nil)
	return view.Services[0].Live
}

// A RAS that has released nothing yet still sends its lists as lists: the
// screen can't draw null.
func TestFreshViewSendsEmptyLists(t *testing.T) {
	w := newWorld(t)
	view, err := w.engine.Snapshot(you, w.now, nil)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(view)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"releases":[]`) {
		t.Fatalf("lists went out as null: %s", b)
	}
}

func prodLinks() driver.Workload { return driver.Workload{Target: "production", Service: "links"} }

func TestHealthyVersionReachesEveryStage(t *testing.T) {
	w := newWorld(t)
	w.run(w.push("1.0.0", healthy, false).ID)
	r := w.push("1.1.0", healthy, false)
	w.run(r.ID)

	if got := w.release(r.ID).Status; got != engine.Completed {
		t.Fatalf("status = %s, want completed", got)
	}
	if live := w.live(); live[0] != "1.1.0" || live[1] != "1.1.0" {
		t.Fatalf("live = %v, want 1.1.0 on both stages", live)
	}
	if split := w.prod.Split(prodLinks()); split.Candidate != healthy || split.Weight != 100 {
		t.Fatalf("production split = %+v, want all traffic on the new version", split)
	}
}

func TestBrokenVersionIsRolledBackBeforeProduction(t *testing.T) {
	w := newWorld(t)
	w.run(w.push("1.0.0", healthy, false).ID)
	r := w.push("1.1.0", broken, false)
	w.run(r.ID)

	got := w.release(r.ID)
	if got.Status != engine.RolledBack || !got.ByCheck {
		t.Fatalf("status = %s byCheck = %v, want rolled back by a check", got.Status, got.ByCheck)
	}
	if !strings.Contains(got.Cause, "error rate reached") {
		t.Fatalf("cause = %q, want it to name the failed check", got.Cause)
	}
	if live := w.live(); live[0] != "1.0.0" || live[1] != "1.0.0" {
		t.Fatalf("live = %v, want 1.0.0 everywhere", live)
	}
	// staging goes straight to 100%, so the old version was read before it started
	if verdict := got.Stages[0].Results[1]; verdict.Stable == nil || verdict.Limit == 0 || verdict.Pass {
		t.Fatalf("p95 verdict = %+v, want it compared with the old version and failed", verdict)
	}
	if got.Stages[1].Status != engine.StageHalted {
		t.Fatalf("production = %s, want halted: it must never start", got.Stages[1].Status)
	}
}

func TestProductionWaitsForSoakThenApproval(t *testing.T) {
	w := newWorld(t)
	w.run(w.push("1.0.0", healthy, false).ID)
	r := w.push("1.1.0", healthy, false)
	ctx := context.Background()

	w.now, _ = w.engine.FastForward(ctx, r.ID, w.now, nil) // nobody approves
	got := w.release(r.ID)
	if got.Explanation.Needs != "approval" || got.Stages[1].Status != engine.StagePending {
		t.Fatalf("explanation = %+v, want it waiting for approval with production untouched", got.Explanation)
	}
	// The moment it began to wait is recorded once, however long it waits,
	// and is news: someone has to act on it.
	w.engine.Tick(ctx, w.now.Add(time.Hour))
	var waits []string
	for _, ev := range w.engine.News(0) {
		if ev.Release == r.ID && ev.Type == "gate.waiting" {
			waits = append(waits, ev.Summary)
		}
	}
	if len(waits) != 1 || waits[0] != "links 1.1.0 is ready for production and waits for a person to approve." {
		t.Fatalf("recorded %q, want the wait for approval recorded once", waits)
	}

	if err := w.engine.Approve(agent, r.ID, w.now); !isKind(err, engine.Denied) {
		t.Fatalf("agent approval error = %v, want denied", err)
	}
	if err := w.engine.Approve(you, r.ID, w.now); err != nil {
		t.Fatal(err)
	}
	told := w.engine.Recorded()
	w.run(r.ID)
	if got := w.release(r.ID).Status; got != engine.Completed {
		t.Fatalf("status = %s, want completed after approval", got)
	}
	// What is told about the rest of it is how it ended, not each step.
	if news := w.engine.News(told); len(news) != 1 || news[0].Type != "release.completed" || news[0].Seq <= told {
		t.Fatalf("the news after the approval is %+v, want only that it completed", news)
	}
}

func TestAgentActsOnlyWithinItsGrant(t *testing.T) {
	w := newWorld(t)
	w.run(w.push("1.0.0", healthy, false).ID)
	r := w.push("1.1.0", healthy, false)

	if err := w.engine.Pause(agent, r.ID, "error budget is low", w.now); !isKind(err, engine.Denied) {
		t.Fatalf("pause without a grant = %v, want denied", err)
	}
	grant := policy.Grant{Agent: agent.ID, Services: []string{"links"}, Actions: []policy.Action{policy.Pause}, Expires: w.now.Add(time.Hour)}
	if _, err := w.engine.Grant(you, grant, w.now); err != nil {
		t.Fatal(err)
	}
	if err := w.engine.Pause(agent, r.ID, "", w.now); !isKind(err, engine.Denied) {
		t.Fatalf("pause without a reason = %v, want denied", err)
	}
	if err := w.engine.Pause(agent, r.ID, "error budget is low", w.now); err != nil {
		t.Fatalf("pause within the grant: %v", err)
	}
	if err := w.engine.Rollback(agent, r.ID, "looks bad", w.now); !isKind(err, engine.Denied) {
		t.Fatalf("rollback outside the grant = %v, want denied", err)
	}
	if err := w.engine.Resume(agent, r.ID, "fine now", w.now.Add(2*time.Hour)); !isKind(err, engine.Denied) {
		t.Fatalf("action after the grant expired = %v, want denied", err)
	}

	view, _ := w.engine.Snapshot(you, w.now, nil)
	if a := view.Agents[0]; a.Denied != 4 || a.Acted != 1 {
		t.Fatalf("agent record = %d acted, %d denied; want 1 and 4", a.Acted, a.Denied)
	}
}

func TestNewerVersionSupersedesAndUndoesTheHalfDoneStage(t *testing.T) {
	w := newWorld(t)
	w.run(w.push("1.0.0", healthy, false).ID)
	old := w.push("1.1.0", healthy, false)
	ctx := context.Background()

	w.now, _ = w.engine.FastForward(ctx, old.ID, w.now, nil)
	if err := w.engine.Approve(you, old.ID, w.now); err != nil {
		t.Fatal(err)
	}
	w.engine.Tick(ctx, w.now) // production is now at 10% on 1.1.0
	if split := w.prod.Split(prodLinks()); split.Weight != 10 {
		t.Fatalf("production split = %+v, want the canary at 10%%", split)
	}

	newer := w.push("1.2.0", healthy, false)
	w.engine.Tick(ctx, w.now)
	if got := w.release(old.ID); got.Status != engine.Superseded || got.Stages[0].Status != engine.StageCompleted {
		t.Fatalf("old release = %s, staging %s; want superseded with staging kept", got.Status, got.Stages[0].Status)
	}
	if split := w.prod.Split(prodLinks()); split.Candidate != "" || split.Stable != healthy {
		t.Fatalf("production split = %+v, want the half-done canary undone", split)
	}
	w.run(newer.ID)
	if live := w.live(); live[1] != "1.2.0" {
		t.Fatalf("production runs %s, want 1.2.0", live[1])
	}
}

func TestRestartReplaysTheLedgerAndCarriesOn(t *testing.T) {
	w := newWorld(t)
	w.run(w.push("1.0.0", healthy, false).ID)
	r := w.push("1.1.0", healthy, false)
	w.now, _ = w.engine.FastForward(context.Background(), r.ID, w.now, nil)
	before := w.release(r.ID)

	w.boot() // the process died; a new one reads the same ledger
	after := w.release(r.ID)
	if after.Explanation.Sentence != before.Explanation.Sentence || after.Stages[0].Status != engine.StageCompleted {
		t.Fatalf("after restart: %q, want %q", after.Explanation.Sentence, before.Explanation.Sentence)
	}
	if err := w.engine.Approve(you, r.ID, w.now); err != nil {
		t.Fatal(err)
	}
	w.run(r.ID)
	if got := w.release(r.ID).Status; got != engine.Completed {
		t.Fatalf("status = %s, want the release to finish after a restart", got)
	}
}

func TestUnreachableTargetPausesForwardButRollbackKeepsTrying(t *testing.T) {
	w := newWorld(t)
	w.run(w.push("1.0.0", healthy, false).ID)
	r := w.push("1.1.0", healthy, false)
	ctx := context.Background()
	w.now, _ = w.engine.FastForward(ctx, r.ID, w.now, nil)
	if err := w.engine.Approve(you, r.ID, w.now); err != nil {
		t.Fatal(err)
	}

	w.prod.SetDown(true)
	for range 5 {
		w.engine.Tick(ctx, w.now)
		w.now = w.now.Add(time.Second)
	}
	if got := w.release(r.ID); got.Status != engine.Paused {
		t.Fatalf("status = %s, want paused after the target refused five times", got.Status)
	}

	w.prod.SetDown(false)
	if err := w.engine.Resume(you, r.ID, "", w.now); err != nil {
		t.Fatal(err)
	}
	w.engine.Tick(ctx, w.now)
	w.prod.SetDown(true)
	if err := w.engine.Rollback(you, r.ID, "abandon", w.now); err != nil {
		t.Fatal(err)
	}
	for range 10 {
		w.engine.Tick(ctx, w.now)
	}
	if got := w.release(r.ID); got.Status != engine.RollingBack {
		t.Fatalf("status = %s, want it still rolling back while the target is down", got.Status)
	}
	w.prod.SetDown(false)
	w.engine.Tick(ctx, w.now)
	if got := w.release(r.ID); got.Status != engine.RolledBack {
		t.Fatalf("status = %s, want rolled back once the target answers", got.Status)
	}
	if split := w.prod.Split(prodLinks()); split.Candidate != "" {
		t.Fatalf("production split = %+v, want only the old version", split)
	}
}

func TestDrillProvesThePathCatchesABrokenBuild(t *testing.T) {
	w := newWorld(t)
	w.run(w.push("1.0.0", healthy, false).ID)

	view, _ := w.engine.Snapshot(you, w.now, nil)
	if view.Services[0].Proof != nil {
		t.Fatal("a path nobody has drilled must be untested")
	}
	drill := w.push("1.0.0-drill.1", broken, true)
	w.run(drill.ID)

	view, _ = w.engine.Snapshot(you, w.now, nil)
	proof := view.Services[0].Proof
	if proof == nil || !proof.Caught {
		t.Fatalf("proof = %+v, want the drill caught", proof)
	}
	if live := w.live(); live[0] != "1.0.0" || live[1] != "1.0.0" {
		t.Fatalf("live = %v, want the drill to leave 1.0.0 everywhere", live)
	}
	if got := w.release(drill.ID); len(got.Stages) != 1 {
		t.Fatalf("drill ran %d stages, want only staging", len(got.Stages))
	}
}

func TestDrillThatPassesIsAFailureAndIsStillUndone(t *testing.T) {
	w := newWorld(t)
	w.run(w.push("1.0.0", healthy, false).ID)
	drill := w.push("1.0.0-drill.1", healthy, true) // a "broken" build the checks can't see
	w.run(drill.ID)

	view, _ := w.engine.Snapshot(you, w.now, nil)
	if proof := view.Services[0].Proof; proof == nil || proof.Caught {
		t.Fatalf("proof = %+v, want a recorded drill that was not caught", proof)
	}
	if live := w.live(); live[0] != "1.0.0" {
		t.Fatalf("staging runs %s, want the drill build taken back out", live[0])
	}
}

func TestOnlyAPersonCanSkipAWaitAndMustSayWhy(t *testing.T) {
	w := newWorld(t)
	w.run(w.push("1.0.0", healthy, false).ID)
	r := w.push("1.1.0", healthy, false)
	ctx := context.Background()
	w.engine.Tick(ctx, w.now) // staging is holding at 100%

	if err := w.engine.SkipWait(you, r.ID, " ", w.now); !isKind(err, engine.Invalid) {
		t.Fatalf("skip without a reason = %v, want invalid", err)
	}
	if err := w.engine.SkipWait(agent, r.ID, "in a hurry", w.now); !isKind(err, engine.Denied) {
		t.Fatalf("agent skip = %v, want denied", err)
	}
	if err := w.engine.SkipWait(you, r.ID, "staging is idle anyway", w.now); err != nil {
		t.Fatal(err)
	}
	w.engine.Tick(ctx, w.now)
	if got := w.release(r.ID); got.Stages[0].Status != engine.StageCompleted {
		t.Fatalf("staging = %s, want completed as soon as the hold was skipped", got.Stages[0].Status)
	}
}

func TestThePastCanBeReplayed(t *testing.T) {
	w := newWorld(t)
	w.run(w.push("1.0.0", healthy, false).ID)
	then := w.now
	w.now = w.now.Add(time.Hour)
	w.run(w.push("1.1.0", healthy, false).ID)

	past, err := w.engine.Snapshot(you, w.now, &then)
	if err != nil {
		t.Fatal(err)
	}
	if !past.Past || past.Services[0].Live[1] != "1.0.0" || len(past.Releases) != 1 {
		t.Fatalf("an hour ago: live %v with %d releases; want 1.0.0 and one release", past.Services[0].Live, len(past.Releases))
	}
	if n, err := w.engine.VerifyLedger(); err != nil || n == 0 {
		t.Fatalf("ledger: %d events, err %v", n, err)
	}
}

func TestRehearsalAnswersBothWaysAndRecordsNothing(t *testing.T) {
	w := newWorld(t)
	w.run(w.push("1.0.0", healthy, false).ID)
	before := len(w.log.Events())

	got, err := w.engine.Rehearse(context.Background(), "links", "", w.now)
	if err != nil {
		t.Fatal(err)
	}
	if got.Healthy.Outcome != engine.Completed || got.Healthy.Approvals != 1 {
		t.Fatalf("healthy run = %s with %d approvals, want completed with 1", got.Healthy.Outcome, got.Healthy.Approvals)
	}
	// staging 20 s, soak 30 s, production 20 s + 20 s
	if got.Healthy.Seconds != 90 {
		t.Fatalf("healthy run took %d s, want 90", got.Healthy.Seconds)
	}
	if got.Broken.Outcome != engine.RolledBack || !strings.Contains(got.Broken.Answer, "Production never sees it") {
		t.Fatalf("broken run = %s: %q", got.Broken.Outcome, got.Broken.Answer)
	}
	if after := len(w.log.Events()); after != before {
		t.Fatalf("rehearsal wrote %d events to the real ledger", after-before)
	}
	if split := w.staging.Split(driver.Workload{Target: "staging", Service: "links"}); split.Stable != healthy {
		t.Fatalf("rehearsal touched staging: %+v", split)
	}
}

func isKind(err error, kind engine.Kind) bool {
	var e *engine.Error
	return errors.As(err, &e) && e.Kind == kind
}

func TestAStageTakenBackAfterItFinishedStillDidItsSteps(t *testing.T) {
	w := newWorld(t)
	w.run(w.push("1.0.0", healthy, false).ID)
	r := w.push("1.1.0", healthy, false)
	ctx := context.Background()
	w.now, _ = w.engine.FastForward(ctx, r.ID, w.now, nil) // staging finishes; production waits for approval
	if err := w.engine.Rollback(you, r.ID, "not today", w.now); err != nil {
		t.Fatal(err)
	}
	w.engine.Tick(ctx, w.now.Add(time.Second))
	got := w.release(r.ID)
	if got.Status != engine.RolledBack || got.Stages[0].Status != engine.StageRolledBack {
		t.Fatalf("the release is %s with staging %s, want both rolled back", got.Status, got.Stages[0].Status)
	}
	// Staging was not where it ended: its step was done, then taken back.
	if step := got.Steps[0][0]; step.State != engine.StepDone {
		t.Fatalf("staging's step reads %q, want done: the release ended later, not there", step.State)
	}
	for _, step := range got.Steps[1] {
		if step.State != engine.StepSkipped {
			t.Fatalf("production's steps read %+v, want none of them reached", got.Steps[1])
		}
	}
}
