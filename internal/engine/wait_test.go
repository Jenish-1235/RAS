package engine_test

import (
	"context"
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

// quiet is an engine with one service on one stage whose target sees a
// request every ten seconds: never the 50 a check needs in a one-minute hold.
func quiet(t *testing.T, log *ledger.Log) *engine.Engine {
	t.Helper()
	target := simulator.New(0.1)
	e, err := engine.New(engine.Config{
		Services: []engine.Service{{Name: "api", ReleaseOn: "push", Path: []engine.StageSpec{
			{Name: "production", Target: "vms", Steps: []engine.Step{{Weight: 100, HoldSeconds: 60}}, Checks: []gates.Check{{Metric: gates.ErrorRate, Max: 1}}},
		}}},
		Actors: []policy.Actor{you, ci}, Ledger: log,
		Drivers: map[string]driver.Driver{"vms": target}, Meters: map[string]driver.Meter{"vms": target},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Adopt(you, engine.Version{Service: "api", Tag: "1.0.0", Ref: "old"}, start); err != nil {
		t.Fatal(err)
	}
	return e
}

func TestAStepWithTooLittleTrafficToJudgePausesFifteenMinutesAfterItsHold(t *testing.T) {
	e := quiet(t, ledger.Memory())
	ctx := context.Background()
	if _, err := e.PushVersion(ctx, ci, engine.Version{Service: "api", Tag: "1.1.0", Ref: healthy}, start); err != nil {
		t.Fatal(err)
	}
	for at := time.Duration(0); at <= 14*time.Minute; at += 30 * time.Second {
		e.Tick(ctx, start.Add(at))
	}
	if status, _ := sentence(t, e, start.Add(14*time.Minute)); status != engine.Progressing {
		t.Fatalf("%s 14 minutes in, want still holding: the wait has its 15 minutes once the hold is over", status)
	}
	later := start.Add(17 * time.Minute)
	e.Tick(ctx, later)
	status, says := sentence(t, e, later)
	if status != engine.Paused || !strings.HasPrefix(says, "Paused: at 100% on production, 15 min 0 s after its hold ended, only ") || !strings.HasSuffix(says, "of the 50 requests needed to judge it have come in. Resume to keep waiting, skip the wait to pass on what was seen, or roll back.") {
		t.Fatalf("%s: %q; want paused, with how much traffic came and what a person can do", status, says)
	}
}

func TestAStepPassedOnASkippedWaitSaysItWasNotJudged(t *testing.T) {
	log := ledger.Memory()
	e := quiet(t, log)
	ctx := context.Background()
	r, err := e.PushVersion(ctx, ci, engine.Version{Service: "api", Tag: "1.1.0", Ref: healthy}, start)
	if err != nil {
		t.Fatal(err)
	}
	e.Tick(ctx, start)
	e.Tick(ctx, start.Add(2*time.Minute))
	if err := e.SkipWait(you, r.ID, "nobody calls it yet", start.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	e.Tick(ctx, start.Add(2*time.Minute+time.Second))
	for _, ev := range log.Events() {
		if ev.Type == "step.passed" {
			if !strings.Contains(ev.Summary, "unjudged: a person skipped the wait with ") {
				t.Fatalf("the step passed saying %q, want it said that nobody judged it", ev.Summary)
			}
			return
		}
	}
	t.Fatal("the step never passed")
}

func TestAStageWaitingForAServiceNothingIsBringingPausesTheRelease(t *testing.T) {
	staging := &scripted{}
	e := shopOn(t, staging)
	ctx := context.Background()
	needs := []engine.Setting{{Name: "CATALOG_ADDR", From: "catalog"}}
	cart, err := e.PushVersion(ctx, ci, engine.Version{Service: "cart", Tag: "1.0.0", Ref: "cart-img", Listens: &engine.Listens{Port: 7070}, Settings: needs}, start)
	if err != nil {
		t.Fatal(err)
	}
	e.Tick(ctx, start)
	e.Tick(ctx, start.Add(14*time.Minute))
	if status, _ := sentence(t, e, start.Add(14*time.Minute)); status != engine.Progressing {
		t.Fatalf("%s, want waiting a while: the pipeline that brings the catalog may hand it over later", status)
	}
	later := start.Add(16 * time.Minute)
	e.Tick(ctx, later)
	if status, says := sentence(t, e, later); status != engine.Paused || says != "Paused: staging has no catalog, and no release of catalog is on its way there. Release catalog first, then resume." {
		t.Fatalf("%s: %q; want paused, saying what to release", status, says)
	}

	// Once a catalog is on its way, the cart waits for it again, for as long as it takes.
	if _, err := e.PushVersion(ctx, ci, engine.Version{Service: "catalog", Tag: "1.0.0", Ref: "catalog-img", Listens: &engine.Listens{Port: 3550}}, later); err != nil {
		t.Fatal(err)
	}
	if err := e.Resume(you, cart.ID, "", later); err != nil {
		t.Fatal(err)
	}
	staging.say(&driver.Pending{Detail: "0 of 1 hosts are ready"}) // the catalog takes its time
	e.Tick(ctx, later.Add(time.Second))
	e.Tick(ctx, later.Add(20*time.Minute))
	for _, r := range mustSnapshot(t, e, later.Add(20*time.Minute)).Releases {
		if r.ID == cart.ID && r.Status != engine.Progressing {
			t.Fatalf("the cart is %s while the catalog is on its way, want it waiting", r.Status)
		}
	}
}

func TestARollbackThatCannotGetThroughIsToldOnceAndKeepsTrying(t *testing.T) {
	w := newWorld(t)
	w.run(w.push("1.0.0", healthy, false).ID)
	r := w.push("1.1.0", healthy, false)
	ctx := context.Background()
	w.now, _ = w.engine.FastForward(ctx, r.ID, w.now, nil)
	if err := w.engine.Approve(you, r.ID, w.now); err != nil {
		t.Fatal(err)
	}
	w.engine.Tick(ctx, w.now)
	w.prod.SetDown(true)
	if err := w.engine.Rollback(you, r.ID, "abandon", w.now); err != nil {
		t.Fatal(err)
	}
	for _, after := range []time.Duration{0, 14 * time.Minute, 16 * time.Minute, 40 * time.Minute} {
		w.engine.Tick(ctx, w.now.Add(after))
	}
	var stuck []string
	for _, ev := range w.engine.News(0) {
		if ev.Type == "release.rollback_stuck" {
			stuck = append(stuck, ev.Summary)
		}
	}
	if len(stuck) != 1 || !strings.HasPrefix(stuck[0], "Rolling production back hasn't got through for 15 min 0 s (simulated outage)") || !strings.HasSuffix(stuck[0], "RAS keeps trying.") {
		t.Fatalf("people were told %q, want told once that the rollback is stuck and still going", stuck)
	}
	w.prod.SetDown(false)
	w.engine.Tick(ctx, w.now.Add(41*time.Minute))
	if got := w.release(r.ID); got.Status != engine.RolledBack {
		t.Fatalf("status = %s, want rolled back once the target answers", got.Status)
	}
}

func TestAScheduledRunThatDoesNotEndIsToldOnceAndNeverEndedForIt(t *testing.T) {
	staging, production := &scripted{}, &scripted{}
	e := platform(t, ledger.Memory(), staging, production)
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
	e.FastForward(ctx, r.ID, start, &you)

	production.job = &driver.Pending{Detail: "host a went quiet while running it; waiting for it"}
	hour := start.Add(24 * time.Hour)
	e.Tick(ctx, hour.Add(time.Second))
	asked := len(production.jobs)
	first := production.jobs[asked-1].ID
	for _, after := range []time.Duration{10 * time.Minute, 21 * time.Minute, 50 * time.Minute, 2 * time.Hour} {
		e.Tick(ctx, hour.Add(after))
	}
	var stuck []string
	for _, ev := range e.News(0) {
		switch ev.Type {
		case "job.stuck":
			stuck = append(stuck, ev.Summary)
		case "job.failed":
			t.Fatalf("the run was ended as failed (%q), want it waited for: the next would start beside it", ev.Summary)
		}
	}
	if len(stuck) != 1 || !strings.HasPrefix(stuck[0], "The digest job of api on production hasn't ended after 20 min 0 s (") {
		t.Fatalf("people were told %q, want told once that the run hasn't ended", stuck)
	}
	for _, run := range production.jobs[asked:] {
		if run.ID != first {
			t.Fatalf("asked for %s while %s hadn't ended, want runs never to overlap", run.ID, first)
		}
	}
}

func mustSnapshot(t *testing.T, e *engine.Engine, now time.Time) engine.View {
	t.Helper()
	view, err := e.Snapshot(you, now, nil)
	if err != nil {
		t.Fatal(err)
	}
	return view
}
