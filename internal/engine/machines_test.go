package engine_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Jenish-1235/ras/drivers/hosts"
	"github.com/Jenish-1235/ras/drivers/simulator"
	"github.com/Jenish-1235/ras/internal/engine"
	"github.com/Jenish-1235/ras/internal/ledger"
	"github.com/Jenish-1235/ras/internal/policy"
	"github.com/Jenish-1235/ras/pkg/driver"
)

// The SHA-256 of a code and of two tokens, as a caller would send them.
var (
	code   = strings.Repeat("c", 64)
	token  = strings.Repeat("1", 64)
	token2 = strings.Repeat("2", 64)
)

// yard is an engine with one target made of machines, vms, which the
// settings give one machine, and one that isn't, cloud.
func yard(t *testing.T, log *ledger.Log) *engine.Engine {
	t.Helper()
	e, err := engine.New(engine.Config{
		Actors: []policy.Actor{you, ci, agent}, Ledger: log,
		Machines: []engine.Machine{{ID: "vms-1", Target: "vms", TokenSHA256: strings.Repeat("f", 64)}},
		Drivers:  map[string]driver.Driver{"vms": hosts.New(nil, "", time.Now), "cloud": simulator.New(100)},
	})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestAMachineJoinsWithACodeThatWorksOnceAndIsStillKnownAfterARestart(t *testing.T) {
	log := ledger.Memory()
	e := yard(t, log)
	invite, err := e.Invite(you, "vms", "", code, start)
	if err != nil || !invite.Expires.Equal(start.Add(15*time.Minute)) {
		t.Fatalf("invite = %+v, %v", invite, err)
	}
	joined, err := e.Join(code, token, start.Add(time.Minute))
	if err != nil || joined.Target != "vms" || joined.ID != "vms-2" {
		t.Fatalf("joined %+v, %v; want a machine of vms named after it, past the one the settings name", joined, err)
	}
	if _, err := e.Join(code, token2, start.Add(2*time.Minute)); !isKind(err, engine.Invalid) || !strings.Contains(err.Error(), "isn't good") {
		t.Fatalf("the code worked twice: %v", err)
	}

	e = yard(t, log)
	if m, ok := e.Machine(token); !ok || m.ID != "vms-2" || m.Target != "vms" {
		t.Fatalf("after a restart the token belongs to %+v, %v", m, ok)
	}
	if m, ok := e.Machine(strings.Repeat("f", 64)); !ok || m.ID != "vms-1" {
		t.Fatalf("the machine the settings name is %+v, %v", m, ok)
	}
	if _, ok := e.Machine(token2); ok {
		t.Fatal("a token nobody joined with belongs to a machine")
	}
	for _, event := range log.Events() {
		if strings.Contains(string(event.Data), "ras_") {
			t.Fatalf("the ledger holds something that looks like a token: %s", event.Data)
		}
	}
}

func TestAJoinCodeRunsOutAndAnInviteIsRefusedWhereItCannotWork(t *testing.T) {
	e := yard(t, ledger.Memory())
	if _, err := e.Invite(you, "vms", "edge-1", code, start); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Join(code, token, start.Add(15*time.Minute)); !isKind(err, engine.Invalid) {
		t.Fatalf("a code was good after it ran out: %v", err)
	}
	other := strings.Repeat("d", 64)
	for want, try := range map[string]func() error{
		"isn't a target made of machines": func() error { _, err := e.Invite(you, "cloud", "", other, start); return err },
		"can't be a machine's name":       func() error { _, err := e.Invite(you, "vms", "Edge One", other, start); return err },
		"already belongs to RAS":          func() error { _, err := e.Invite(you, "vms", "vms-1", other, start); return err },
		"or is about to":                  func() error { _, err := e.Invite(you, "vms", "edge-1", other, start); return err },
		"kept as its SHA-256":             func() error { _, err := e.Invite(you, "vms", "", "ras_a-code-itself", start); return err },
	} {
		if err := try(); !isKind(err, engine.Invalid) || !strings.Contains(err.Error(), want) {
			t.Errorf("got %v, want a refusal about %q", err, want)
		}
	}
	// A name is promised only for as long as its invite can be used.
	if _, err := e.Invite(you, "vms", "edge-1", other, start.Add(15*time.Minute)); err != nil {
		t.Errorf("a name stayed taken by an invite that had run out: %v", err)
	}
	for _, actor := range []policy.Actor{ci, agent} {
		if _, err := e.Invite(actor, "vms", "", strings.Repeat("e", 64), start); !isKind(err, engine.Denied) {
			t.Errorf("%s added a machine: %v", actor.Name, err)
		}
	}
}

func TestABuildTiedToOneMachineIsRefusedAtOnceWhereAStageHasSeveral(t *testing.T) {
	fleet := hosts.New(nil, "", func() time.Time { return start })
	e, err := engine.New(engine.Config{
		Path:   []engine.StageSpec{{Name: "production", Target: "vms", Steps: []engine.Step{{Weight: 100}}}},
		Actors: []policy.Actor{you, ci}, Ledger: ledger.Memory(), Drivers: map[string]driver.Driver{"vms": fleet},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Attach(you, []engine.Service{{Name: "store"}}, "", start); err != nil {
		t.Fatal(err)
	}
	keeps := engine.Version{Service: "store", Tag: "1.0.0", Ref: "img", Listens: &engine.Listens{Port: 6379}, Data: "/data"}
	makes := engine.Version{Service: "store", Tag: "1.0.1", Ref: "img", Listens: &engine.Listens{Port: 6379},
		Settings: []engine.Setting{{Name: "TOKEN", Secret: "token", Generate: true}}}

	// One machine: both are taken.
	fleet.Sync("a", hosts.Report{})
	if _, err := e.PushVersion(context.Background(), ci, keeps, start); err != nil {
		t.Fatalf("a build that keeps data was refused on a stage with one machine: %v", err)
	}
	// A second machine joins the stage.
	fleet.Sync("b", hosts.Report{})
	keeps.Tag = "1.0.2"
	for want, build := range map[string]engine.Version{"data on disk, and production has 2 machines": keeps, "a secret each machine makes for itself, and production has 2 machines": makes} {
		if _, err := e.PushVersion(context.Background(), ci, build, start); !isKind(err, engine.Invalid) || !strings.Contains(err.Error(), want) {
			t.Errorf("got %v, want the build refused when it is handed over: %s", err, want)
		}
	}
}
