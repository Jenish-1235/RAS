package engine_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Jenish-1235/ras/internal/engine"
	"github.com/Jenish-1235/ras/internal/gates"
	"github.com/Jenish-1235/ras/internal/ledger"
	"github.com/Jenish-1235/ras/internal/policy"
	"github.com/Jenish-1235/ras/pkg/driver"
)

// stepped is an engine with one service on one scripted target, whose one
// stage takes the given steps. No checks, so a hold passes when it is over.
func stepped(t *testing.T, target driver.Driver, steps ...engine.Step) *engine.Engine {
	t.Helper()
	e, err := engine.New(engine.Config{
		Services: []engine.Service{{Name: "api", ReleaseOn: "push", Path: []engine.StageSpec{
			{Name: "production", Target: "vms", Steps: steps},
		}}},
		Actors: []policy.Actor{you, ci}, Ledger: ledger.Memory(), Drivers: map[string]driver.Driver{"vms": target},
	})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

var (
	migrate = engine.Step{Run: "migrate"}
	toFull  = engine.Step{Weight: 100, HoldSeconds: 60}
	next    = engine.Version{Service: "api", Tag: "1.1.0", Ref: "new", Parts: map[string]string{"migrate": "new-migrate"}}
)

func TestAJobRunsToItsEndBeforeTheStageMovesAnyTraffic(t *testing.T) {
	target := &scripted{job: &driver.Pending{Detail: "host a is running it"}}
	e := stepped(t, target, migrate, toFull)
	ctx, now := context.Background(), start
	if err := e.Adopt(you, engine.Version{Service: "api", Tag: "1.0.0", Ref: "old"}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := e.PushVersion(ctx, ci, next, now); err != nil {
		t.Fatal(err)
	}

	e.Tick(ctx, now)
	e.Tick(ctx, now.Add(time.Second))
	if len(target.applied) != 0 {
		t.Fatalf("traffic moved to %+v while the job was still running", target.applied)
	}
	if _, says := sentence(t, e, now); says != "Running the migrate job on production: host a is running it." {
		t.Fatalf("says %q, want what is running and where", says)
	}
	if len(target.jobs) < 2 || target.jobs[0].Image != "new-migrate" || target.jobs[0].ID != target.jobs[1].ID {
		t.Fatalf("jobs = %+v, want the version's migrate part, asked for under one ID so it runs once", target.jobs)
	}

	target.job = nil
	e.Tick(ctx, now.Add(2*time.Second))
	if got := target.last(); got.Candidate != "new" || got.Weight != 100 {
		t.Fatalf("split = %+v, want traffic moved once the job finished", got)
	}
}

func TestAJobThatHasNotEndedAfterTwentyMinutesPausesTheReleaseForAPerson(t *testing.T) {
	target := &scripted{job: &driver.Pending{Detail: "host a went quiet while running it; waiting for it"}}
	e := stepped(t, target, migrate, toFull)
	ctx, now := context.Background(), start
	if err := e.Adopt(you, engine.Version{Service: "api", Tag: "1.0.0", Ref: "old"}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := e.PushVersion(ctx, ci, next, now); err != nil {
		t.Fatal(err)
	}
	e.Tick(ctx, now)
	e.Tick(ctx, now.Add(19*time.Minute))
	if status, _ := sentence(t, e, now.Add(19*time.Minute)); status == engine.Paused {
		t.Fatal("paused before the job had its 20 minutes")
	}
	later := now.Add(21 * time.Minute)
	e.Tick(ctx, later)
	status, says := sentence(t, e, later)
	if status != engine.Paused || says != "Paused: the migrate job on production hasn't ended after 20 min 0 s (host a went quiet while running it; waiting for it). Resume to keep waiting, or roll back." {
		t.Fatalf("%s: %q; want paused, saying what it waits for", status, says)
	}
	if len(target.applied) != 0 {
		t.Fatalf("traffic moved to %+v while the job may still be running", target.applied)
	}
}

func TestAJobThatFailsEndsTheReleaseAndTheVersionThereWasNeverTouched(t *testing.T) {
	target := &scripted{job: &driver.Rejected{Detail: `host a: relation "labs" already exists`}}
	e := stepped(t, target, migrate, toFull)
	ctx, now := context.Background(), start
	if err := e.Adopt(you, engine.Version{Service: "api", Tag: "1.0.0", Ref: "old"}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := e.PushVersion(ctx, ci, next, now); err != nil {
		t.Fatal(err)
	}
	e.Tick(ctx, now)

	status, says := sentence(t, e, now)
	if status != engine.RolledBack || says != "The migrate job failed on production. Every stage it touched is back on the version before." {
		t.Fatalf("%s: %q; want rolled back, in one short sentence", status, says)
	}
	if said := said(t, e, now); said != `host a: relation "labs" already exists` {
		t.Fatalf("said = %q, want what the job said kept beside the sentence, as it said it", said)
	}
	for _, split := range target.applied {
		if split.Candidate != "" || split.Stable != "old" {
			t.Fatalf("the target was told %+v, want it only ever told to keep the old version", split)
		}
	}
}

func TestAVersionThatCameWithoutAJobsPartIsRefusedWhenItIsHandedOver(t *testing.T) {
	e := stepped(t, &scripted{}, migrate, toFull)
	_, err := e.PushVersion(context.Background(), ci, engine.Version{Service: "api", Tag: "1.1.0", Ref: "new"}, start)
	if err == nil || !strings.Contains(err.Error(), "came without a part named migrate") || !strings.Contains(err.Error(), "-part migrate=IMAGE") {
		t.Fatalf("err = %v, want the missing part named, and how to hand it over", err)
	}
}

func TestAJobAfterTheTrafficMovedIsATestOfTheNewVersion(t *testing.T) {
	target := &scripted{}
	smoke := engine.Step{Run: "smoke"}
	e := stepped(t, target, toFull, smoke)
	ctx, now := context.Background(), start
	version := engine.Version{Service: "api", Tag: "1.0.0", Ref: "first", Parts: map[string]string{"smoke": "smoke-tests"}}
	if _, err := e.PushVersion(ctx, ci, version, now); err != nil {
		t.Fatal(err)
	}
	e.Tick(ctx, now)
	if len(target.jobs) != 0 {
		t.Fatalf("jobs = %+v, want the test to wait for the hold", target.jobs)
	}

	target.job = &driver.Rejected{Detail: "GET /health answered 500"}
	e.Tick(ctx, now.Add(61*time.Second))
	status, says := sentence(t, e, now.Add(61*time.Second))
	if status != engine.RolledBack || !strings.Contains(says, "The smoke job failed on production.") || said(t, e, now.Add(61*time.Second)) != "GET /health answered 500" {
		t.Fatalf("%s: %q; want a failed test to end the release, with what it said", status, says)
	}
}

func TestAFirstReleaseGoesStraightToFullAndStillRunsItsJobs(t *testing.T) {
	target := &scripted{}
	e := stepped(t, target, migrate, engine.Step{Weight: 25, HoldSeconds: 60}, toFull)
	ctx, now := context.Background(), start
	first := engine.Version{Service: "api", Tag: "1.0.0", Ref: "first", Parts: map[string]string{"migrate": "first-migrate"}}
	if _, err := e.PushVersion(ctx, ci, first, now); err != nil {
		t.Fatal(err)
	}
	e.Tick(ctx, now)
	if len(target.jobs) == 0 || target.jobs[0].Name != "migrate" {
		t.Fatalf("jobs = %+v, want the migration run on a first release too", target.jobs)
	}
	if got := target.last(); got.Stable != "first" || got.Candidate != "" {
		t.Fatalf("split = %+v, want the first version at 100%% with no canary step", got)
	}
}

// mover is a target that moves traffic and can do nothing else.
type mover struct{}

func (mover) Apply(context.Context, driver.Workload, driver.Split) error { return nil }

func TestAPathIsRefusedWhenItsStepsCannotWork(t *testing.T) {
	cases := map[string]struct {
		target driver.Driver
		steps  []engine.Step
		says   string
	}{
		"a job on a target that can't run jobs": {mover{}, []engine.Step{migrate, toFull}, "can't run jobs"},
		"a job that is also a weight":           {&scripted{}, []engine.Step{{Run: "migrate", Weight: 50}, toFull}, "has only its name"},
		"a job with a name that isn't one":      {&scripted{}, []engine.Step{{Run: "Migrate DB"}, toFull}, "has only its name"},
		"jobs and no traffic step":              {&scripted{}, []engine.Step{migrate}, "must end at 100"},
		"traffic that stops short of all of it": {&scripted{}, []engine.Step{migrate, {Weight: 50, HoldSeconds: 60}}, "must end at 100"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := engine.New(engine.Config{
				Services: []engine.Service{{Name: "api", Path: []engine.StageSpec{{Name: "production", Target: "vms", Steps: c.steps}}}},
				Actors:   []policy.Actor{you}, Ledger: ledger.Memory(), Drivers: map[string]driver.Driver{"vms": c.target},
			})
			if err == nil || !strings.Contains(err.Error(), c.says) {
				t.Fatalf("err = %v, want it to say %q", err, c.says)
			}
		})
	}
}

func TestRetiringAServiceStopsItEverywhereAndForgetsItWasLive(t *testing.T) {
	target := &scripted{}
	e := fleet(t, ledger.Memory(), target)
	ctx, now := context.Background(), start
	if err := e.Adopt(you, engine.Version{Service: "api", Tag: "1.0.0", Ref: "old"}, now); err != nil {
		t.Fatal(err)
	}
	if err := e.Retire(ctx, ci, "api", "the lab is being rebuilt", now); err == nil {
		t.Fatal("a pipeline retired a service")
	}
	if err := e.Retire(ctx, you, "api", " ", now); err == nil {
		t.Fatal("a service was retired without a reason")
	}
	if err := e.Retire(ctx, you, "api", "the lab is being rebuilt", now); err != nil {
		t.Fatal(err)
	}
	if got := target.last(); got.Stable != "" || got.Candidate != "" {
		t.Fatalf("the target was told %+v, want it told to run nothing", got)
	}

	// Nothing is live, so a restart orders nothing back, and the next
	// version is a first release: straight to 100%, with no canary.
	applied := len(target.applied)
	if err := e.Reassert(ctx); err != nil || len(target.applied) != applied {
		t.Fatalf("after retiring, a restart told the target %+v (%v), want nothing", target.last(), err)
	}
	if _, err := e.PushVersion(ctx, ci, engine.Version{Service: "api", Tag: "2.0.0", Ref: "fresh"}, now); err != nil {
		t.Fatal(err)
	}
	e.Tick(ctx, now)
	if got := target.last(); got.Stable != "fresh" || got.Candidate != "" {
		t.Fatalf("split = %+v, want the next version released as the first one there", got)
	}
}

func TestAServiceWithAReleaseUnderWayCannotBeRetired(t *testing.T) {
	target := &scripted{}
	e := fleet(t, ledger.Memory(), target)
	ctx, now := context.Background(), start
	if _, err := e.PushVersion(ctx, ci, engine.Version{Service: "api", Tag: "1.0.0", Ref: "first"}, now); err != nil {
		t.Fatal(err)
	}
	e.Tick(ctx, now)
	if err := e.Retire(ctx, you, "api", "changed my mind", now); err == nil || !strings.Contains(err.Error(), "release under way") {
		t.Fatalf("err = %v, want it refused while a release is moving", err)
	}
}

// states returns the state of each step of a release's first stage, as the
// engine's view gives them.
func states(t *testing.T, e *engine.Engine, now time.Time) []engine.StepState {
	t.Helper()
	view, err := e.Snapshot(you, now, nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []engine.StepState
	for _, step := range view.Releases[0].Steps[0] {
		got = append(got, step.State)
	}
	return got
}

func TestTheViewGivesEachStepItsStateAndHowLongItTook(t *testing.T) {
	target := &scripted{job: &driver.Pending{Detail: "host a is running it"}}
	e := stepped(t, target, migrate, engine.Step{Weight: 50, HoldSeconds: 60}, toFull)
	ctx, now := context.Background(), start
	if err := e.Adopt(you, engine.Version{Service: "api", Tag: "1.0.0", Ref: "old"}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := e.PushVersion(ctx, ci, next, now); err != nil {
		t.Fatal(err)
	}
	e.Tick(ctx, now)
	if got := states(t, e, now); !slices.Equal(got, []engine.StepState{engine.StepNow, engine.StepNext, engine.StepNext}) {
		t.Fatalf("while the job runs: %v, want the job now and the traffic steps next", got)
	}

	target.job = nil
	e.Tick(ctx, now.Add(4*time.Second))
	view, _ := e.Snapshot(you, now.Add(4*time.Second), nil)
	if step := view.Releases[0].Steps[0][0]; step.State != engine.StepDone || step.Run != "migrate" || step.Seconds != 4 {
		t.Fatalf("the job once it finished: %+v, want it done after 4 seconds", step)
	}

	target.answer = &driver.Rejected{Detail: "host a couldn't run it"}
	if err := e.Rollback(you, view.Releases[0].ID, "changed my mind", now.Add(5*time.Second)); err != nil {
		t.Fatal(err)
	}
	target.answer = nil
	e.Tick(ctx, now.Add(6*time.Second))
	if got := states(t, e, now.Add(6*time.Second)); !slices.Equal(got, []engine.StepState{engine.StepDone, engine.StepStopped, engine.StepSkipped}) {
		t.Fatalf("after a person rolled it back: %v, want the job done, the step it was on stopped and the rest skipped", got)
	}
}

// said returns what the target or a job said when the newest release failed.
func said(t *testing.T, e *engine.Engine, now time.Time) string {
	t.Helper()
	view, err := e.Snapshot(you, now, nil)
	if err != nil {
		t.Fatal(err)
	}
	return view.Releases[0].Said
}

func TestAScheduledJobRunsAgainstTheLiveVersionOnceEachTimeItIsDue(t *testing.T) {
	log, staging, production := ledger.Memory(), &scripted{}, &scripted{}
	e := platform(t, log, staging, production)
	ctx := context.Background()
	if _, err := e.Attach(you, []engine.Service{{Name: "api"}}, "", start); err != nil {
		t.Fatal(err)
	}
	build := engine.Version{Service: "api", Tag: "1.0.0", Ref: "img", Listens: &engine.Listens{Port: 8080},
		Parts: map[string]string{"digest": "img-digest"},
		Jobs:  []engine.Job{{Name: "digest", Every: 3600, On: []string{"production"}}}}
	r, err := e.PushVersion(ctx, ci, build, start)
	if err != nil {
		t.Fatal(err)
	}
	// It is no step of the release: a release moves traffic, a schedule doesn't.
	for _, st := range r.Stages {
		if len(st.Steps) != 1 || st.Steps[0].Run != "" {
			t.Fatalf("%s does %+v, want only its traffic", st.Name, st.Steps)
		}
	}
	e.FastForward(ctx, r.ID, start, &you)

	asked := func() int { return len(production.jobs) }
	hour := start.Add(24 * time.Hour) // on the hour, a day on: well after the release
	before := asked()
	e.Tick(ctx, hour.Add(time.Second))
	e.Tick(ctx, hour.Add(10*time.Minute))
	if asked() != before+1 {
		t.Fatalf("the job was asked for %d times in one hour, want once", asked()-before)
	}
	run := production.jobs[asked()-1]
	if run.Image != "img-digest" || run.Spec.HostPort == 0 || !strings.HasPrefix(run.ID, "api/digest/production/") {
		t.Fatalf("ran %+v, want the live version's part, run the way that version runs", run)
	}
	if len(staging.jobs) != 0 {
		t.Fatalf("staging ran %+v, and the job names production only", staging.jobs)
	}

	// A run still going when the next is due is finished first.
	production.job = &driver.Pending{Detail: "running"}
	e.Tick(ctx, hour.Add(time.Hour))
	slow := production.jobs[asked()-1].ID
	e.Tick(ctx, hour.Add(2*time.Hour))
	if again := production.jobs[asked()-1].ID; again != slow {
		t.Fatalf("asked for %s while %s was still running, want runs never to overlap", again, slow)
	}
	production.job = nil
	e.Tick(ctx, hour.Add(2*time.Hour+time.Second))
	e.Tick(ctx, hour.Add(2*time.Hour+2*time.Second))
	if next := production.jobs[asked()-1].ID; next == slow {
		t.Fatal("the run that was due meanwhile never started")
	}

	// A run that fails is recorded, told, and not tried again before the next is due.
	production.job = &driver.Rejected{Detail: "exit status 1: no space left"}
	told := e.Recorded()
	e.Tick(ctx, hour.Add(3*time.Hour))
	failed := asked()
	e.Tick(ctx, hour.Add(3*time.Hour+time.Minute))
	news := e.News(told)
	if asked() != failed || len(news) != 1 || news[0].Summary != "The digest job of api failed on production. exit status 1: no space left" {
		t.Fatalf("asked %d more times and told %+v, want one failure told and no second try", asked()-failed, news)
	}

	// After a restart the runs that ended are known from the ledger.
	production.job = nil
	restarted := platform(t, log, staging, production)
	restarted.Tick(ctx, hour.Add(3*time.Hour+2*time.Minute))
	if asked() != failed {
		t.Fatal("a run that had ended was started again after a restart")
	}
}

func TestAScheduledJobThatCouldNeverRunIsRefusedWhenItIsHandedOver(t *testing.T) {
	e := platform(t, ledger.Memory(), &scripted{}, &scripted{})
	if _, err := e.Attach(you, []engine.Service{{Name: "api"}}, "", start); err != nil {
		t.Fatal(err)
	}
	for want, job := range map[string]engine.Job{
		"between a minute and 30 days": {Name: "digest", Every: 30},
		"no moment of a release":       {Name: "digest", Every: 3600, After: true},
		"without a part named report":  {Name: "report", Every: 3600},
	} {
		build := engine.Version{Service: "api", Tag: "1.0.0", Ref: "img", Parts: map[string]string{"digest": "img-digest"}, Jobs: []engine.Job{job}}
		if _, err := e.PushVersion(context.Background(), ci, build, start); !isKind(err, engine.Invalid) || !strings.Contains(err.Error(), want) {
			t.Errorf("got %v, want a refusal about %q", err, want)
		}
	}
}

func TestALoadTestHoldsEachVersionAgainstTheOneBefore(t *testing.T) {
	staging, production := &scripted{measure: driver.Measure{Requests: 600, P50: 8, P95: 20, P99: 31}}, &scripted{}
	e := platform(t, ledger.Memory(), staging, production)
	ctx := context.Background()
	if _, err := e.Attach(you, []engine.Service{{Name: "api"}}, "", start); err != nil {
		t.Fatal(err)
	}
	build := func(tag string) engine.Version {
		return engine.Version{Service: "api", Tag: tag, Ref: "img-" + tag, Listens: &engine.Listens{Port: 8080, Health: "/healthz"},
			Trial: &engine.Trial{Path: "/healthz", Rate: 30, Seconds: 20, On: []string{"staging"}}}
	}
	release := func(tag string, at time.Time) (engine.ReleaseView, time.Time) {
		t.Helper()
		r, err := e.PushVersion(ctx, ci, build(tag), at)
		if err != nil {
			t.Fatal(err)
		}
		end, _ := e.FastForward(ctx, r.ID, at, &you)
		view, _ := e.Snapshot(you, end, nil)
		return view.Releases[0], end
	}

	first, now := release("1.0.0", start)
	if steps := first.Stages[0].Steps; len(steps) != 2 || steps[1].Run != "load test" || len(first.Stages[1].Steps) != 1 {
		t.Fatalf("staging does %+v and production %+v, want the load test after staging's traffic and nowhere else", first.Stages[0].Steps, first.Stages[1].Steps)
	}
	if first.Status != engine.Completed || len(staging.trials) == 0 || staging.trials[0].Rate != 30 || staging.trials[0].Spec.HostPort == 0 {
		t.Fatalf("the first version is %s after trials %+v, want it live: there is nothing before it to be slower than", first.Status, staging.trials)
	}

	// A version that answers much slower under the same load goes back.
	staging.measure = driver.Measure{Requests: 600, P50: 30, P95: 64, P99: 90}
	slow, now := release("1.1.0", now.Add(time.Minute))
	if slow.Status != engine.RolledBack || !strings.Contains(slow.Explanation.Sentence, "p95 was 64.0 ms, and 20.0 ms for the version before") {
		t.Fatalf("the slow version is %s: %q, want it rolled back for being slower", slow.Status, slow.Explanation.Sentence)
	}
	// One that drops requests goes back whatever its speed.
	staging.measure = driver.Measure{Requests: 600, ErrorRate: 3.5, P50: 8, P95: 19, P99: 30}
	failing, now := release("1.2.0", now.Add(time.Minute))
	if failing.Status != engine.RolledBack || !strings.Contains(failing.Explanation.Sentence, "3.50% of requests failed") {
		t.Fatalf("the failing version is %s: %q, want it rolled back for its failures", failing.Status, failing.Explanation.Sentence)
	}
	// A little slower is not a regression, and it is held against the last
	// version that passed, not the ones that were rolled back.
	staging.measure = driver.Measure{Requests: 600, P50: 9, P95: 24, P99: 35}
	fine, now := release("1.3.0", now.Add(time.Minute))
	if fine.Status != engine.Completed {
		t.Fatalf("a version 4 ms slower is %s: %q, want it live", fine.Status, fine.Explanation.Sentence)
	}

	view, _ := e.Snapshot(you, now, nil)
	runs := view.Services[0].Trials
	if len(runs) != 4 || !runs[0].Passed || runs[1].Passed || runs[2].Passed || !runs[3].Passed || runs[3].Before == nil || runs[3].Before.P95 != 20 {
		t.Fatalf("its load tests read %+v, want all four, each with how it went and what it was held against", runs)
	}
}

func TestALoadTestThatCouldNeverRunIsRefusedWhenItIsHandedOver(t *testing.T) {
	e := platform(t, ledger.Memory(), &scripted{}, &scripted{})
	if _, err := e.Attach(you, []engine.Service{{Name: "api"}}, "", start); err != nil {
		t.Fatal(err)
	}
	listens := &engine.Listens{Port: 8080}
	for want, build := range map[string]engine.Version{
		"answers on none":         {Trial: &engine.Trial{Path: "/", Rate: 10, Seconds: 10, On: []string{"staging"}}},
		"between 1 and 500 times": {Listens: listens, Trial: &engine.Trial{Path: "/", Rate: 5000, Seconds: 10, On: []string{"staging"}}},
		"names the stages":        {Listens: listens, Trial: &engine.Trial{Path: "/", Rate: 10, Seconds: 10}},
		"isn't a stage api goes":  {Listens: listens, Trial: &engine.Trial{Path: "/", Rate: 10, Seconds: 10, On: []string{"qa"}}},
	} {
		build.Service, build.Tag, build.Ref = "api", "1.0.0", "img"
		if _, err := e.PushVersion(context.Background(), ci, build, start); !isKind(err, engine.Invalid) || !strings.Contains(err.Error(), want) {
			t.Errorf("got %v, want a refusal about %q", err, want)
		}
	}
}

func TestNothingAVersionHoldsCanStopTheEngine(t *testing.T) {
	ctx := context.Background()
	// "load test" is RAS's own step, so no job may be called that.
	e := stepped(t, &scripted{}, toFull)
	posing := engine.Version{Service: "api", Tag: "1.0.0", Ref: "img", Parts: map[string]string{"load test": "img"}, Jobs: []engine.Job{{Name: "load test"}}}
	if _, err := e.PushVersion(ctx, ci, posing, start); !isKind(err, engine.Invalid) {
		t.Fatalf("got %v, want a job named like RAS's own step refused", err)
	}
	// An adopted version is held to what a pushed one is.
	often := engine.Version{Service: "api", Tag: "1.0.0", Ref: "img", Parts: map[string]string{"digest": "img"}, Jobs: []engine.Job{{Name: "digest", Every: 1}}}
	if err := e.Adopt(you, often, start); !isKind(err, engine.Invalid) {
		t.Fatalf("got %v, want a job every second refused", err)
	}
}

func TestARehearsalGoesThroughALoadTest(t *testing.T) {
	staging := &scripted{measure: driver.Measure{Requests: 600, P50: 8, P95: 20, P99: 31}}
	e := platform(t, ledger.Memory(), staging, &scripted{})
	if _, err := e.Attach(you, []engine.Service{{Name: "api"}}, "", start); err != nil {
		t.Fatal(err)
	}
	v := engine.Version{Service: "api", Tag: "1.0.0", Ref: "img", Listens: &engine.Listens{Port: 8080, Health: "/healthz"}, OnRequest: true,
		Trial: &engine.Trial{Path: "/healthz", Rate: 30, Seconds: 20, On: []string{"staging"}}}
	if _, err := e.PushVersion(context.Background(), ci, v, start); err != nil {
		t.Fatal(err)
	}
	rehearsal, err := e.Rehearse(context.Background(), "api", "1.0.0", start)
	if err != nil || rehearsal.Healthy.Outcome != engine.Completed {
		t.Fatalf("the healthy rehearsal ended %s, %v; want it through the load test to the end", rehearsal.Healthy.Outcome, err)
	}
}

// applyOnly is a target that moves traffic and does nothing else.
type applyOnly struct{}

func (applyOnly) Apply(context.Context, driver.Workload, driver.Split) error { return nil }

func TestATargetChangedUnderAReleasePausesItAndStopsNothing(t *testing.T) {
	ctx, now := context.Background(), start
	log := ledger.Memory()
	before := platform(t, log, &scripted{job: &driver.Pending{Detail: "running"}}, &scripted{})
	if _, err := before.Attach(you, []engine.Service{{Name: "api"}}, "", now); err != nil {
		t.Fatal(err)
	}
	v := engine.Version{Service: "api", Tag: "1.0.0", Ref: "img", Parts: map[string]string{"migrate": "img-migrate"}, Jobs: []engine.Job{{Name: "migrate"}}}
	if _, err := before.PushVersion(ctx, ci, v, now); err != nil {
		t.Fatal(err)
	}
	before.Tick(ctx, now)
	// RAS starts again with settings where staging runs no jobs.
	after := platform(t, log, applyOnly{}, &scripted{})
	for i := range 6 {
		after.Tick(ctx, now.Add(time.Duration(i+1)*time.Second))
	}
	view, _ := after.Snapshot(you, now.Add(time.Minute), nil)
	if r := view.Releases[0]; r.Status != engine.Paused {
		t.Fatalf("the release is %s, want it paused for a person", r.Status)
	}
}

// unread is a meter that can't be read.
type unread struct{}

func (unread) Sample(context.Context, driver.Workload, string, time.Duration) (driver.Sample, error) {
	return driver.Sample{}, errors.New("the metrics store is down")
}

func TestAWaitEndedEarlyNeverPassesAStepItsNumbersCantJudge(t *testing.T) {
	ctx, now := context.Background(), start
	e, err := engine.New(engine.Config{
		Services: []engine.Service{{Name: "api", ReleaseOn: "push", Path: []engine.StageSpec{{Name: "production", Target: "vms", Steps: []engine.Step{toFull},
			Checks: []gates.Check{{Metric: gates.ErrorRate, Max: 1}}}}}},
		Actors: []policy.Actor{you, ci}, Ledger: ledger.Memory(),
		Drivers: map[string]driver.Driver{"vms": &scripted{}}, Meters: map[string]driver.Meter{"vms": unread{}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Adopt(you, engine.Version{Service: "api", Tag: "1.0.0", Ref: "old"}, now); err != nil {
		t.Fatal(err)
	}
	r, err := e.PushVersion(ctx, ci, engine.Version{Service: "api", Tag: "1.1.0", Ref: "new"}, now)
	if err != nil {
		t.Fatal(err)
	}
	e.Tick(ctx, now)
	if err := e.SkipWait(you, r.ID, "we are in a hurry", now); err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		e.Tick(ctx, now.Add(time.Duration(i+1)*time.Minute))
	}
	view, _ := e.Snapshot(you, now.Add(4*time.Minute), nil)
	if st := view.Releases[0].Stages[0]; st.Status == engine.StageCompleted {
		t.Fatal("production passed with no number read")
	}
}

func TestARestartDuringAFirstDeployTellsTheTargetAgain(t *testing.T) {
	ctx, now := context.Background(), start
	log := ledger.Memory()
	config := func(target driver.Driver) engine.Config {
		return engine.Config{
			Services: []engine.Service{{Name: "api", ReleaseOn: "push", Path: []engine.StageSpec{{Name: "production", Target: "vms", Steps: []engine.Step{toFull}}}}},
			Actors:   []policy.Actor{you, ci}, Ledger: log, Drivers: map[string]driver.Driver{"vms": target},
		}
	}
	before, err := engine.New(config(&scripted{}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := before.PushVersion(ctx, ci, engine.Version{Service: "api", Tag: "1.0.0", Ref: "first"}, now); err != nil {
		t.Fatal(err)
	}
	before.Tick(ctx, now) // the whole of production runs it, and holds
	// RAS starts again; the target remembers nothing.
	forgetful := &scripted{}
	after, err := engine.New(config(forgetful))
	if err != nil {
		t.Fatal(err)
	}
	if err := after.Reassert(ctx); err != nil {
		t.Fatal(err)
	}
	if len(forgetful.applied) == 0 || forgetful.applied[0].Stable != "first" {
		t.Fatalf("after the restart the target was told %+v, want the version being deployed", forgetful.applied)
	}
}

func TestAScheduledRunStillGoingAfterARestartIsFinishedBeforeTheNext(t *testing.T) {
	ctx, now := context.Background(), start
	log := ledger.Memory()
	config := func(target driver.Driver) engine.Config {
		return engine.Config{
			Services: []engine.Service{{Name: "api", ReleaseOn: "push", Path: []engine.StageSpec{{Name: "production", Target: "vms", Steps: []engine.Step{toFull}}}}},
			Actors:   []policy.Actor{you, ci}, Ledger: log, Drivers: map[string]driver.Driver{"vms": target},
		}
	}
	busy := &scripted{job: &driver.Pending{Detail: "host a is running it"}}
	before, err := engine.New(config(busy))
	if err != nil {
		t.Fatal(err)
	}
	digest := engine.Version{Service: "api", Tag: "1.0.0", Ref: "img", Parts: map[string]string{"digest": "img-digest"}, Jobs: []engine.Job{{Name: "digest", Every: 3600}}}
	if err := before.Adopt(you, digest, now); err != nil {
		t.Fatal(err)
	}
	before.Tick(ctx, now)
	if len(busy.jobs) == 0 {
		t.Fatal("the scheduled run was never asked for")
	}
	first := busy.jobs[0].ID

	// RAS starts again after the next run is due, while the first still goes.
	after, err := engine.New(config(busy))
	if err != nil {
		t.Fatal(err)
	}
	after.Tick(ctx, now.Add(2*time.Hour))
	if asked := busy.jobs[len(busy.jobs)-1].ID; asked != first {
		t.Fatalf("after the restart %s was asked for, want %s, still going, finished first: runs never overlap", asked, first)
	}
}

func TestAJobOfTheServicesOwnImageIsRunWithItsCommand(t *testing.T) {
	target := &scripted{}
	e := stepped(t, target, toFull)
	ctx, now := context.Background(), start
	if err := e.Adopt(you, engine.Version{Service: "api", Tag: "1.0.0", Ref: "old"}, now); err != nil {
		t.Fatal(err)
	}
	v := engine.Version{Service: "api", Tag: "1.1.0", Ref: "img", Parts: map[string]string{"migrate": "img"}, Jobs: []engine.Job{{Name: "migrate", Command: []string{"api", "migrate"}}}}
	if _, err := e.PushVersion(ctx, ci, v, now); err != nil {
		t.Fatal(err)
	}
	e.Tick(ctx, now)
	if len(target.jobs) == 0 || target.jobs[0].Image != "img" || strings.Join(target.jobs[0].Command, " ") != "api migrate" {
		t.Fatalf("the target was asked to run %+v, want the service's own image with the job's command", target.jobs)
	}
}
