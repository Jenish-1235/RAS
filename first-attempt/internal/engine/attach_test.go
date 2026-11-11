package engine_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Jenish-1235/ras/first-attempt/internal/engine"
	"github.com/Jenish-1235/ras/first-attempt/internal/ledger"
	"github.com/Jenish-1235/ras/first-attempt/internal/policy"
	"github.com/Jenish-1235/ras/first-attempt/pkg/driver"
)

// described is a scripted target that must be told how a service runs.
type described struct {
	scripted
	refuses string            // the one service it can't run
	how     map[string]string // by service: what it was last told
}

func (d *described) Configure(w driver.Workload, how json.RawMessage) error {
	if w.Service == d.refuses {
		return errors.New("it publishes a port another service holds")
	}
	d.how[w.Service] = string(how)
	return nil
}

var storefront = &engine.Origin{ID: "5", Path: "lab/shop"}

// platform is an engine with no service of its own and a path every
// attached service takes: staging, then production.
func platform(t *testing.T, log *ledger.Log, staging, production driver.Driver) *engine.Engine {
	t.Helper()
	full := []engine.Step{{Weight: 100, HoldSeconds: 60}}
	e, err := engine.New(engine.Config{
		Path: []engine.StageSpec{
			{Name: "staging", Target: "staging", Steps: full},
			{Name: "production", Target: "production", Steps: full},
		},
		Actors: []policy.Actor{you, ci, agent}, Ledger: log,
		Drivers: map[string]driver.Driver{"staging": staging, "production": production},
	})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func newTarget() *described { return &described{how: map[string]string{}} }

func TestAnAttachedServiceIsReleasedAtOnceAndIsStillThereAfterARestart(t *testing.T) {
	log, staging, production := ledger.Memory(), newTarget(), newTarget()
	e := platform(t, log, staging, production)
	ctx, now := context.Background(), start

	how := `{"container":{"publish":["7070:7070"]},"health":"tcp://127.0.0.1:7070"}`
	attached, err := e.Attach(you, []engine.Service{{Name: "cart", Origin: storefront, Run: json.RawMessage(how)}}, now)
	if err != nil {
		t.Fatal(err)
	}
	if got := attached[0].Path; len(got) != 2 || got[0].Name != "staging" || got[1].Target != "production" {
		t.Fatalf("path = %+v, want the platform's", got)
	}
	if staging.how["cart"] != how || production.how["cart"] != how {
		t.Fatalf("the targets were told %q and %q, want how cart runs", staging.how["cart"], production.how["cart"])
	}
	if path, services := e.BuiltFrom("5"); path != "lab/shop" || !slices.Equal(services, []string{"cart"}) {
		t.Fatalf("project 5 builds %v as %q, want cart from lab/shop", services, path)
	}

	// The project's pipeline hands over a build, and it goes down the path.
	pipeline := policy.Actor{ID: "forge:5", Name: "lab/shop pipeline", Kind: policy.CI, Services: []string{"cart"}}
	r, err := e.PushVersion(ctx, pipeline, engine.Version{Service: "cart", Tag: "1.0.0", Ref: "img"}, now)
	if err != nil {
		t.Fatal(err)
	}
	e.FastForward(ctx, r.ID, now, &you)
	if got := production.last(); got.Stable != "img" {
		t.Fatalf("production serves %+v, want the attached service's build", got)
	}

	// A rehearsal plays it on a copy of the ledger, like any other service.
	if rehearsal, err := e.Rehearse(ctx, "cart", "", now); err != nil || rehearsal.Healthy.Outcome != engine.Completed {
		t.Fatalf("rehearsing an attached service: %+v, %v", rehearsal.Healthy, err)
	}

	// A restart knows the service from the ledger alone, and tells the
	// targets again how it runs.
	staging, production = newTarget(), newTarget()
	e = platform(t, log, staging, production)
	view, err := e.Snapshot(you, now, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(view.Services) != 1 || view.Services[0].Name != "cart" || view.Services[0].Live[1] != "1.0.0" {
		t.Fatalf("after a restart the services are %+v", view.Services)
	}
	if production.how["cart"] != how {
		t.Fatal("after a restart production wasn't told how cart runs")
	}
}

func TestAttachingAgainReplacesHowAServiceIsDescribed(t *testing.T) {
	log, staging := ledger.Memory(), newTarget()
	e := platform(t, log, staging, newTarget())
	for _, how := range []string{`{"port":1}`, `{"port":2}`} {
		if _, err := e.Attach(you, []engine.Service{{Name: "cart", Origin: storefront, Run: json.RawMessage(how)}}, start); err != nil {
			t.Fatal(err)
		}
	}
	view, _ := e.Snapshot(you, start, nil)
	if len(view.Services) != 1 || staging.how["cart"] != `{"port":2}` {
		t.Fatalf("%d services, staging told %q; want one cart, described the second way", len(view.Services), staging.how["cart"])
	}
}

func TestJobsNamedBeforeRunAheadOfEveryStagesTraffic(t *testing.T) {
	staging := newTarget()
	e := platform(t, ledger.Memory(), staging, newTarget())
	ctx, now := context.Background(), start
	attached, err := e.Attach(you, []engine.Service{{Name: "api", Before: []string{"migrate"}}}, now)
	if err != nil {
		t.Fatal(err)
	}
	for _, st := range attached[0].Path {
		if len(st.Steps) != 2 || st.Steps[0].Run != "migrate" || st.Steps[1].Weight != 100 {
			t.Fatalf("%s does %+v, want the migrate job and then the traffic", st.Name, st.Steps)
		}
	}

	if _, err := e.PushVersion(ctx, ci, engine.Version{Service: "api", Tag: "1.0.0", Ref: "img"}, now); !isKind(err, engine.Invalid) {
		t.Fatalf("a build without its migrate part was taken: %v", err)
	}
	if _, err := e.PushVersion(ctx, ci, engine.Version{Service: "api", Tag: "1.0.1", Ref: "img", Parts: map[string]string{"migrate": "img-migrate"}}, now); err != nil {
		t.Fatal(err)
	}
	e.Tick(ctx, now)
	e.Tick(ctx, now.Add(time.Second))
	if len(staging.jobs) == 0 || staging.jobs[0].Image != "img-migrate" {
		t.Fatalf("staging ran %+v, want the migrate part first", staging.jobs)
	}
}

func TestOnlyAPersonAttachesAndARefusalIsRecorded(t *testing.T) {
	log := ledger.Memory()
	e := platform(t, log, newTarget(), newTarget())
	for _, actor := range []policy.Actor{ci, agent} {
		if _, err := e.Attach(actor, []engine.Service{{Name: "cart"}}, start); !isKind(err, engine.Denied) {
			t.Fatalf("%s attached a service: %v", actor.Name, err)
		}
	}
	view, _ := e.Snapshot(you, start, nil)
	if len(view.Services) != 0 {
		t.Fatalf("services = %+v, want none", view.Services)
	}
	if events := log.Events(); len(events) != 2 || events[0].Type != "action.denied" {
		t.Fatalf("the ledger holds %d events, want both refusals", len(events))
	}
}

func TestAttachRefusesWhatCannotWork(t *testing.T) {
	production := newTarget()
	production.refuses = "search"
	e := platform(t, ledger.Memory(), newTarget(), production)
	if _, err := e.Attach(you, []engine.Service{{Name: "cart", Origin: storefront}}, start); err != nil {
		t.Fatal(err)
	}
	other := &engine.Origin{ID: "9", Path: "lab/other"}
	own := []engine.StageSpec{{Name: "production", Target: "production", Steps: []engine.Step{{Weight: 100}}}}
	for want, services := range map[string][]engine.Service{
		"can't be a service's name":    {{Name: "Cart Service"}},
		"named twice":                  {{Name: "ads"}, {Name: "ads"}},
		"already attached":             {{Name: "cart", Origin: other}},
		"needs the forge's ID":         {{Name: "ads", Origin: &engine.Origin{ID: "5"}}},
		"a target that exists":         {{Name: "ads", Path: []engine.StageSpec{{Name: "edge", Target: "nowhere"}}}},
		"takes the platform's path":    {{Name: "ads", Path: own, Before: []string{"migrate"}}},
		"Attached before it: ads.":     {{Name: "ads"}, {Name: "search", Run: json.RawMessage(`{}`)}, {Name: "mail"}},
		"Attach between 1 and 64":      {},
		"described in more than 4096 ": {{Name: "ads", Run: json.RawMessage(`"` + strings.Repeat("x", 4096) + `"`)}},
	} {
		if _, err := e.Attach(you, services, start); !isKind(err, engine.Invalid) || !strings.Contains(err.Error(), want) {
			t.Errorf("got %v, want a refusal about %q", err, want)
		}
	}

	// Everything is checked before anything is attached. Only a target's
	// refusal comes later, and the services before it stay.
	view, _ := e.Snapshot(you, start, nil)
	var names []string
	for _, s := range view.Services {
		names = append(names, s.Name)
	}
	if !slices.Equal(names, []string{"cart", "ads"}) {
		t.Fatalf("services = %v, want cart, and the ads that came before the one production refused", names)
	}
}

func TestAServiceWithoutAPathNeedsThePlatformToHaveOne(t *testing.T) {
	e, err := engine.New(engine.Config{Actors: []policy.Actor{you}, Ledger: ledger.Memory(),
		Drivers: map[string]driver.Driver{"production": newTarget()}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Attach(you, []engine.Service{{Name: "cart"}}, start); !isKind(err, engine.Invalid) || !strings.Contains(err.Error(), "the platform has none") {
		t.Fatalf("got %v, want to be told the platform has no path", err)
	}
}

func TestAServiceInTheSettingsCannotBeAttachedOverOrBeBoth(t *testing.T) {
	log := ledger.Memory()
	e := platform(t, log, newTarget(), newTarget())
	if _, err := e.Attach(you, []engine.Service{{Name: "cart"}}, start); err != nil {
		t.Fatal(err)
	}
	fixed := engine.Config{
		Services: []engine.Service{{Name: "cart", Path: []engine.StageSpec{{Name: "production", Target: "production", Steps: []engine.Step{{Weight: 100}}}}}},
		Actors:   []policy.Actor{you}, Ledger: log, Drivers: map[string]driver.Driver{"production": newTarget()},
	}
	if _, err := engine.New(fixed); err == nil || !strings.Contains(err.Error(), "take it out of the settings") {
		t.Fatalf("a service that is attached and in the settings started: %v", err)
	}

	fixed.Ledger = ledger.Memory()
	e, err := engine.New(fixed)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Attach(you, []engine.Service{{Name: "cart"}}, start); !isKind(err, engine.Invalid) || !strings.Contains(err.Error(), "settings file") {
		t.Fatalf("a service in the settings was attached over: %v", err)
	}
}
