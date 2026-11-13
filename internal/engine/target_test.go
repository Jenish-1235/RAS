package engine_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Jenish-1235/ras/internal/engine"
	"github.com/Jenish-1235/ras/internal/ledger"
	"github.com/Jenish-1235/ras/internal/policy"
	"github.com/Jenish-1235/ras/pkg/driver"
)

// scripted is a target that answers Apply with whatever the test says next,
// and Run with whatever the test says a job does.
type scripted struct {
	mu      sync.Mutex
	answer  error
	applied []driver.Split
	job     error
	jobs    []driver.Job
	measure driver.Measure // what a load test measures here
	trials  []driver.Trial
}

func (s *scripted) Try(_ context.Context, _ driver.Workload, t driver.Trial) (driver.Measure, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.trials = append(s.trials, t)
	return s.measure, nil
}

func (s *scripted) Run(_ context.Context, _ driver.Workload, job driver.Job) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.jobs = append(s.jobs, job)
	return s.job
}

func (s *scripted) Apply(_ context.Context, _ driver.Workload, split driver.Split) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.applied = append(s.applied, split)
	return s.answer
}

func (s *scripted) say(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.answer = err
}

func (s *scripted) last() driver.Split {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.applied[len(s.applied)-1]
}

// fleet is an engine with one service on one scripted target, no checks.
func fleet(t *testing.T, log *ledger.Log, target *scripted) *engine.Engine {
	t.Helper()
	e, err := engine.New(engine.Config{
		Services: []engine.Service{{Name: "api", ReleaseOn: "push", Path: []engine.StageSpec{
			{Name: "production", Target: "vms", Steps: []engine.Step{{Weight: 25, HoldSeconds: 60}, {Weight: 100, HoldSeconds: 60}}},
		}}},
		Actors: []policy.Actor{you, ci}, Ledger: log, Drivers: map[string]driver.Driver{"vms": target},
	})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func sentence(t *testing.T, e *engine.Engine, now time.Time) (engine.Status, string) {
	t.Helper()
	view, err := e.Snapshot(you, now, nil)
	if err != nil {
		t.Fatal(err)
	}
	return view.Releases[0].Status, view.Releases[0].Explanation.Sentence
}

func TestATargetThatIsStillMovingIsWaitedForNotFailed(t *testing.T) {
	target := &scripted{}
	e := fleet(t, ledger.Memory(), target)
	ctx, now := context.Background(), start
	if err := e.Adopt(you, engine.Version{Service: "api", Tag: "1.0.0"}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := e.PushVersion(context.Background(), ci, engine.Version{Service: "api", Tag: "1.1.0"}, now); err != nil {
		t.Fatal(err)
	}

	target.say(&driver.Pending{Detail: "1 of 4 hosts are ready"})
	for range 30 { // far more than the five refusals that pause a release
		e.Tick(ctx, now)
		now = now.Add(time.Second)
	}
	status, says := sentence(t, e, now)
	if status != engine.Progressing || !strings.Contains(says, "1 of 4 hosts are ready") {
		t.Fatalf("%s: %q; want it still progressing and saying how far the hosts are", status, says)
	}

	target.say(nil)
	e.Tick(ctx, now)
	if _, says := sentence(t, e, now); !strings.Contains(says, "Holding production at 25%") {
		t.Fatalf("%q; want the hold to start once the hosts are ready", says)
	}
}

func TestATargetThatNeverGetsTherePausesForAPerson(t *testing.T) {
	target := &scripted{}
	e := fleet(t, ledger.Memory(), target)
	ctx, now := context.Background(), start
	if err := e.Adopt(you, engine.Version{Service: "api", Tag: "1.0.0"}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := e.PushVersion(context.Background(), ci, engine.Version{Service: "api", Tag: "1.1.0"}, now); err != nil {
		t.Fatal(err)
	}
	target.say(&driver.Pending{Detail: "0 of 4 hosts are ready"})
	e.Tick(ctx, now)
	e.Tick(ctx, now.Add(16*time.Minute))
	if status, says := sentence(t, e, now.Add(16*time.Minute)); status != engine.Paused || !strings.Contains(says, "took more than") {
		t.Fatalf("%s: %q; want paused after the target took too long", status, says)
	}
}

func TestAVersionTheTargetRejectsIsRolledBackWithNoOneAwake(t *testing.T) {
	target := &scripted{}
	e := fleet(t, ledger.Memory(), target)
	ctx, now := context.Background(), start
	if err := e.Adopt(you, engine.Version{Service: "api", Tag: "1.0.0", Ref: "old"}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := e.PushVersion(context.Background(), ci, engine.Version{Service: "api", Tag: "1.1.0", Ref: "new"}, now); err != nil {
		t.Fatal(err)
	}
	target.say(&driver.Rejected{Detail: "host a couldn't run it: it didn't answer its health check"})
	e.Tick(ctx, now)
	target.say(nil)
	e.Tick(ctx, now)

	status, says := sentence(t, e, now)
	if status != engine.RolledBack || !strings.Contains(says, "the new version couldn't run") || !strings.Contains(said(t, e, now), "host a couldn't run it") {
		t.Fatalf("%s: %q; want rolled back in a short sentence, with what the host said kept beside it", status, says)
	}
	if got := target.last(); got.Stable != "old" || got.Candidate != "" {
		t.Fatalf("last split = %+v, want everything back on the old version", got)
	}
}

func TestAdoptingARunningVersionMakesTheNextReleaseACanary(t *testing.T) {
	target := &scripted{}
	e := fleet(t, ledger.Memory(), target)
	ctx, now := context.Background(), start

	if err := e.Adopt(ci, engine.Version{Service: "api", Tag: "1.0.0"}, now); !isKind(err, engine.Denied) {
		t.Fatalf("a pipeline adopting = %v, want denied", err)
	}
	if err := e.Adopt(you, engine.Version{Service: "api", Tag: "1.0.0", Ref: "old"}, now); err != nil {
		t.Fatal(err)
	}
	if len(target.applied) != 0 {
		t.Fatalf("adopting deployed %v; it must deploy nothing", target.applied)
	}
	if _, err := e.PushVersion(context.Background(), ci, engine.Version{Service: "api", Tag: "1.1.0", Ref: "new"}, now); err != nil {
		t.Fatal(err)
	}
	e.Tick(ctx, now)
	if got := target.last(); got.Stable != "old" || got.Candidate != "new" || got.Weight != 25 {
		t.Fatalf("first split = %+v, want a 25%% canary against the adopted version", got)
	}
}

func TestAfterARestartEveryTargetIsToldItsSplitAgain(t *testing.T) {
	log, target := ledger.Memory(), &scripted{}
	e := fleet(t, log, target)
	ctx, now := context.Background(), start
	if err := e.Adopt(you, engine.Version{Service: "api", Tag: "1.0.0", Ref: "old"}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := e.PushVersion(context.Background(), ci, engine.Version{Service: "api", Tag: "1.1.0", Ref: "new"}, now); err != nil {
		t.Fatal(err)
	}
	e.Tick(ctx, now) // holding at 25%

	fresh := &scripted{} // a target that forgot everything, like a fleet after RAS restarts
	if err := fleet(t, log, fresh).Reassert(ctx); err != nil {
		t.Fatal(err)
	}
	if got := fresh.last(); got.Stable != "old" || got.Candidate != "new" || got.Weight != 25 {
		t.Fatalf("reasserted %+v, want the canary the release was holding at", got)
	}
}

func TestAFirstVersionThatFailsLeavesItsTargetOrderedToRunNothing(t *testing.T) {
	target := &scripted{}
	e := fleet(t, ledger.Memory(), target)
	ctx, now := context.Background(), start
	if _, err := e.PushVersion(ctx, ci, engine.Version{Service: "api", Tag: "1.0.0", Ref: "first"}, now); err != nil {
		t.Fatal(err)
	}
	target.say(&driver.Rejected{Detail: "host a couldn't run it"})
	e.Tick(ctx, now)
	target.say(nil)
	e.Tick(ctx, now)

	if got := target.last(); got.Stable != "" || got.Candidate != "" {
		t.Fatalf("last split = %+v, want an empty one: the target must stop being told to run a version RAS gave up on", got)
	}
	status, _ := sentence(t, e, now)
	if status != engine.RolledBack {
		t.Fatalf("status = %s, want rolled back", status)
	}
	if said := summaries(e); !strings.Contains(said, "runs nothing again: 1.0.0 was the first version there") {
		t.Fatalf("the ledger says %q, want it to say the stage runs nothing", said)
	}

	// After a restart RAS tells every target what it should serve. A version
	// it gave up on must not be among it.
	applied := len(target.applied)
	if err := e.Reassert(ctx); err != nil {
		t.Fatal(err)
	}
	if len(target.applied) != applied {
		t.Fatalf("after a restart the target was told %+v, want it told nothing: the failed version is not live", target.last())
	}
}

func TestATargetThatCannotStopAWorkloadKeepsTheFirstVersionAndSaysSo(t *testing.T) {
	target := &scripted{}
	e := fleet(t, ledger.Memory(), target)
	ctx, now := context.Background(), start
	if _, err := e.PushVersion(ctx, ci, engine.Version{Service: "api", Tag: "1.0.0", Ref: "first"}, now); err != nil {
		t.Fatal(err)
	}
	target.say(&driver.Rejected{Detail: "it throws on every request"})
	e.Tick(ctx, now)
	target.say(&driver.Kept{Detail: "a Worker can't be taken down by a release"})
	e.Tick(ctx, now)

	if status, _ := sentence(t, e, now); status != engine.RolledBack {
		t.Fatalf("status = %s, want rolled back: a target that keeps the version must not hold the rollback up", status)
	}
	if said := summaries(e); !strings.Contains(said, "keeps 1.0.0: nothing ran there before it, and a Worker can't be taken down") {
		t.Fatalf("the ledger says %q, want it to say the version stays and why", said)
	}
}

// summaries joins what the ledger recorded.
func summaries(e *engine.Engine) string {
	var said []string
	for _, event := range e.Events(you, "", "", 100, nil) {
		said = append(said, event.Summary)
	}
	return strings.Join(said, " | ")
}
