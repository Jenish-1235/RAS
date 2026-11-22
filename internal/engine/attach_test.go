package engine_test

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Jenish-1235/ras/drivers/simulator"
	"github.com/Jenish-1235/ras/internal/engine"
	"github.com/Jenish-1235/ras/internal/ledger"
	"github.com/Jenish-1235/ras/internal/policy"
	"github.com/Jenish-1235/ras/pkg/driver"
)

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

func TestAnAttachedServiceIsReleasedAtOnceAndIsStillThereAfterARestart(t *testing.T) {
	log, production := ledger.Memory(), &scripted{}
	e := platform(t, log, &scripted{}, production)
	ctx, now := context.Background(), start

	attached, err := e.Attach(you, []engine.Service{{Name: "cart", Origin: storefront}}, "", now)
	if err != nil {
		t.Fatal(err)
	}
	if got := attached[0]; len(got.Path) != 2 || got.Path[0].Name != "staging" || got.Path[1].Target != "production" || got.Port != 20000 {
		t.Fatalf("attached %+v, want the platform's path and the first port it gives out", got)
	}
	if path, services := e.BuiltFrom("5"); path != "lab/shop" || !slices.Equal(services, []string{"cart"}) {
		t.Fatalf("project 5 builds %v as %q, want cart from lab/shop", services, path)
	}

	// The project's pipeline hands over a build that says where it listens,
	// and the target is told that with the split, on the service's port.
	pipeline := policy.Actor{ID: "forge:5", Name: "lab/shop pipeline", Kind: policy.CI, Services: []string{"cart"}}
	build := engine.Version{Service: "cart", Tag: "1.0.0", Ref: "img", Listens: &engine.Listens{Port: 8080, Health: "/healthz"}}
	r, err := e.PushVersion(ctx, pipeline, build, now)
	if err != nil {
		t.Fatal(err)
	}
	e.FastForward(ctx, r.ID, now, &you)
	// Its secrets, if it had any, would be kept under the project that builds it.
	want := driver.Split{Stable: "img", StableSpec: driver.Spec{Port: 8080, HostPort: 20000, Health: "/healthz", Owner: "5"}}
	if got := production.last(); !reflect.DeepEqual(got, want) {
		t.Fatalf("production was told %+v, want %+v", got, want)
	}

	// A rehearsal plays it on a copy of the ledger, like any other service.
	if rehearsal, err := e.Rehearse(ctx, "cart", "", now); err != nil || rehearsal.Healthy.Outcome != engine.Completed {
		t.Fatalf("rehearsing an attached service: %+v, %v", rehearsal.Healthy, err)
	}

	// A restart knows the service from the ledger alone, and tells the
	// target again what runs there and how.
	production = &scripted{}
	e = platform(t, log, &scripted{}, production)
	view, err := e.Snapshot(you, now, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(view.Services) != 1 || view.Services[0].Name != "cart" || view.Services[0].Port != 20000 || view.Services[0].Live[1] != "1.0.0" {
		t.Fatalf("after a restart the services are %+v", view.Services)
	}
	if err := e.Reassert(ctx); err != nil || !reflect.DeepEqual(production.last(), want) {
		t.Fatalf("after a restart production was told %+v, %v; want %+v", production.last(), err, want)
	}
}

func TestEachServiceGetsAPortOfItsOwnAndKeepsIt(t *testing.T) {
	log := ledger.Memory()
	e := platform(t, log, &scripted{}, &scripted{})
	ports := func(e *engine.Engine) map[string]int {
		view, _ := e.Snapshot(you, start, nil)
		got := map[string]int{}
		for _, s := range view.Services {
			got[s.Name] = s.Port
		}
		return got
	}
	// Whatever port a caller asks for, the platform gives out its own.
	if _, err := e.Attach(you, []engine.Service{{Name: "cart", Port: 80}, {Name: "mail", Port: 80}}, "", start); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Attach(you, []engine.Service{{Name: "cart", Owner: "storefront"}}, "", start); err != nil {
		t.Fatal(err)
	}
	e = platform(t, log, &scripted{}, &scripted{})
	if _, err := e.Attach(you, []engine.Service{{Name: "ads"}}, "", start); err != nil {
		t.Fatal(err)
	}
	if got := ports(e); len(got) != 3 || got["cart"] != 20000 || got["mail"] != 20001 || got["ads"] != 20002 {
		t.Fatalf("ports = %v, want cart 20000 through attaching it again and a restart, then mail and ads", got)
	}
}

func TestAVersionsOwnJobsRunBeforeAndAfterEveryStagesTraffic(t *testing.T) {
	staging := &scripted{}
	e := platform(t, ledger.Memory(), staging, &scripted{})
	ctx, now := context.Background(), start
	if _, err := e.Attach(you, []engine.Service{{Name: "api"}}, "", now); err != nil {
		t.Fatal(err)
	}
	build := engine.Version{Service: "api", Tag: "1.0.0", Ref: "img", Jobs: []engine.Job{{Name: "migrate"}, {Name: "smoke", After: true}},
		Parts: map[string]string{"migrate": "img-migrate"}}
	if _, err := e.PushVersion(ctx, ci, build, now); !isKind(err, engine.Invalid) || !strings.Contains(err.Error(), "without a part named smoke") {
		t.Fatalf("a build without the part for one of its jobs was taken: %v", err)
	}
	build.Parts["smoke"] = "img-smoke"
	r, err := e.PushVersion(ctx, ci, build, now)
	if err != nil {
		t.Fatal(err)
	}
	for _, st := range r.Stages {
		if len(st.Steps) != 3 || st.Steps[0].Run != "migrate" || st.Steps[1].Weight != 100 || st.Steps[2].Run != "smoke" {
			t.Fatalf("%s does %+v, want the migration, then the traffic, then the smoke test", st.Name, st.Steps)
		}
	}
	e.FastForward(ctx, r.ID, now, &you)
	if first, last := staging.jobs[0], staging.jobs[len(staging.jobs)-1]; first.Image != "img-migrate" || last.Image != "img-smoke" {
		t.Fatalf("staging ran %+v, want the migration first and the smoke test last", staging.jobs)
	}
}

func TestAVersionWithJobsIsRefusedWhereATargetCannotRunThem(t *testing.T) {
	e := platform(t, ledger.Memory(), &scripted{}, simulator.New(100))
	if _, err := e.Attach(you, []engine.Service{{Name: "api"}}, "", start); err != nil {
		t.Fatal(err)
	}
	build := engine.Version{Service: "api", Tag: "1.0.0", Ref: "img", Jobs: []engine.Job{{Name: "migrate"}}, Parts: map[string]string{"migrate": "img-migrate"}}
	if _, err := e.PushVersion(context.Background(), ci, build, start); !isKind(err, engine.Invalid) || !strings.Contains(err.Error(), "Production can't run jobs") {
		t.Fatalf("got %v, want the build refused at hand-over, not at production", err)
	}
}

func TestOnlyAPersonAttachesAndARefusalIsRecorded(t *testing.T) {
	log := ledger.Memory()
	e := platform(t, log, &scripted{}, &scripted{})
	for _, actor := range []policy.Actor{ci, agent} {
		if _, err := e.Attach(actor, []engine.Service{{Name: "cart"}}, "", start); !isKind(err, engine.Denied) {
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

func TestAttachRefusesWhatCannotWorkAndThenAttachesNothing(t *testing.T) {
	e := platform(t, ledger.Memory(), &scripted{}, &scripted{})
	if _, err := e.Attach(you, []engine.Service{{Name: "cart", Origin: storefront}}, "", start); err != nil {
		t.Fatal(err)
	}
	other := &engine.Origin{ID: "9", Path: "lab/other"}
	for want, services := range map[string][]engine.Service{
		"can't be a service's name": {{Name: "ads"}, {Name: "Cart Service"}},
		"named twice":               {{Name: "ads"}, {Name: "ads"}},
		"already attached":          {{Name: "ads"}, {Name: "cart", Origin: other}},
		"needs the forge's ID":      {{Name: "ads", Origin: &engine.Origin{ID: "5"}}},
		"a target that exists":      {{Name: "ads"}, {Name: "mail", Path: []engine.StageSpec{{Name: "edge", Target: "nowhere"}}}},
		"Attach between 1 and 64":   {},
	} {
		if _, err := e.Attach(you, services, "", start); !isKind(err, engine.Invalid) || !strings.Contains(err.Error(), want) {
			t.Errorf("got %v, want a refusal about %q", err, want)
		}
	}
	view, _ := e.Snapshot(you, start, nil)
	if len(view.Services) != 1 || view.Services[0].Name != "cart" {
		t.Fatalf("services = %+v, want only cart: a request that is refused attaches none of its services", view.Services)
	}
}

func TestARetiredServiceCanBeTakenOverByAnotherProject(t *testing.T) {
	log := ledger.Memory()
	e := platform(t, log, &scripted{}, &scripted{})
	ctx, now := context.Background(), start
	if _, err := e.Attach(you, []engine.Service{{Name: "cart", Origin: storefront}}, "", now); err != nil {
		t.Fatal(err)
	}
	r, err := e.PushVersion(ctx, ci, engine.Version{Service: "cart", Tag: "1.0.0", Ref: "img"}, now)
	if err != nil {
		t.Fatal(err)
	}
	e.FastForward(ctx, r.ID, now, &you)

	copied := &engine.Origin{ID: "9", Path: "lab/shop-copy"}
	if _, err := e.Attach(you, []engine.Service{{Name: "cart", Origin: copied}}, "", now); !isKind(err, engine.Invalid) || !strings.Contains(err.Error(), "retire it first") {
		t.Fatalf("got %v, want a running service kept by the project that builds it", err)
	}
	if err := e.Retire(ctx, you, "cart", "the shop moved to its copy", now); err != nil {
		t.Fatal(err)
	}
	attached, err := e.Attach(you, []engine.Service{{Name: "cart", Origin: copied}}, "", now)
	if err != nil || attached[0].Port != 20000 {
		t.Fatalf("attached %+v, %v; want the retired cart taken over, on the port it had", attached, err)
	}

	// The copy builds it from here on, after a restart too, and the old
	// project can't take it back while it is the copy's.
	e = platform(t, log, &scripted{}, &scripted{})
	if _, services := e.BuiltFrom("5"); len(services) != 0 {
		t.Errorf("lab/shop still builds %v", services)
	}
	if path, services := e.BuiltFrom("9"); path != "lab/shop-copy" || !slices.Equal(services, []string{"cart"}) {
		t.Errorf("project 9 builds %v as %q, want cart from lab/shop-copy", services, path)
	}
	if _, err := e.Attach(you, []engine.Service{{Name: "cart", Origin: storefront}}, "", now); !isKind(err, engine.Invalid) {
		t.Errorf("got %v, want the old project refused once the copy holds cart", err)
	}
}

func TestOneServiceOfAStageIsItsWayInFromOutside(t *testing.T) {
	staging, production := &scripted{}, &scripted{}
	e := platform(t, ledger.Memory(), staging, production)
	ctx, now := context.Background(), start
	if _, err := e.Attach(you, []engine.Service{{Name: "front", Origin: storefront}, {Name: "admin", Origin: storefront}}, "", now); err != nil {
		t.Fatal(err)
	}
	public := &engine.Listens{Port: 8080, Health: "/_healthz", Public: true}
	r, err := e.PushVersion(ctx, ci, engine.Version{Service: "front", Tag: "1.0.0", Ref: "img", Listens: public}, now)
	if err != nil {
		t.Fatal(err)
	}
	e.FastForward(ctx, r.ID, now, &you)
	if spec := production.last().StableSpec; !spec.Public || spec.Port != 8080 {
		t.Fatalf("production was told %+v, want the version as the way in from outside", spec)
	}

	// A second one on the same stages would take port 80 from the first.
	if _, err := e.PushVersion(ctx, ci, engine.Version{Service: "admin", Tag: "1.0.0", Ref: "img", Listens: public}, now); !isKind(err, engine.Invalid) || !strings.Contains(err.Error(), "front is the way in from outside on staging already") {
		t.Fatalf("got %v, want a second way in refused", err)
	}
	if _, err := e.PushVersion(ctx, ci, engine.Version{Service: "admin", Tag: "1.0.1", Ref: "img", Listens: &engine.Listens{Public: true}}, now); !isKind(err, engine.Invalid) || !strings.Contains(err.Error(), "answers on none") {
		t.Fatalf("got %v, want a way in that leads to no port refused", err)
	}
	// Once the first is retired, the stage's way in is free.
	if err := e.Retire(ctx, you, "front", "the admin screen is the site now", now); err != nil {
		t.Fatal(err)
	}
	if _, err := e.PushVersion(ctx, ci, engine.Version{Service: "admin", Tag: "1.0.2", Ref: "img", Listens: public}, now); err != nil {
		t.Fatalf("a way in on stages that have none was refused: %v", err)
	}
}

func TestUnderADomainEachPublicServiceHasANameOfItsOwn(t *testing.T) {
	staging, production := &scripted{}, &scripted{}
	full := []engine.Step{{Weight: 100, HoldSeconds: 60}}
	e, err := engine.New(engine.Config{
		Path:    []engine.StageSpec{{Name: "staging", Target: "staging", Steps: full}, {Name: "production", Target: "production", Steps: full}},
		Domains: map[string]string{"staging": "staging.example.com", "production": "example.com"},
		Actors:  []policy.Actor{you, ci, agent}, Ledger: ledger.Memory(),
		Drivers: map[string]driver.Driver{"staging": staging, "production": production},
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, now := context.Background(), start
	if _, err := e.Attach(you, []engine.Service{{Name: "front", Origin: storefront}, {Name: "admin", Origin: storefront}, {Name: "shop", Origin: storefront}}, "", now); err != nil {
		t.Fatal(err)
	}
	for _, v := range []engine.Version{
		{Service: "front", Tag: "1.0.0", Ref: "img", Listens: &engine.Listens{Port: 8080, Public: true, Host: "www"}},
		{Service: "admin", Tag: "1.0.0", Ref: "img", Listens: &engine.Listens{Port: 8080, Public: true}},
	} {
		r, err := e.PushVersion(ctx, ci, v, now)
		if err != nil {
			t.Fatalf("%s: %v, want two public services on one stage, each by its own name", v.Service, err)
		}
		e.FastForward(ctx, r.ID, now, &you)
	}
	if got := production.last().StableSpec.Host; got != "admin.example.com" {
		t.Fatalf("production was told %q, want the service's name under the stage's domain", got)
	}
	taken := engine.Version{Service: "shop", Tag: "1.0.0", Ref: "img", Listens: &engine.Listens{Port: 8080, Public: true, Host: "www"}}
	if _, err := e.PushVersion(ctx, ci, taken, now); !isKind(err, engine.Invalid) || !strings.Contains(err.Error(), "www.staging.example.com is front's already on staging") {
		t.Fatalf("got %v, want a name another service holds refused", err)
	}
	// Attaching asks for the name the manifest gives, and is refused then, not at 2 a.m.
	if _, err := e.Attach(you, []engine.Service{{Name: "blog", Origin: storefront, Host: "www"}}, "", now); !isKind(err, engine.Invalid) || !strings.Contains(err.Error(), "www.staging.example.com is front's already") {
		t.Fatalf("got %v, want a taken name refused at attach", err)
	}
	attached, err := e.Attach(you, []engine.Service{{Name: "shop", Origin: storefront, Host: "shop"}}, "", now)
	if err != nil || attached[0].Host != "" {
		t.Fatalf("got %+v, %v: want a free name taken, and not kept with the service", attached, err)
	}
}

func TestAnInternalServiceRunsOnlyWhereItCanBeKeptInside(t *testing.T) {
	staging, production := &scripted{}, &scripted{}
	full := []engine.Step{{Weight: 100, HoldSeconds: 60}}
	config := engine.Config{
		Path:    []engine.StageSpec{{Name: "staging", Target: "staging", Steps: full}, {Name: "production", Target: "production", Steps: full}},
		Domains: map[string]string{"staging": "staging.example.com", "production": "example.com"},
		Edged:   map[string]bool{"staging": true},
		Actors:  []policy.Actor{you, ci, agent}, Ledger: ledger.Memory(),
		Drivers: map[string]driver.Driver{"staging": staging, "production": production},
	}
	e, err := engine.New(config)
	if err != nil {
		t.Fatal(err)
	}
	ctx, now := context.Background(), start
	if _, err := e.Attach(you, []engine.Service{{Name: "admin", Origin: storefront}}, "", now); err != nil {
		t.Fatal(err)
	}
	inside := engine.Version{Service: "admin", Tag: "1.0.0", Ref: "img", Listens: &engine.Listens{Port: 8080, Internal: true}}
	if _, err := e.PushVersion(ctx, ci, inside, now); !isKind(err, engine.Invalid) || !strings.Contains(err.Error(), "production can't keep it inside: its target needs a domain, for its name, and an edge") {
		t.Fatalf("got %v, want an internal service refused where nothing tells the edge from inside", err)
	}
	if _, err := e.Attach(you, []engine.Service{{Name: "admin", Origin: storefront, Host: "admin", Internal: true}}, "", now); !isKind(err, engine.Invalid) {
		t.Fatalf("got %v, want it refused at attach too", err)
	}
	if _, err := e.Attach(you, []engine.Service{{Name: "admin", Origin: storefront, Stages: []string{"staging"}, Host: "admin", Internal: true}}, "", now); err != nil {
		t.Fatalf("attaching it where its stage names an edge: %v", err)
	}
	r, err := e.PushVersion(ctx, ci, engine.Version{Service: "admin", Tag: "1.0.1", Ref: "img", Listens: &engine.Listens{Port: 8080, Internal: true}}, now)
	if err != nil {
		t.Fatal(err)
	}
	e.FastForward(ctx, r.ID, now, &you)
	if spec := staging.last().StableSpec; spec.Host != "admin.staging.example.com" || !spec.Internal || spec.Public {
		t.Fatalf("staging was told %+v, want the name, kept inside", spec)
	}
}

func TestARetiredServiceIsOutOfSightUntilItIsWorkedOnAgain(t *testing.T) {
	e := platform(t, ledger.Memory(), &scripted{}, &scripted{})
	ctx, now := context.Background(), start
	if _, err := e.Attach(you, []engine.Service{{Name: "cart", Origin: storefront}, {Name: "catalog", Origin: storefront}}, "", now); err != nil {
		t.Fatal(err)
	}
	for _, service := range []string{"cart", "catalog"} {
		r, err := e.PushVersion(ctx, ci, engine.Version{Service: service, Tag: "1.0.0", Ref: "img"}, now)
		if err != nil {
			t.Fatal(err)
		}
		e.FastForward(ctx, r.ID, now, &you)
	}
	if err := e.Retire(ctx, you, "cart", "the shop no longer has a cart", now); err != nil {
		t.Fatal(err)
	}
	view, _ := e.Snapshot(you, now, nil)
	if len(view.Services) != 1 || view.Services[0].Name != "catalog" || view.Headline != "All quiet. 1 service, each on its latest version." {
		t.Fatalf("services %v, headline %q; want only catalog, counted alone", view.Services, view.Headline)
	}
	if len(view.Releases) != 2 {
		t.Errorf("%d releases shown, want the retired cart's too: what it did stays", len(view.Releases))
	}
	// A new build of it brings it back.
	if _, err := e.PushVersion(ctx, ci, engine.Version{Service: "cart", Tag: "2.0.0", Ref: "img-2"}, now); err != nil {
		t.Fatal(err)
	}
	if view, _ := e.Snapshot(you, now, nil); len(view.Services) != 2 {
		t.Fatalf("services %v, want cart back once it is built again", view.Services)
	}
}

func TestAServiceWithoutAPathNeedsThePlatformToHaveOne(t *testing.T) {
	e, err := engine.New(engine.Config{Actors: []policy.Actor{you}, Ledger: ledger.Memory(),
		Drivers: map[string]driver.Driver{"production": &scripted{}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Attach(you, []engine.Service{{Name: "cart"}}, "", start); !isKind(err, engine.Invalid) || !strings.Contains(err.Error(), "the platform has none") {
		t.Fatalf("got %v, want to be told the platform has no path", err)
	}
}

func TestAServiceInTheSettingsCannotBeAttachedOverOrBeBoth(t *testing.T) {
	log := ledger.Memory()
	e := platform(t, log, &scripted{}, &scripted{})
	if _, err := e.Attach(you, []engine.Service{{Name: "cart"}}, "", start); err != nil {
		t.Fatal(err)
	}
	fixed := engine.Config{
		Services: []engine.Service{{Name: "cart", Path: []engine.StageSpec{{Name: "production", Target: "production", Steps: []engine.Step{{Weight: 100}}}}}},
		Actors:   []policy.Actor{you}, Ledger: log, Drivers: map[string]driver.Driver{"production": &scripted{}},
	}
	if _, err := engine.New(fixed); err == nil || !strings.Contains(err.Error(), "take it out of the settings") {
		t.Fatalf("a service that is attached and in the settings started: %v", err)
	}

	fixed.Ledger = ledger.Memory()
	e, err := engine.New(fixed)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Attach(you, []engine.Service{{Name: "cart"}}, "", start); !isKind(err, engine.Invalid) || !strings.Contains(err.Error(), "settings file") {
		t.Fatalf("a service in the settings was attached over: %v", err)
	}
}

// shopOn is an engine whose one stage, staging, says where its redis is.
func shopOn(t *testing.T, staging driver.Driver) *engine.Engine {
	t.Helper()
	e, err := engine.New(engine.Config{
		Path:     []engine.StageSpec{{Name: "staging", Target: "staging", Steps: []engine.Step{{Weight: 100, HoldSeconds: 60}}}},
		Provides: map[string]map[string]string{"staging": {"redis": "redis.internal:6379"}},
		Actors:   []policy.Actor{you, ci}, Ledger: ledger.Memory(), Drivers: map[string]driver.Driver{"staging": staging},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Attach(you, []engine.Service{{Name: "catalog"}, {Name: "cart"}}, "", start); err != nil {
		t.Fatal(err)
	}
	return e
}

func TestAVersionsSettingsReachItsTargetWithEveryAddressTheStageCanGive(t *testing.T) {
	staging := &scripted{}
	e := shopOn(t, staging)
	ctx := context.Background()
	build := engine.Version{Service: "cart", Tag: "1.0.0", Ref: "img", Listens: &engine.Listens{Port: 7070},
		Jobs: []engine.Job{{Name: "migrate"}}, Parts: map[string]string{"migrate": "img-migrate"},
		Settings: []engine.Setting{
			{Name: "LOG_LEVEL", Value: "info"},
			{Name: "REDIS_ADDR", From: "redis"},
			{Name: "CATALOG_ADDR", From: "catalog"},
			{Name: "API_KEY", Secret: "api-key", Generate: true},
			{Name: "DATABASE_URL", Secret: "db-password", As: "postgres://cart:{secret}@db/cart"},
		}}
	// The catalog the cart calls is live first, or the cart would wait for it.
	catalog, err := e.PushVersion(ctx, ci, engine.Version{Service: "catalog", Tag: "1.0.0", Ref: "catalog-img"}, start)
	if err != nil {
		t.Fatal(err)
	}
	now, _ := e.FastForward(ctx, catalog.ID, start, &you)
	r, err := e.PushVersion(ctx, ci, build, now)
	if err != nil {
		t.Fatal(err)
	}
	e.FastForward(ctx, r.ID, now, &you)

	// The cart was attached without a project, so its secrets are its own.
	want := driver.Spec{Port: 7070, HostPort: 20001, Owner: "cart", Settings: []driver.Setting{
		{Name: "LOG_LEVEL", Value: "info"},
		// What the stage provides is written out. Another service is left
		// to the target, with the port the platform gave it.
		{Name: "REDIS_ADDR", Value: "redis.internal:6379"},
		{Name: "CATALOG_ADDR", Peer: "catalog", PeerPort: 20000},
	}}
	// A secret is only named. One that is a part of a larger value goes
	// with that value, for the target to write.
	want.Secrets = []driver.Secret{
		{Name: "API_KEY", Key: "api-key", Generate: true},
		{Name: "DATABASE_URL", Key: "db-password", Form: "postgres://cart:{secret}@db/cart"},
	}
	if got := staging.last().StableSpec; !reflect.DeepEqual(got, want) {
		t.Fatalf("staging was told %+v, want %+v", got, want)
	}
	if got := staging.jobs[0].Spec; !reflect.DeepEqual(got, want) {
		t.Fatalf("the migration was to run with %+v, want its version's settings", got)
	}
}

func TestAVersionIsRefusedWhenAStageCannotGiveItAnAddressItAsksFor(t *testing.T) {
	e := shopOn(t, &scripted{})
	for want, settings := range map[string][]engine.Setting{
		"neither a service RAS gave a port nor something staging provides": {{Name: "DB_ADDR", From: "postgres"}},
		"is one thing":       {{Name: "DB_ADDR", From: "redis", Secret: "db-password"}},
		"names its secret":   {{Name: "DB_PASSWORD", Secret: "DB Password"}},
		"only a secret can":  {{Name: "LOG_LEVEL", Value: "info", Generate: true}},
		"can't be a setting": {{Name: "db addr", Value: "x"}},
		"at most 64":         make([]engine.Setting, 65),
	} {
		build := engine.Version{Service: "cart", Tag: "1.0.0", Ref: "img", Listens: &engine.Listens{Port: 7070}, Settings: settings}
		if _, err := e.PushVersion(context.Background(), ci, build, start); !isKind(err, engine.Invalid) || !strings.Contains(err.Error(), want) {
			t.Errorf("got %v, want a refusal about %q", err, want)
		}
	}
}

func TestAStageWaitsUntilWhatTheServiceDependsOnIsLiveThere(t *testing.T) {
	staging := &scripted{}
	e := shopOn(t, staging)
	ctx := context.Background()
	needs := []engine.Setting{{Name: "CATALOG_ADDR", From: "catalog"}}
	cart, err := e.PushVersion(ctx, ci, engine.Version{Service: "cart", Tag: "1.0.0", Ref: "cart-img", Listens: &engine.Listens{Port: 7070}, Settings: needs}, start)
	if err != nil {
		t.Fatal(err)
	}
	e.FastForward(ctx, cart.ID, start, &you)
	if len(staging.applied) != 0 {
		t.Fatalf("cart was started on %+v before the catalog it calls was there", staging.applied)
	}
	if _, says := sentence(t, e, start); says != "Waiting for catalog to be live on staging: cart needs it." {
		t.Fatalf("says %q, want what it waits for", says)
	}

	// The catalog arrives in the same push, a moment later. Once it is
	// live, the cart goes on by itself.
	catalog, err := e.PushVersion(ctx, ci, engine.Version{Service: "catalog", Tag: "1.0.0", Ref: "catalog-img", Listens: &engine.Listens{Port: 3550}}, start)
	if err != nil {
		t.Fatal(err)
	}
	now, _ := e.FastForward(ctx, catalog.ID, start, &you)
	e.FastForward(ctx, cart.ID, now, &you)
	if got := staging.last(); got.Stable != "cart-img" {
		t.Fatalf("staging was last told %+v, want the cart, after the catalog", got)
	}

	// Two services that each need the other could never start.
	back := []engine.Setting{{Name: "CART_ADDR", From: "cart"}}
	if _, err := e.PushVersion(ctx, ci, engine.Version{Service: "catalog", Tag: "1.1.0", Ref: "catalog-img-2", Listens: &engine.Listens{Port: 3550}, Settings: back}, now); !isKind(err, engine.Invalid) || !strings.Contains(err.Error(), "neither could start first") {
		t.Fatalf("got %v, want a version that closes a circle refused", err)
	}
}

func TestAVersionsCommandAndDataReachItsTargetAndAreBounded(t *testing.T) {
	staging := &scripted{}
	e := shopOn(t, staging)
	ctx := context.Background()
	build := engine.Version{Service: "cart", Tag: "1.0.0", Ref: "img", Listens: &engine.Listens{Port: 6379}, Command: []string{"redis-server", "--appendonly", "yes"}, Data: "/data"}
	r, err := e.PushVersion(ctx, ci, build, start)
	if err != nil {
		t.Fatal(err)
	}
	e.FastForward(ctx, r.ID, start, &you)
	if got := staging.last().StableSpec; got.Data != "/data" || len(got.Command) != 3 {
		t.Fatalf("staging was told %+v, want the command and the data folder", got)
	}
	for want, bad := range map[string]engine.Version{
		"data is a folder":     {Data: "data"},
		"at most 32 words":     {Command: make([]string, 33)},
		"data is a folder ins": {Data: "/data/../etc"},
	} {
		bad.Service, bad.Tag, bad.Ref, bad.Listens = "cart", "2.0.0", "img", &engine.Listens{Port: 6379}
		if _, err := e.PushVersion(ctx, ci, bad, start); !isKind(err, engine.Invalid) || !strings.Contains(err.Error(), want) {
			t.Errorf("got %v, want a refusal about %q", err, want)
		}
	}
}

func TestABuildThatWaitsToBeAskedForIsNotReleasedUntilSomeoneAsks(t *testing.T) {
	staging := &scripted{}
	e := shopOn(t, staging)
	ctx := context.Background()
	build := engine.Version{Service: "catalog", Tag: "1.0.0", Ref: "img", Listens: &engine.Listens{Port: 3550, Health: "/", Expect: "Catalog"}, OnRequest: true}
	r, err := e.PushVersion(ctx, ci, build, start)
	if err != nil || r != nil {
		t.Fatalf("handing it over gave %+v, %v; want it taken and nothing started", r, err)
	}
	e.Tick(ctx, start)
	if len(staging.applied) != 0 {
		t.Fatal("a build that waits to be asked for was released")
	}
	view, _ := e.Snapshot(you, start, nil)
	if view.Services[0].Waiting != "1.0.0" {
		t.Fatalf("the catalog shows %+v, want its build shown as waiting", view.Services[0])
	}

	started, err := e.StartRelease(you, "catalog", "1.0.0", "asked for in the release channel", start)
	if err != nil {
		t.Fatal(err)
	}
	e.FastForward(ctx, started.ID, start, &you)
	if got := staging.last().StableSpec; got.Expect != "Catalog" || got.Health != "/" {
		t.Fatalf("staging was told %+v, want the text its health page must show", got)
	}
}

func TestAnAddressCanBeWrittenInTheFormItsSettingNeeds(t *testing.T) {
	staging := &scripted{}
	e := shopOn(t, staging)
	ctx := context.Background()
	catalog, err := e.PushVersion(ctx, ci, engine.Version{Service: "catalog", Tag: "1.0.0", Ref: "catalog-img"}, start)
	if err != nil {
		t.Fatal(err)
	}
	now, _ := e.FastForward(ctx, catalog.ID, start, &you)
	build := engine.Version{Service: "cart", Tag: "1.0.0", Ref: "img", Listens: &engine.Listens{Port: 7070}, Settings: []engine.Setting{
		{Name: "REDIS_URL", From: "redis", As: "redis://{address}/0"},
		{Name: "CATALOG_URL", From: "catalog", As: "http://{address}"},
	}}
	r, err := e.PushVersion(ctx, ci, build, now)
	if err != nil {
		t.Fatal(err)
	}
	e.FastForward(ctx, r.ID, now, &you)
	want := []driver.Setting{
		{Name: "REDIS_URL", Value: "redis://redis.internal:6379/0"},
		{Name: "CATALOG_URL", Peer: "catalog", PeerPort: 20000, Form: "http://{address}"},
	}
	if got := staging.last().StableSpec.Settings; !reflect.DeepEqual(got, want) {
		t.Fatalf("staging was told %+v, want %+v", got, want)
	}
	for want, bad := range map[string]engine.Version{
		"says how its value is written": {Settings: []engine.Setting{{Name: "X", Value: "v", As: "{address}"}}},
		"has {address} once":            {Settings: []engine.Setting{{Name: "X", From: "redis", As: "redis://"}}},
		"has {secret} once":             {Settings: []engine.Setting{{Name: "X", Secret: "db-password", As: "postgres://{address}"}}},
		"on one line":                   {Settings: []engine.Setting{{Name: "X", Secret: "db-password", As: "{secret}\nY=1"}}},
		"goes with a health path":       {Listens: &engine.Listens{Port: 1, Expect: "Hello"}},
	} {
		bad.Service, bad.Tag, bad.Ref = "cart", "2.0.0", "img"
		if bad.Listens == nil {
			bad.Listens = &engine.Listens{Port: 7070}
		}
		if _, err := e.PushVersion(ctx, ci, bad, now); !isKind(err, engine.Invalid) || !strings.Contains(err.Error(), want) {
			t.Errorf("got %v, want a refusal about %q", err, want)
		}
	}
}

func TestAJobRunsOnlyOnTheStagesItNamesAndAServiceCanAskForItsOwnAddress(t *testing.T) {
	staging, production := &scripted{}, &scripted{}
	e := platform(t, ledger.Memory(), staging, production)
	ctx := context.Background()
	if _, err := e.Attach(you, []engine.Service{{Name: "api"}}, "", start); err != nil {
		t.Fatal(err)
	}
	build := engine.Version{Service: "api", Tag: "1.0.0", Ref: "img", Listens: &engine.Listens{Port: 8080},
		Parts: map[string]string{"smoke": "img-smoke", "load": "img-load"},
		Jobs:  []engine.Job{{Name: "smoke", After: true}, {Name: "load", After: true, On: []string{"staging"}}},
		// The tests are told where the service they test is: itself.
		Settings: []engine.Setting{{Name: "TARGET", From: "api", As: "http://{address}"}},
	}
	r, err := e.PushVersion(ctx, ci, build, start)
	if err != nil {
		t.Fatalf("a service that asks for its own address was refused: %v", err)
	}
	ran := func(stage engine.Stage) string {
		var names []string
		for _, step := range stage.Steps {
			if step.Run != "" {
				names = append(names, step.Run)
			}
		}
		return strings.Join(names, ",")
	}
	if got := [2]string{ran(r.Stages[0]), ran(r.Stages[1])}; got != [2]string{"smoke,load", "smoke"} {
		t.Fatalf("staging and production run %v, want the load test on staging only", got)
	}
	e.FastForward(ctx, r.ID, start, &you)
	if len(staging.jobs) == 0 || len(production.applied) == 0 {
		t.Fatal("the release waited for itself and never started")
	}
	if got := staging.jobs[0].Spec.Settings; len(got) != 1 || got[0].Peer != "api" || got[0].PeerPort != 20000 || got[0].Form != "http://{address}" {
		t.Fatalf("the test was to run with %+v, want the address of the service it tests", got)
	}

	build.Tag, build.Jobs = "1.0.1", []engine.Job{{Name: "load", After: true, On: []string{"stagging"}}}
	if _, err := e.PushVersion(ctx, ci, build, start); !isKind(err, engine.Invalid) || !strings.Contains(err.Error(), "runs on stagging, which isn't a stage") {
		t.Fatalf("got %v, want a job on a stage that doesn't exist refused, not silently never run", err)
	}
}

func TestAServiceCanGoThroughOnlySomeOfThePlatformsStages(t *testing.T) {
	e := platform(t, ledger.Memory(), &scripted{}, &scripted{})
	attached, err := e.Attach(you, []engine.Service{{Name: "store", Stages: []string{"staging"}}}, "", start)
	if err != nil {
		t.Fatal(err)
	}
	if got := attached[0].Path; len(got) != 1 || got[0].Name != "staging" || len(got[0].Steps) == 0 {
		t.Fatalf("path = %+v, want only staging, as the platform describes it", got)
	}
	own := []engine.StageSpec{{Name: "production", Target: "production", Steps: []engine.Step{{Weight: 100}}}}
	for want, service := range map[string]engine.Service{
		"edge isn't a stage of the platform's path": {Name: "mail", Stages: []string{"staging", "edge"}},
		"not both": {Name: "mail", Stages: []string{"staging"}, Path: own},
	} {
		if _, err := e.Attach(you, []engine.Service{service}, "", start); !isKind(err, engine.Invalid) || !strings.Contains(err.Error(), want) {
			t.Errorf("got %v, want a refusal about %q", err, want)
		}
	}
}

func TestAWorkerHasNoPortAndWaitsForTheServicesItNeeds(t *testing.T) {
	staging := &scripted{}
	e := shopOn(t, staging)
	ctx := context.Background()
	// A worker takes nobody's address: its code already knows its store by name.
	worker := engine.Version{Service: "cart", Tag: "1.0.0", Ref: "worker-img", Listens: &engine.Listens{}, Needs: []string{"catalog"}}
	r, err := e.PushVersion(ctx, ci, worker, start)
	if err != nil {
		t.Fatalf("a version with no port was refused: %v", err)
	}
	e.FastForward(ctx, r.ID, start, &you)
	if _, says := sentence(t, e, start); len(staging.applied) != 0 || says != "Waiting for catalog to be live on staging: cart needs it." {
		t.Fatalf("it says %q after %d moves, want it waiting for what it needs", says, len(staging.applied))
	}
	store, err := e.PushVersion(ctx, ci, engine.Version{Service: "catalog", Tag: "1.0.0", Ref: "store-img", Listens: &engine.Listens{Port: 5432}, Alias: "db"}, start)
	if err != nil {
		t.Fatal(err)
	}
	now, _ := e.FastForward(ctx, store.ID, start, &you)
	told := slices.IndexFunc(staging.applied, func(split driver.Split) bool { return split.Stable == "store-img" })
	if told < 0 || staging.applied[told].StableSpec.Alias != "db" || staging.applied[told].StableSpec.Owner != "catalog" {
		t.Fatalf("staging was told %+v, want the store, known as db", staging.applied)
	}
	e.FastForward(ctx, r.ID, now, &you)
	if got := staging.last(); got.Stable != "worker-img" || !got.StableSpec.Told() || got.StableSpec.Port != 0 {
		t.Fatalf("staging was last told %+v, want the worker, with no port, once its store was live", got)
	}

	for want, bad := range map[string]engine.Version{
		"cart can't need itself":         {Needs: []string{"cart"}},
		"isn't a service RAS has":        {Needs: []string{"queue"}},
		"its health is a path on that p": {Listens: &engine.Listens{Health: "/healthz"}},
		"its alias is a short name":      {Alias: "The Store"},
	} {
		bad.Service, bad.Tag, bad.Ref = "cart", "2.0.0", "img"
		if bad.Listens == nil {
			bad.Listens = &engine.Listens{}
		}
		if _, err := e.PushVersion(ctx, ci, bad, now); !isKind(err, engine.Invalid) || !strings.Contains(err.Error(), want) {
			t.Errorf("got %v, want a refusal about %q", err, want)
		}
	}
	// The catalog needing the cart would close a circle.
	if _, err := e.PushVersion(ctx, ci, engine.Version{Service: "catalog", Tag: "1.1.0", Ref: "store-img-2", Needs: []string{"cart"}}, now); !isKind(err, engine.Invalid) || !strings.Contains(err.Error(), "neither could start first") {
		t.Fatalf("got %v, want a circle of needs refused", err)
	}
}

func TestTwoServicesOfOneProjectCannotBeKnownByTheSameName(t *testing.T) {
	e := platform(t, ledger.Memory(), &scripted{}, &scripted{})
	ctx := context.Background()
	shop, other := &engine.Origin{ID: "7", Path: "lab/vote"}, &engine.Origin{ID: "8", Path: "lab/poll"}
	if _, err := e.Attach(you, []engine.Service{{Name: "vote-db", Origin: shop}, {Name: "vote-cache", Origin: shop}, {Name: "poll-db", Origin: other}}, "", start); err != nil {
		t.Fatal(err)
	}
	store := func(service string) engine.Version {
		return engine.Version{Service: service, Tag: "1.0.0", Ref: "img", Listens: &engine.Listens{Port: 5432}, Alias: "db"}
	}
	if _, err := e.PushVersion(ctx, ci, store("vote-db"), start); err != nil {
		t.Fatal(err)
	}
	if _, err := e.PushVersion(ctx, ci, store("vote-cache"), start); !isKind(err, engine.Invalid) || !strings.Contains(err.Error(), "db is also what vote-db is known as") {
		t.Fatalf("got %v, want a second db in the same project refused", err)
	}
	// Another project has its own network, and its own db.
	if _, err := e.PushVersion(ctx, ci, store("poll-db"), start); err != nil {
		t.Fatalf("another project's db was refused: %v", err)
	}
}

func TestAnAgentAttachesOnlyTheServicesAGrantNamesAndSaysWhy(t *testing.T) {
	e := platform(t, ledger.Memory(), &scripted{}, &scripted{})
	now := start
	shop := []engine.Service{{Name: "cart", Origin: storefront}, {Name: "catalog", Origin: storefront}}

	if _, err := e.Attach(agent, shop, "the team asked for it in the channel", now); !isKind(err, engine.Denied) {
		t.Fatalf("got %v, want an agent with no grant refused", err)
	}
	// Every service doesn't reach ones that don't exist yet.
	every := policy.Grant{Agent: agent.ID, Services: []string{"*"}, Actions: []policy.Action{policy.Attach}, Expires: now.Add(time.Hour)}
	if _, err := e.Grant(you, every, now); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Attach(agent, shop, "the team asked for it in the channel", now); !isKind(err, engine.Denied) {
		t.Fatalf("got %v, want a grant for every service not to reach attaching new ones", err)
	}
	// A grant that names one of the two attaches neither.
	one := policy.Grant{Agent: agent.ID, Services: []string{"cart"}, Actions: []policy.Action{policy.Attach}, Expires: now.Add(time.Hour)}
	if _, err := e.Grant(you, one, now); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Attach(agent, shop, "the team asked for it in the channel", now); !isKind(err, engine.Denied) || !strings.Contains(err.Error(), "catalog") {
		t.Fatalf("got %v, want it refused for catalog, which no grant names", err)
	}
	if view, _ := e.Snapshot(you, now, nil); len(view.Services) != 0 {
		t.Fatalf("%d services were attached by a request that was refused", len(view.Services))
	}
	if _, err := e.Attach(agent, shop[:1], "", now); !isKind(err, engine.Denied) || !strings.Contains(err.Error(), "say why") {
		t.Fatalf("got %v, want an agent that gives no reason refused", err)
	}
	attached, err := e.Attach(agent, shop[:1], "the team asked for it in the channel", now)
	if err != nil || len(attached) != 1 || attached[0].Name != "cart" {
		t.Fatalf("attached %+v, %v; want cart, which the grant names", attached, err)
	}
}

func TestOnlyAPersonChangesHowAnAttachedServiceIsReleased(t *testing.T) {
	log := ledger.Memory()
	e := platform(t, log, &scripted{}, &scripted{})
	now := start
	grant := policy.Grant{Agent: agent.ID, Services: []string{"cart"}, Actions: []policy.Action{policy.Attach, policy.ReleaseStart}, Expires: now.Add(time.Hour)}
	if _, err := e.Grant(you, grant, now); err != nil {
		t.Fatal(err)
	}
	guarded := engine.Service{Name: "cart", Origin: storefront, Path: []engine.StageSpec{
		{Name: "staging", Target: "staging", Steps: []engine.Step{{Weight: 100}}},
		{Name: "production", Target: "production", Steps: []engine.Step{{Weight: 100}}, Approval: true},
	}}
	if _, err := e.Attach(you, []engine.Service{guarded}, "", now); err != nil {
		t.Fatal(err)
	}

	// Attaching it again as it is changes nothing, so an agent may.
	if _, err := e.Attach(agent, []engine.Service{guarded}, "the repository was attached again", now); err != nil {
		t.Fatalf("an agent attaching cart as it is was refused: %v", err)
	}
	// Taking production's approval away is a person's to do, and the
	// refusal is on the record.
	open := guarded
	open.Path = slices.Clone(guarded.Path)
	open.Path[1].Approval = false
	if _, err := e.Attach(agent, []engine.Service{open}, "approvals slow us down", now); !isKind(err, engine.Denied) || !strings.Contains(err.Error(), "Only a person can change") {
		t.Fatalf("got %v, want an agent refused when it changes how cart is released", err)
	}
	if last := log.Events()[len(log.Events())-1]; last.Type != "action.denied" || last.Actor != agent.ID {
		t.Fatalf("the last event is %s by %s, want the refusal recorded", last.Type, last.Actor)
	}
	if view, _ := e.Snapshot(you, now, nil); !view.Services[0].Path[1].Approval {
		t.Fatal("production lost its approval")
	}
	if _, err := e.Attach(you, []engine.Service{open}, "", now); err != nil {
		t.Fatalf("a person was refused: %v", err)
	}
}

func TestOnlyAPersonReadsTheWholeLedger(t *testing.T) {
	log := ledger.Memory()
	e := platform(t, log, &scripted{}, &scripted{})
	now := start
	if _, err := e.Attach(you, []engine.Service{{Name: "cart", Origin: storefront}}, "", now); err != nil {
		t.Fatal(err)
	}
	for _, other := range []policy.Actor{agent, ci} {
		if _, err := e.Ledger(other, now); !isKind(err, engine.Denied) {
			t.Fatalf("%s got the whole ledger (%v), want it refused", other.Name, err)
		}
		for _, ev := range e.Events(other, "", "", 100, nil) {
			if ev.Data != nil {
				t.Fatalf("%s read what %s holds", other.Name, ev.Type)
			}
		}
	}
	whole, err := e.Ledger(you, now)
	if err != nil || len(whole) != len(log.Events()) {
		t.Fatalf("a person got %d of %d events, %v", len(whole), len(log.Events()), err)
	}
	if ev := e.Events(you, "", "", 100, nil); ev[len(ev)-1].Data == nil {
		t.Fatal("a person was not told what the attach held")
	}
}
