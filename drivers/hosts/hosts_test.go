package hosts

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Jenish-1235/ras/pkg/driver"
)

// fleet is a fleet on a clock the test moves, and hosts that do as they are told.
type fleet struct {
	*Fleet
	now     time.Time
	running map[string]string
	ways    map[string]string // by host: the revision it runs its version with
}

func newFleet() *fleet {
	f := &fleet{now: time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC), running: map[string]string{}, ways: map[string]string{}}
	f.Fleet = New(map[string]Run{"api": {Unit: "api.service"}}, "https://ras.example.com", func() time.Time { return f.now })
	return f
}

// sync has a host report what it runs and switch to what it is ordered.
func (f *fleet) sync(host string) string {
	status := Status{Version: f.running[host], Revision: f.ways[host], State: Running}
	order := f.Sync(host, Report{Services: map[string]Status{"api": status}}).Services["api"]
	if order.Version != "" {
		f.running[host], f.ways[host] = order.Version, order.Revision
	}
	return order.Version
}

// settle applies a split until the hosts named have all switched.
func (f *fleet) settle(t *testing.T, split driver.Split, hosts ...string) {
	t.Helper()
	work := driver.Workload{Target: "vms", Service: "api"}
	for range 5 {
		for _, h := range hosts {
			f.sync(h)
		}
		var pending *driver.Pending
		err := f.Apply(context.Background(), work, split)
		if err == nil {
			return
		}
		if !errors.As(err, &pending) {
			t.Fatal(err)
		}
	}
	t.Fatal("the fleet never settled")
}

func TestAHostThatWasAwayOrJoinsLateGetsWhatTheFleetRunsNow(t *testing.T) {
	f := newFleet()
	f.settle(t, driver.Split{Stable: "v1"}, "a", "b", "c")

	// c goes quiet, and the fleet moves to v2 without it.
	f.now = f.now.Add(time.Minute)
	f.settle(t, driver.Split{Stable: "v1", Candidate: "v2", Weight: 100}, "a", "b")

	if got := f.sync("c"); got != "v2" {
		t.Fatalf("the host that was away is told to run %q, want v2: the release finished without it", got)
	}
	if got := f.sync("d"); got != "v2" {
		t.Fatalf("a host that joins after the release is told to run %q, want v2", got)
	}
}

func TestAHostThatJoinsDuringACanaryStartsOnTheOldVersion(t *testing.T) {
	f := newFleet()
	f.settle(t, driver.Split{Stable: "v1"}, "a", "b", "c", "d")
	f.settle(t, driver.Split{Stable: "v1", Candidate: "v2", Weight: 25}, "a", "b", "c", "d")

	if got := f.sync("e"); got != "v1" {
		t.Fatalf("a host that joins during a canary is told to run %q, want v1 until the next step counts it in", got)
	}
	onNew := 0
	for _, h := range []string{"a", "b", "c", "d"} {
		if f.running[h] == "v2" {
			onNew++
		}
	}
	if onNew != 1 {
		t.Fatalf("%d of 4 hosts run v2 at 25%%, want 1", onNew)
	}
}

func TestPrepareNamesABuildByWhereItIsAndWhatItHashesTo(t *testing.T) {
	f := newFleet()
	sum := "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"
	got, err := f.Prepare(context.Background(), driver.Workload{Target: "vms", Service: "api"}, driver.Artifact{SHA256: sum}, driver.Options{})
	if err != nil || got != "https://ras.example.com/artifacts/"+sum+"#sha256="+sum {
		t.Fatalf("Prepare = %q, %v", got, err)
	}
	if _, err := f.Prepare(context.Background(), driver.Workload{}, driver.Artifact{SHA256: sum}, driver.Options{Env: map[string]string{"X": "1"}}); err == nil {
		t.Fatal("Prepare accepted settings to override, which hosts can't do yet")
	}
}

func TestOnlyAnImagePinnedByItsDigestIsAnImage(t *testing.T) {
	digest := "@sha256:" + strings.Repeat("a", 64)
	for version, want := range map[string]bool{
		"registry.example.com:5050/team/links" + digest: true,
		"links" + digest:                        true,
		"registry.example.com/links:1.4.0":      false, // a tag can move
		"registry.example.com/links@sha256:abc": false,
		"--privileged" + digest:                 false, // would be read as an option
		"https://example.com/links.tar.gz#sha256=" + strings.Repeat("a", 64): false,
	} {
		if got := IsImage(version); got != want {
			t.Errorf("IsImage(%q) = %v, want %v", version, got, want)
		}
	}
}

