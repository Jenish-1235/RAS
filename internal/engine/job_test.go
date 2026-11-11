package engine_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Jenish-1235/ras/internal/engine"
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
