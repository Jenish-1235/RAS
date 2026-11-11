package engine_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Jenish-1235/ras/first-attempt/drivers/simulator"
	"github.com/Jenish-1235/ras/first-attempt/internal/artifact"
	"github.com/Jenish-1235/ras/first-attempt/internal/engine"
	"github.com/Jenish-1235/ras/first-attempt/internal/ledger"
	"github.com/Jenish-1235/ras/first-attempt/internal/policy"
	"github.com/Jenish-1235/ras/first-attempt/pkg/driver"
)

// shop is an engine that is handed builds, not names of builds: one service
// on two simulated targets, with a store for the builds.
type shop struct {
	t       *testing.T
	engine  *engine.Engine
	builds  *artifact.Store
	staging *simulator.Target
	prod    *simulator.Target
	now     time.Time
}

func newShop(t *testing.T, tweak func(*engine.Service)) *shop {
	t.Helper()
	builds, err := artifact.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := &shop{t: t, builds: builds, staging: simulator.New(100), prod: simulator.New(1000), now: start}
	hold := []engine.Step{{Weight: 50, HoldSeconds: 20}, {Weight: 100, HoldSeconds: 20}}
	service := engine.Service{
		Name: "shop",
		Path: []engine.StageSpec{{Name: "staging", Target: "staging", Steps: hold}, {Name: "production", Target: "production", Steps: hold}},
		SLO:  &engine.Objective{Availability: 99},
	}
	if tweak != nil {
		tweak(&service)
	}
	s.engine, err = engine.New(engine.Config{
		Services: []engine.Service{service}, Actors: []policy.Actor{you, ci, agent}, Ledger: ledger.Memory(), Builds: builds,
		Drivers: map[string]driver.Driver{"staging": s.staging, "production": s.prod},
		Meters:  map[string]driver.Meter{"staging": s.staging, "production": s.prod},
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// hand gives RAS a build that behaves as described, the way a pipeline does,
// and plays its release to the end.
func (s *shop) hand(tag, behavior string) *engine.Release {
	s.t.Helper()
	sum, _, err := s.builds.Put(strings.NewReader(behavior), 1<<10)
	if err != nil {
		s.t.Fatal(err)
	}
	r, err := s.engine.PushVersion(context.Background(), ci, engine.Version{Service: "shop", Tag: tag, Artifact: sum}, s.now)
	if err != nil {
		s.t.Fatal(err)
	}
	return r
}

func (s *shop) run(r *engine.Release) {
	s.now, _ = s.engine.FastForward(context.Background(), r.ID, s.now, &you)
	s.now = s.now.Add(time.Minute)
}

func (s *shop) view() engine.View {
	s.t.Helper()
	view, err := s.engine.Snapshot(you, s.now, nil)
	if err != nil {
		s.t.Fatal(err)
	}
	return view
}

func (s *shop) grant(actions ...policy.Action) {
	s.t.Helper()
	g := policy.Grant{Agent: agent.ID, Services: []string{"shop"}, Actions: actions, Expires: s.now.Add(24 * time.Hour)}
	if _, err := s.engine.Grant(you, g, s.now); err != nil {
		s.t.Fatal(err)
	}
}

func prodShop() driver.Workload { return driver.Workload{Target: "production", Service: "shop"} }

func TestAServiceNeedsOnlyANameAndWhereItRuns(t *testing.T) {
	s := newShop(t, func(svc *engine.Service) {
		svc.Path = []engine.StageSpec{{Name: "production", Target: "production"}}
	})
	svc := s.view().Services[0]
	if svc.ReleaseOn != "push" {
		t.Fatalf("releaseOn = %q, want push by default", svc.ReleaseOn)
	}
	stage := svc.Path[0]
	if len(stage.Steps) != 3 || stage.Steps[0].Weight != 10 || stage.Steps[2].Weight != 100 {
		t.Fatalf("steps = %+v, want 10, 50, 100 by default", stage.Steps)
	}
	if len(stage.Checks) != 2 || stage.Checks[0].MaxIncreasePercent == 0 || stage.Checks[0].IgnoreBelow == 0 {
		t.Fatalf("checks = %+v, want the two default comparisons with floors", stage.Checks)
	}
}

func TestRASUploadsTheBuildItIsHanded(t *testing.T) {
	s := newShop(t, nil)

	// Nothing is live, so nothing may be uploaded until each stage starts.
	first := s.hand("1.0.0", "sim:err=0.1,p95=50")
	if split := s.prod.Split(prodShop()); split.Stable != "" {
		t.Fatalf("production got %+v before its stage started", split)
	}
	s.run(first)
	if split := s.prod.Split(prodShop()); split.Stable != "sim:err=0.1,p95=50,v=1.0.0" {
		t.Fatalf("production runs %+v, want the build RAS uploaded for 1.0.0", split)
	}

	// With a version live, the next build is uploaded when it is handed over,
	// and the canary names both builds by what the target called them.
	second := s.hand("1.1.0", "sim:err=0.1,p95=60")
	s.now, _ = s.engine.FastForward(context.Background(), second.ID, s.now, nil)
	s.engine.Tick(context.Background(), s.now)
	s.run(second)
	if split := s.prod.Split(prodShop()); split.Stable != "sim:err=0.1,p95=50,v=1.0.0" || split.Candidate != "sim:err=0.1,p95=60,v=1.1.0" || split.Weight != 100 {
		t.Fatalf("production split = %+v, want 1.1.0 at 100%% over 1.0.0", split)
	}
}

func TestABuildRASDoesNotHoldIsRefused(t *testing.T) {
	s := newShop(t, nil)
	missing := engine.Version{Service: "shop", Tag: "1.0.0", Artifact: strings.Repeat("ab", 32)}
	if _, err := s.engine.PushVersion(context.Background(), ci, missing, s.now); !isKind(err, engine.Invalid) {
		t.Fatalf("err = %v, want the version refused because the build was never uploaded", err)
	}
	if got := len(s.view().Releases); got != 0 {
		t.Fatalf("%d releases started from a build RAS doesn't hold", got)
	}
}

func TestADrillBreaksACopyOfTheRunningBuildWithNoPipeline(t *testing.T) {
	s := newShop(t, func(svc *engine.Service) {
		svc.Drill = &engine.DrillSpec{Env: map[string]string{"err": "9"}}
		svc.Path[0].Checks = checks()
	})
	s.run(s.hand("1.0.0", "sim:err=0.1,p95=50"))

	drill, err := s.engine.Drill(context.Background(), you, "shop", "", s.now)
	if err != nil {
		t.Fatal(err)
	}
	if !drill.Drill || drill.Version.Tag != "1.0.0-drill.1" || len(drill.Stages) != 1 {
		t.Fatalf("drill = %s on %d stages, want a drill build of 1.0.0 on the first stage only", drill.Version.Tag, len(drill.Stages))
	}
	s.run(drill)

	svc := s.view().Services[0]
	if svc.Proof == nil || !svc.Proof.Caught {
		t.Fatalf("proof = %+v, want the broken copy caught", svc.Proof)
	}
	if svc.Live[0] != "1.0.0" || svc.Latest != "1.0.0" {
		t.Fatalf("after the drill staging runs %s and the latest version is %s; want 1.0.0 for both", svc.Live[0], svc.Latest)
	}
}

func TestADrillNeedsToKnowHowToBreakABuildAndToHoldTheBuild(t *testing.T) {
	plain := newShop(t, nil)
	plain.run(plain.hand("1.0.0", "sim:err=0.1"))
	if _, err := plain.engine.Drill(context.Background(), you, "shop", "", plain.now); !isKind(err, engine.Invalid) {
		t.Fatalf("drill with no drill settings = %v, want invalid", err)
	}

	named := newShop(t, func(svc *engine.Service) { svc.Drill = &engine.DrillSpec{Env: map[string]string{"err": "9"}} })
	r, err := named.engine.PushVersion(context.Background(), ci, engine.Version{Service: "shop", Tag: "1.0.0", Ref: "sim:err=0.1"}, named.now)
	if err != nil {
		t.Fatal(err)
	}
	named.run(r)
	if _, err := named.engine.Drill(context.Background(), you, "shop", "", named.now); !isKind(err, engine.Invalid) {
		t.Fatalf("drill of a build RAS only knows by name = %v, want invalid", err)
	}
}

func TestAReviewerCanStopAReleaseButNeverMoveIt(t *testing.T) {
	s := newShop(t, func(svc *engine.Service) { svc.Path[1].Approval = true })
	s.run(s.hand("1.0.0", "sim:err=0.1"))
	r := s.hand("1.1.0", "sim:err=0.1")
	s.now, _ = s.engine.FastForward(context.Background(), r.ID, s.now, nil) // waiting for approval

	if err := s.engine.Review(agent, r.ID, true, "Looks fine.", s.now); !isKind(err, engine.Denied) {
		t.Fatalf("review without a grant = %v, want denied", err)
	}
	s.grant(policy.Review)
	if err := s.engine.Review(agent, r.ID, true, "", s.now); !isKind(err, engine.Denied) {
		t.Fatalf("review with nothing to say = %v, want denied: an agent must give its reason", err)
	}
	if err := s.engine.Review(agent, r.ID, true, "Rehearsed it; a broken build is caught on staging.", s.now); err != nil {
		t.Fatal(err)
	}
	got := s.view().Releases[0]
	if got.Explanation.Needs != "approval" || len(got.Reviews) != 1 || !got.Reviews[0].Go {
		t.Fatalf("after a favorable review: needs %q, %d reviews; want it still waiting for a person", got.Explanation.Needs, len(got.Reviews))
	}
	if err := s.engine.Approve(agent, r.ID, s.now); !isKind(err, engine.Denied) {
		t.Fatalf("agent approval = %v, want denied even after its own review", err)
	}

	if err := s.engine.Review(agent, r.ID, false, "The error budget is nearly gone", s.now); err != nil {
		t.Fatal(err)
	}
	got = s.view().Releases[0]
	if got.Status != engine.Paused || !strings.Contains(got.Explanation.Sentence, "objected: The error budget is nearly gone.") {
		t.Fatalf("after an objection: %s, %q; want paused, saying who objected and why", got.Status, got.Explanation.Sentence)
	}
}

func TestAServiceThatBrokeItsPromiseReleasesOnlyWithAPerson(t *testing.T) {
	s := newShop(t, nil)
	s.run(s.hand("1.0.0", "sim:err=0.1"))
	ctx := context.Background()

	s.engine.Observe(ctx, s.now)
	health := s.view().Services[0].Health
	if health == nil || health.State != engine.Healthy || health.BudgetLeft == nil || *health.BudgetLeft < 80 {
		t.Fatalf("health = %+v, want healthy with most of the budget left", health)
	}

	s.prod.SetIncident(prodShop(), 3) // an outage no release caused; the objective allows 1%
	s.engine.Observe(ctx, s.now)
	if health := s.view().Services[0].Health; health.State != engine.Spent || *health.BudgetLeft != 0 {
		t.Fatalf("health = %+v, want the budget spent", health)
	}
	if headline := s.view().Headline; !strings.Contains(headline, "shop is out of error budget") {
		t.Fatalf("headline = %q, want it to lead with the broken promise", headline)
	}

	r := s.hand("1.1.0", "sim:err=0.1")
	if r.Guard == "" || !r.Stages[0].Approval || !r.Stages[1].Approval {
		t.Fatalf("guard %q, approvals %v/%v; want every stage to need a person", r.Guard, r.Stages[0].Approval, r.Stages[1].Approval)
	}
	s.now, _ = s.engine.FastForward(ctx, r.ID, s.now, nil)
	if got := s.view().Releases[0]; got.Explanation.Needs != "approval" || got.Stages[0].Status != engine.StagePending {
		t.Fatalf("%q; want it waiting for a person before the first stage", got.Explanation.Sentence)
	}
}

func TestRehearsingWhatAlreadyRunsRehearsesTheBuildAfterIt(t *testing.T) {
	s := newShop(t, nil) // default checks compare the new build with the old one
	s.run(s.hand("1.0.0", "sim:err=0.1"))

	got, err := s.engine.Rehearse(context.Background(), "shop", "", s.now)
	if err != nil {
		t.Fatal(err)
	}
	if got.Healthy.Outcome != engine.Completed {
		t.Fatalf("healthy run = %s, want completed", got.Healthy.Outcome)
	}
	if got.Broken.Outcome != engine.RolledBack {
		t.Fatalf("broken run = %s (%q); a broken build must not look fine because it was compared with itself", got.Broken.Outcome, got.Broken.Answer)
	}
	if got := len(s.view().Releases); got != 1 {
		t.Fatalf("rehearsal left %d releases behind, want only the real one", got)
	}
}

func TestADrillWaitsForARealReleaseAndOnlyCountsWhenItRanItsCourse(t *testing.T) {
	s := newShop(t, func(svc *engine.Service) {
		svc.Drill = &engine.DrillSpec{Env: map[string]string{"err": "9"}}
		svc.Path[0].Checks = checks()
	})
	s.run(s.hand("1.0.0", "sim:err=0.1,p95=50"))
	ctx := context.Background()

	// A real release is under way: a drill must not take its stage.
	real := s.hand("1.1.0", "sim:err=0.1,p95=50")
	if _, err := s.engine.Drill(ctx, you, "shop", "", s.now); !isKind(err, engine.Invalid) {
		t.Fatalf("drill during a release = %v, want it refused", err)
	}
	s.run(real)

	// A drill a person stops says nothing about the path, good or bad.
	drill, err := s.engine.Drill(ctx, you, "shop", "", s.now)
	if err != nil {
		t.Fatal(err)
	}
	s.engine.Tick(ctx, s.now)
	if err := s.engine.Rollback(you, drill.ID, "changed my mind", s.now); err != nil {
		t.Fatal(err)
	}
	s.run(drill)
	if proof := s.view().Services[0].Proof; proof != nil {
		t.Fatalf("proof = %+v after a drill a person stopped; want the path still untested", proof)
	}

	// One that runs its course does count.
	drill, err = s.engine.Drill(ctx, you, "shop", "", s.now)
	if err != nil {
		t.Fatal(err)
	}
	s.run(drill)
	if proof := s.view().Services[0].Proof; proof == nil || !proof.Caught {
		t.Fatalf("proof = %+v, want the path proven", proof)
	}
}

func TestWhatACallerIsHandedBackIsACopy(t *testing.T) {
	s := newShop(t, nil)
	r := s.hand("1.0.0", "sim:err=0.1")
	s.run(r)
	if r.Status != engine.Progressing || r.Stages[0].Status != engine.StagePending {
		t.Fatalf("the release handed back changed to %s/%s as the engine moved on; it must be a copy", r.Status, r.Stages[0].Status)
	}
}

func TestACallerCannotNameWhatATargetCallsABuild(t *testing.T) {
	s := newShop(t, nil)
	sum, _, _ := s.builds.Put(strings.NewReader("sim:err=0.1"), 1<<10)
	forged := engine.Version{Service: "shop", Tag: "1.0.0", Artifact: sum,
		Refs: map[string]string{"production": "someone-elses-build"}, Env: map[string]string{"err": "0"}}
	r, err := s.engine.PushVersion(context.Background(), ci, forged, s.now)
	if err != nil {
		t.Fatal(err)
	}
	s.run(r)
	if split := s.prod.Split(prodShop()); split.Stable != "sim:err=0.1,p95=80,v=1.0.0" {
		t.Fatalf("production runs %q, want the build RAS uploaded, not the name the caller supplied", split.Stable)
	}
}

func TestAStepWithChecksNeedsAHold(t *testing.T) {
	sim := simulator.New(10)
	_, err := engine.New(engine.Config{
		Services: []engine.Service{{Name: "shop", Path: []engine.StageSpec{{Name: "production", Target: "production", Steps: []engine.Step{{Weight: 100}}}}}},
		Ledger:   ledger.Memory(), Drivers: map[string]driver.Driver{"production": sim}, Meters: map[string]driver.Meter{"production": sim},
	})
	if err == nil || !strings.Contains(err.Error(), "needs a hold") {
		t.Fatalf("err = %v, want the settings refused: there would be nothing to measure", err)
	}
}