func TestAContainerServiceTakesAnImageAndNotAFolder(t *testing.T) {
	f := New(map[string]Run{"api": {Container: &Container{Publish: []string{"8080:80"}}}}, "https://ras.example.com", time.Now)
	_, err := f.Prepare(context.Background(), driver.Workload{Target: "metal", Service: "api"}, driver.Artifact{SHA256: strings.Repeat("a", 64)}, driver.Options{})
	if err == nil || !strings.Contains(err.Error(), "-image") {
		t.Fatalf("err = %v, want it to say the service is released with -image", err)
	}
}

func TestAFirstVersionAHostCannotRunIsRejectedNotWaitedForForever(t *testing.T) {
	f := New(map[string]Run{"api": {Unit: "api.service"}}, "https://ras.example.com", time.Now)
	work := driver.Workload{Target: "metal", Service: "api"}
	f.Sync("a", Report{})
	_ = f.Apply(context.Background(), work, driver.Split{Stable: "v1"})
	// The host tries what it was ordered, the way it was ordered, and can't run it.
	order := f.Sync("a", Report{}).Services["api"]
	f.Sync("a", Report{Services: map[string]Status{"api": {State: Failed, Rejected: order.Version, RejectedRevision: order.Revision, Detail: "it didn't answer its health check"}}})

	var rejected *driver.Rejected
	if err := f.Apply(context.Background(), work, driver.Split{Stable: "v1"}); !errors.As(err, &rejected) || !strings.Contains(rejected.Detail, "health check") {
		t.Fatalf("err = %v, want the first version rejected with the host's reason", err)
	}
}

func TestTheSameImageRunAnotherWayIsSomethingNewToSwitchTo(t *testing.T) {
	f := newFleet()
	store := driver.Workload{Target: "vms", Service: "store"}
	before := driver.Spec{Port: 6379, HostPort: 20000}
	after := driver.Spec{Port: 6379, HostPort: 20000, Command: []string{"redis-server", "--appendonly", "yes"}}
	hosts := map[string]Status{}
	sync := func(host string) Order {
		order := f.Sync(host, Report{Services: map[string]Status{"store": hosts[host]}}).Services["store"]
		return order
	}
	follow := func(host string) {
		order := sync(host)
		hosts[host] = Status{Version: order.Version, Revision: order.Revision, State: Running}
		sync(host)
	}
	sync("a")
	sync("b")
	_ = f.Apply(context.Background(), store, driver.Split{Stable: "img", StableSpec: before})
	follow("a")
	follow("b")
	if err := f.Apply(context.Background(), store, driver.Split{Stable: "img", StableSpec: before}); err != nil {
		t.Fatalf("both hosts run it: %v", err)
	}
	first := hosts["a"].Revision

	// The next version is the same image, started another way. Half the
	// hosts are told first, and the fleet isn't done until they have changed.
	half := driver.Split{Stable: "img", StableSpec: before, Candidate: "img", CandidateSpec: after, Weight: 50}
	var pending *driver.Pending
	if err := f.Apply(context.Background(), store, half); !errors.As(err, &pending) {
		t.Fatalf("got %v, want the fleet to wait: no host runs it the new way yet", err)
	}
	a, b := sync("a"), sync("b")
	if (a.Revision == first) == (b.Revision == first) {
		t.Fatalf("the hosts were ordered %q and %q, want one the old way and one the new", a.Revision, b.Revision)
	}
	follow("a")
	follow("b")
	if err := f.Apply(context.Background(), store, half); err != nil {
		t.Fatalf("each host runs it the way it was told: %v", err)
	}

	// A host that couldn't run it the old way is still asked to try the new one.
	hosts["a"] = Status{State: Failed, Rejected: "img", RejectedRevision: first, Detail: "it didn't start"}
	sync("a")
	whole := driver.Split{Stable: "img", StableSpec: after}
	var rejected *driver.Rejected
	if err := f.Apply(context.Background(), store, whole); errors.As(err, &rejected) {
		t.Fatalf("a failure of the old way counted against the new one: %v", err)
	}
}

const migration = "registry.example.com/api/migrate@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

// yard is a fleet of two hosts whose one service runs as a container, on a
// clock the test moves.
func yard() (*Fleet, *time.Time, driver.Workload) {
	now := time.Date(2026, 11, 11, 9, 0, 0, 0, time.UTC)
	container := &Container{Publish: []string{"8080:80"}, EnvFile: "/etc/api/api.env", Network: "api"}
	f := New(map[string]Run{"api": {Container: container}}, "", func() time.Time { return now })
	f.Sync("a", Report{})
	f.Sync("b", Report{})
	return f, &now, driver.Workload{Target: "metal", Service: "api"}
}

func TestAJobRunsOnOneHostOnceAndNoOtherHostIsGivenIt(t *testing.T) {
	f, _, work := yard()
	job := driver.Job{ID: "r-0007/production/0", Name: "migrate", Image: migration}

	var pending *driver.Pending
	if err := f.Run(context.Background(), work, job); !errors.As(err, &pending) || pending.Detail != "host a is running it" {
		t.Fatalf("err = %v, want RAS waiting for host a", err)
	}
	order, given := f.Sync("a", Report{}).Jobs[job.ID]
	if !given || order.Image != migration || order.Container.EnvFile != "/etc/api/api.env" || order.Container.Network != "api" || len(order.Container.Publish) != 0 {
		t.Fatalf("host a's order = %+v, want the job with the service's settings and network, and no ports", order)
	}
	if jobs := f.Sync("b", Report{}).Jobs; len(jobs) != 0 {
		t.Fatalf("host b was given %v, want nothing: a job runs once for the target", jobs)
	}

	f.Sync("a", Report{Jobs: map[string]JobStatus{job.ID: {State: Running}}})
	if err := f.Run(context.Background(), work, job); !errors.As(err, &pending) {
		t.Fatalf("err = %v, want RAS still waiting while the job runs", err)
	}
	f.Sync("a", Report{Jobs: map[string]JobStatus{job.ID: {State: Done}}})
	for range 2 {
		if err := f.Run(context.Background(), work, job); err != nil {
			t.Fatalf("err = %v, want the job finished, however often it is asked for", err)
		}
	}
	if jobs := f.Sync("a", Report{}).Jobs; len(jobs) != 0 {
		t.Fatalf("host a was given %v again, want a finished job never ordered twice", jobs)
	}
}

func TestAJobThatFailsIsRejectedWithWhatItSaid(t *testing.T) {
	f, _, work := yard()
	job := driver.Job{ID: "r-0008/staging/0", Name: "migrate", Image: migration}
	_ = f.Run(context.Background(), work, job)
	f.Sync("a", Report{Jobs: map[string]JobStatus{job.ID: {State: Failed, Detail: `apply 039: relation "labs" already exists`}}})

	var rejected *driver.Rejected
	if err := f.Run(context.Background(), work, job); !errors.As(err, &rejected) || rejected.Detail != `host a: apply 039: relation "labs" already exists` {
		t.Fatalf("err = %v, want the job rejected with the host and what the job said", err)
	}
}

func TestAJobGoesToAnotherHostWhenItsHostWentQuietBeforeItWasSentIt(t *testing.T) {
	f, now, work := yard()
	job := driver.Job{ID: "r-0009/production/0", Name: "migrate", Image: migration}
	_ = f.Run(context.Background(), work, job)

	*now = now.Add(offlineAfter + time.Second)
	f.Sync("b", Report{})
	var pending *driver.Pending
	if err := f.Run(context.Background(), work, job); !errors.As(err, &pending) || pending.Detail != "host b is running it" {
		t.Fatalf("err = %v, want the job given to host b", err)
	}
	// Host a comes back and says it finished. The job is host b's now.
	f.Sync("a", Report{Jobs: map[string]JobStatus{job.ID: {State: Done}}})
	if err := f.Run(context.Background(), work, job); !errors.As(err, &pending) {
		t.Fatalf("err = %v, want only the host the job was given to believed about it", err)
	}
}

func TestAJobSentToAHostThatWentQuietIsNeverGivenToAnother(t *testing.T) {
	f, now, work := yard()
	job := driver.Job{ID: "r-0010/production/0", Name: "migrate", Image: migration}
	_ = f.Run(context.Background(), work, job)
	if first := f.Sync("a", Report{}).Jobs[job.ID]; first.Name != "migrate" || first.Again {
		t.Fatalf("host a's first order = %+v, want the job, sent for the first time", first)
	}

	*now = now.Add(time.Hour)
	if jobs := f.Sync("b", Report{}).Jobs; len(jobs) != 0 {
		t.Fatalf("host b was given %v while host a may still run the job, want nothing: it would run twice at once", jobs)
	}
	var pending *driver.Pending
	if err := f.Run(context.Background(), work, job); !errors.As(err, &pending) || pending.Detail != "host a went quiet while running it; waiting for it" {
		t.Fatalf("err = %v, want RAS waiting for host a and saying why", err)
	}

	// Host a's agent started again: it is told the job was sent before, so
	// it looks for it instead of starting it, and says how it ended.
	if again := f.Sync("a", Report{}).Jobs[job.ID]; !again.Again {
		t.Fatalf("host a's order after it came back = %+v, want it marked as sent before", again)
	}
	f.Sync("a", Report{Jobs: map[string]JobStatus{job.ID: {State: Done}}})
	if err := f.Run(context.Background(), work, job); err != nil {
		t.Fatalf("err = %v, want the job finished on host a", err)
	}
}

func TestAJobNeedsAContainerServiceAnImagePinnedByDigestAndAHost(t *testing.T) {
	f, now, work := yard()
	if err := f.Run(context.Background(), work, driver.Job{ID: "1", Name: "migrate", Image: "registry.example.com/api/migrate:latest"}); err == nil || !strings.Contains(err.Error(), "pinned by its digest") {
		t.Fatalf("err = %v, want a tag refused", err)
	}
	units := New(map[string]Run{"api": {Unit: "api.service"}}, "", time.Now)
	if err := units.Run(context.Background(), work, driver.Job{ID: "1", Name: "migrate", Image: migration}); err == nil || !strings.Contains(err.Error(), "doesn't run as a container") {
		t.Fatalf("err = %v, want a job refused for a service that isn't a container", err)
	}
	*now = now.Add(offlineAfter + time.Second)
	if err := f.Run(context.Background(), work, driver.Job{ID: "2", Name: "migrate", Image: migration}); err == nil || !strings.Contains(err.Error(), "no host of metal is online") {
		t.Fatalf("err = %v, want it said that no host is there to run it", err)
	}
}

func TestAVersionThatSaysHowItRunsNeedsNoSettingUp(t *testing.T) {
	f := newFleet()
	cart := driver.Workload{Target: "vms", Service: "cart"}
	f.Sync("a", Report{})
	if err := f.Apply(context.Background(), cart, driver.Split{Stable: "v1"}); err == nil || !strings.Contains(err.Error(), "doesn't know how cart runs") {
		t.Fatalf("a version that says nothing, of a service nobody set up, was applied: %v", err)
	}

	said := driver.Spec{Port: 8080, HostPort: 20000, Owner: "5"}
	var pending *driver.Pending
	if err := f.Apply(context.Background(), cart, driver.Split{Stable: "v1", StableSpec: said}); !errors.As(err, &pending) {
		t.Fatalf("a version that says how it runs wasn't taken: %v", err)
	}
	order := f.Sync("a", Report{}).Services["cart"]
	if order.Version != "v1" || order.Container == nil || order.Container.Publish[0] != "20000:8080" || order.Container.Network != "ras-5" || order.Health != "tcp://127.0.0.1:20000" {
		t.Fatalf("the host was ordered %+v, want its own port published on the platform's and probed there", order)
	}

	// Told to run nothing, the host is still told it was a container.
	if err := f.Apply(context.Background(), cart, driver.Split{}); !errors.As(err, &pending) {
		t.Fatal(err)
	}
	if order := f.Sync("a", Report{}).Services["cart"]; order.Version != "" || order.Container == nil {
		t.Fatalf("the host was ordered %+v, want nothing to run and a container to stop", order)
	}
}

func TestEachHostRunsItsVersionTheWayThatVersionSays(t *testing.T) {
	f := newFleet()
	cart := driver.Workload{Target: "vms", Service: "cart"}
	old, changed := driver.Spec{Port: 8080, HostPort: 20000}, driver.Spec{Port: 9090, HostPort: 20000, Health: "/healthz"}
	f.Sync("a", Report{})
	f.Sync("b", Report{})
	_ = f.Apply(context.Background(), cart, driver.Split{Stable: "v1", StableSpec: old})
	_ = f.Apply(context.Background(), cart, driver.Split{Stable: "v1", StableSpec: old, Candidate: "v2", CandidateSpec: changed, Weight: 50})

	orders := map[string]Order{}
	for _, host := range []string{"a", "b"} {
		order := f.Sync(host, Report{}).Services["cart"]
		orders[order.Version] = order
	}
	if got := orders["v1"]; got.Container.Publish[0] != "20000:8080" || got.Health != "tcp://127.0.0.1:20000" {
		t.Fatalf("the host on the old version was ordered %+v, want the old version's way", got)
	}
	if got := orders["v2"]; got.Container.Publish[0] != "20000:9090" || got.Health != "http://127.0.0.1:20000/healthz" {
		t.Fatalf("the host on the new version was ordered %+v, want the new version's way", got)
	}
}

func TestAJobOfAServiceNobodySetUpRunsOnANetworkOfItsOwn(t *testing.T) {
	f := newFleet()
	f.Sync("a", Report{})
	var pending *driver.Pending
	if err := f.Run(context.Background(), driver.Workload{Target: "vms", Service: "cart"}, driver.Job{ID: "1", Name: "migrate", Image: migration}); !errors.As(err, &pending) {
		t.Fatalf("a first job, before any version ran: %v", err)
	}
	job := f.Sync("a", Report{}).Jobs["1"]
	if job.Container.Network != "ras-cart" || len(job.Container.Publish) != 0 {
		t.Fatalf("the job was ordered %+v, want the shared network and no port", job)
	}
}

func TestAVersionsSettingsBecomeItsContainersEnvironmentAndItsJobs(t *testing.T) {
	f := newFleet()
	cart := driver.Workload{Target: "vms", Service: "cart"}
	said := driver.Spec{Port: 7070, HostPort: 20001, Owner: "5", Secrets: []driver.Secret{{Name: "API_KEY", Key: "api-key"}}, Settings: []driver.Setting{
		{Name: "REDIS_ADDR", Value: "redis.internal:6379"},
		{Name: "CATALOG_ADDR", Peer: "catalog", PeerPort: 20000},
	}}
	f.Sync("a", Report{})
	_ = f.Apply(context.Background(), cart, driver.Split{Stable: "v1", StableSpec: said})
	how := f.Sync("a", Report{}).Services["cart"].Container
	if how.Env["REDIS_ADDR"] != "redis.internal:6379" || how.Env["CATALOG_ADDR"] != "ras-host:20000" || how.Machine != Machine {
		t.Fatalf("the host was ordered %+v, want the settings written out and catalog reached on this machine at its port", how)
	}
	if len(how.Secrets) != 1 || how.Secrets[0] != (Secret{Name: "API_KEY", Key: "api-key"}) || how.Owner != "5" {
		t.Fatalf("the host must hold %+v for %q, want the version's secret under its owner", how.Secrets, how.Owner)
	}

	// A job runs with its version's settings and no port.
	var pending *driver.Pending
	if err := f.Run(context.Background(), cart, driver.Job{ID: "1", Name: "migrate", Image: migration, Spec: said}); !errors.As(err, &pending) {
		t.Fatal(err)
	}
	job := f.Sync("a", Report{}).Jobs["1"].Container
	if job.Env["REDIS_ADDR"] != "redis.internal:6379" || len(job.Publish) != 0 || job.Network != "ras-5" {
		t.Fatalf("the job was ordered %+v, want its version's settings and no port", job)
	}
}

func TestTheJoinScriptFetchesFromRASChecksWhatItFetchedAndHandsOver(t *testing.T) {
	script := string(JoinScript("https://ras.example.com/"))
	for _, want := range []string{
		`"https://ras.example.com/cli/ras-linux-$arch"`,
		`"https://ras.example.com/cli/SHA256SUMS"`,
		"does not match its checksum",
		`exec /usr/local/bin/ras join "https://ras.example.com" "$1"`,
	} {
		if !strings.Contains(script, want) {
			t.Errorf("the script lacks %s:\n%s", want, script)
		}
	}
	if strings.Contains(script, "{ras}") {
		t.Fatal("the script still has a placeholder")
	}
}

func TestAServiceThatKeepsDataRunsOnOneMachineAndIsNeverGivenASecondCopy(t *testing.T) {
	f := newFleet()
	redis := driver.Workload{Target: "vms", Service: "redis"}
	keeps := driver.Spec{Port: 6379, HostPort: 20000, Data: "/data", Command: []string{"redis-server", "--appendonly", "yes"}}
	f.Sync("a", Report{})
	_ = f.Apply(context.Background(), redis, driver.Split{Stable: "v1", StableSpec: keeps})
	order := f.Sync("a", Report{Services: map[string]Status{"redis": {Version: "v1", State: Running}}}).Services["redis"]
	if order.Container.Data != "/data" || strings.Join(order.Container.Command, " ") != "redis-server --appendonly yes" {
		t.Fatalf("the host was ordered %+v, want its data kept and its command passed on", order.Container)
	}

	// A second machine joins the stage. It is not given the service: its
	// copy would start empty.
	if _, given := f.Sync("b", Report{}).Services["redis"]; given {
		t.Fatal("a machine that joined later was given a copy of a service that keeps data")
	}
	// And the next version is refused there, with the reason.
	var rejected *driver.Rejected
	err := f.Apply(context.Background(), redis, driver.Split{Stable: "v1", StableSpec: keeps, Candidate: "v2", CandidateSpec: keeps, Weight: 100})
	if !errors.As(err, &rejected) || !strings.Contains(rejected.Detail, "redis has data on disk and vms has 2 machines") {
		t.Fatalf("got %v, want the version refused where two machines would each keep a copy", err)
	}
	// It can still be told to run nothing.
	if err := f.Apply(context.Background(), redis, driver.Split{}); errors.As(err, &rejected) {
		t.Fatalf("a service that keeps data couldn't be retired: %v", err)
	}
}

func TestAJobGetsNeitherItsServicesCommandNorItsData(t *testing.T) {
	f := newFleet()
	f.Sync("a", Report{})
	said := driver.Spec{Port: 6379, HostPort: 20000, Data: "/data", Command: []string{"redis-server"}}
	_ = f.Run(context.Background(), driver.Workload{Target: "vms", Service: "redis"}, driver.Job{ID: "1", Name: "migrate", Image: migration, Spec: said})
	if job := f.Sync("a", Report{}).Jobs["1"].Container; job.Data != "" || len(job.Command) != 0 || len(job.Publish) != 0 {
		t.Fatalf("the job was ordered %+v, want its own program, with no port and no data", job)
	}
}

func TestASecretEachMachineMakesForItselfIsRefusedOnSeveralMachines(t *testing.T) {
	f := newFleet()
	app := driver.Workload{Target: "vms", Service: "app"}
	made := driver.Spec{Port: 3000, HostPort: 20000, Owner: "35", Secrets: []driver.Secret{{Name: "TOKEN_SECRET", Key: "token-secret", Generate: true}}}
	given := made
	given.Secrets = []driver.Secret{{Name: "TOKEN_SECRET", Key: "token-secret"}}
	f.Sync("a", Report{})
	f.Sync("b", Report{})

	var rejected *driver.Rejected
	if err := f.Apply(context.Background(), app, driver.Split{Stable: "v1", StableSpec: made}); !errors.As(err, &rejected) || !strings.Contains(rejected.Detail, "a secret each machine makes for itself and vms has 2 machines") {
		t.Fatalf("got %v, want it refused: two machines would sign with two different secrets", err)
	}
	// One a person put on every machine is the same everywhere.
	var pending *driver.Pending
	if err := f.Apply(context.Background(), app, driver.Split{Stable: "v1", StableSpec: given}); !errors.As(err, &pending) {
		t.Fatalf("a secret that people provide was refused on two machines: %v", err)
	}
}

func TestAnAddressIsWrittenTheWayItsSettingAsksAndHealthExpectsItsText(t *testing.T) {
	f := newFleet()
	bridge := driver.Workload{Target: "vms", Service: "bridge"}
	said := driver.Spec{Port: 80, HostPort: 20001, Health: "/", Expect: "Welcome", Owner: "7", Settings: []driver.Setting{
		{Name: "CONNECTION", Peer: "redis", PeerPort: 20000, Form: "redis://{address}/0"},
	}, Secrets: []driver.Secret{{Name: "DATABASE_URL", Key: "db-password", Form: "postgres://app:{secret}@db/app"}}}
	f.Sync("a", Report{})
	_ = f.Apply(context.Background(), bridge, driver.Split{Stable: "v1", StableSpec: said})
	order := f.Sync("a", Report{}).Services["bridge"]
	if got := order.Container.Env["CONNECTION"]; got != "redis://ras-host:20000/0" {
		t.Fatalf("CONNECTION = %q, want the address written as asked", got)
	}
	// A secret is written into its value on the host, where it is kept.
	if got := order.Container.Secrets[0]; got != (Secret{Name: "DATABASE_URL", Key: "db-password", Form: "postgres://app:{secret}@db/app"}) {
		t.Fatalf("the host was told %+v, want the secret's name and the value it is a part of", got)
	}
	if order.Health != "http://127.0.0.1:20001/" || order.Expect != "Welcome" {
		t.Fatalf("health is asked at %q for %q, want the page and its text", order.Health, order.Expect)
	}
}

func TestAWorkerPublishesNoPortAndIsKnownToItsNeighboursByTheNameTheyUse(t *testing.T) {
	f := newFleet()
	f.Sync("a", Report{})
	worker := driver.Spec{HostPort: 20003, Owner: "7"}
	_ = f.Apply(context.Background(), driver.Workload{Target: "vms", Service: "vote-worker"}, driver.Split{Stable: "v1", StableSpec: worker})
	order := f.Sync("a", Report{}).Services["vote-worker"]
	if order.Container == nil || len(order.Container.Publish) != 0 || order.Health != "" || order.Container.Network != "ras-7" {
		t.Fatalf("the host was ordered %+v with health %q, want no port, no address to ask, and its project's network", order.Container, order.Health)
	}

	store := driver.Spec{Port: 5432, HostPort: 20004, Owner: "7", Alias: "db"}
	_ = f.Apply(context.Background(), driver.Workload{Target: "vms", Service: "vote-db"}, driver.Split{Stable: "v1", StableSpec: store})
	if got := f.Sync("a", Report{}).Services["vote-db"].Container; len(got.Aliases) != 1 || got.Aliases[0] != "db" || got.Network != "ras-7" {
		t.Fatalf("the host was ordered %+v, want the store known as db on the same network", got)
	}
}

func TestAServiceThatNeverStartedAlreadyRunsNothing(t *testing.T) {
	f := newFleet()
	reader := driver.Workload{Target: "vms", Service: "reader"}
	f.Sync("a", Report{})

	// A first release replaced before its version started anywhere is
	// rolled back by telling the target to run nothing. Nothing ever ran,
	// so that is already so, and the rollback must not wait for it.
	if err := f.Apply(context.Background(), reader, driver.Split{}); err != nil {
		t.Fatalf("got %v, want it done: nothing of reader runs on vms", err)
	}
	// A split that names a version still needs to be told how it runs.
	if err := f.Apply(context.Background(), reader, driver.Split{Stable: "v1"}); err == nil || !strings.Contains(err.Error(), "doesn't know how reader runs") {
		t.Fatalf("got %v, want it refused: a version came without how it runs", err)
	}
	// And a host that says it runs the service can't be taken for stopped.
	f.Sync("a", Report{Services: map[string]Status{"reader": {Version: "v0", State: Running}}})
	if err := f.Apply(context.Background(), reader, driver.Split{}); err == nil {
		t.Fatal("a service a host says it runs was taken for one that runs nothing")
	}
}

func TestALoadTestIsGivenToOneHostAndItsMeasureComesBack(t *testing.T) {
	f := newFleet()
	api := driver.Workload{Target: "vms", Service: "api"}
	trial := driver.Trial{ID: "r-0001/staging/trial", Path: "/healthz", Rate: 40, Seconds: 30, Spec: driver.Spec{Port: 8080, HostPort: 20001}}
	f.Sync("a", Report{})

	var pending *driver.Pending
	if _, err := f.Try(context.Background(), api, trial); !errors.As(err, &pending) {
		t.Fatalf("got %v, want it handed to a host and waited for", err)
	}
	order := f.Sync("a", Report{}).Jobs[trial.ID]
	if order.Trial == nil || *order.Trial != (TrialOrder{URL: "http://127.0.0.1:20001/healthz", Rate: 40, Seconds: 30}) || order.Image != "" {
		t.Fatalf("the host was ordered %+v, want a load test of the service on its own address", order)
	}
	measured := driver.Measure{Requests: 1200, ErrorRate: 0.5, P50: 4, P95: 11, P99: 20}
	f.Sync("a", Report{Jobs: map[string]JobStatus{trial.ID: {State: Done, Measure: &measured}}})
	if got, err := f.Try(context.Background(), api, trial); err != nil || got != measured {
		t.Fatalf("got %+v, %v; want what the host measured", got, err)
	}
	// A service with no port has nothing a load test could ask.
	var rejected *driver.Rejected
	if _, err := f.Try(context.Background(), api, driver.Trial{ID: "x", Path: "/", Spec: driver.Spec{HostPort: 20001}}); !errors.As(err, &rejected) {
		t.Fatalf("got %v, want a worker's load test refused", err)
	}
}

func TestAJobThatJustEndedIsNeverForgottenBeforeItsEndIsRead(t *testing.T) {
	f, now, work := yard()
	ids := make([]string, maxTasks)
	for i := range ids {
		ids[i] = fmt.Sprintf("r-%04d/production/0", i)
		_ = f.Run(context.Background(), work, driver.Job{ID: ids[i], Name: "migrate", Image: migration})
		host := "a"
		if _, given := f.Sync("a", Report{}).Jobs[ids[i]]; !given {
			host = "b"
		}
		f.Sync(host, Report{Jobs: map[string]JobStatus{ids[i]: {State: Done}}})
	}
	// One more job, with as many as can be kept: the one that just ended
	// is still known, and asked again it isn't run again.
	_ = f.Run(context.Background(), work, driver.Job{ID: "r-9999/production/0", Name: "migrate", Image: migration})
	if err := f.Run(context.Background(), work, driver.Job{ID: ids[maxTasks-1], Name: "migrate", Image: migration}); err != nil {
		t.Fatalf("a job that had just ended was forgotten and handed out again: %v", err)
	}
	// Long after, ended jobs make room.
	*now = now.Add(time.Hour)
	f.Sync("a", Report{})
	f.Sync("b", Report{})
	_ = f.Run(context.Background(), work, driver.Job{ID: "r-9998/production/0", Name: "migrate", Image: migration})
	f.mu.Lock()
	kept := len(f.tasks)
	f.mu.Unlock()
	if kept > maxTasks/2 {
		t.Fatalf("%d jobs kept an hour after they ended, want them forgotten", kept)
	}
}

func TestAJobOfTheServicesOwnImageIsOrderedWithItsCommand(t *testing.T) {
	f, _, work := yard()
	job := driver.Job{ID: "r-0007/production/0", Name: "migrate", Image: migration, Command: []string{"api", "migrate"}}
	_ = f.Run(context.Background(), work, job)
	order := f.Sync("a", Report{}).Jobs[job.ID]
	if order.Name == "" {
		order = f.Sync("b", Report{}).Jobs[job.ID]
	}
	if strings.Join(order.Container.Command, " ") != "api migrate" {
		t.Fatalf("the order = %+v, want the job's command", order)
	}
}

func TestANameIsTheRoutersBusinessNotAReasonToStartAContainerAgain(t *testing.T) {
	spec := driver.Spec{Port: 8080, HostPort: 20006, Health: "/", Public: true}
	before := described(spec)
	spec.Host, spec.Internal = "shop.staging.example.com", true
	after := described(spec)
	if after.Container.Host != "shop.staging.example.com" || !after.Container.Internal || revision(after) != revision(before) {
		t.Fatalf("host %q, revisions %s and %s: want the name carried and the way it runs unchanged", after.Container.Host, revision(before), revision(after))
	}
}
