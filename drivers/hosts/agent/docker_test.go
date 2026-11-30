package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Jenish-1235/ras/drivers/hosts"
)

// fakeDocker puts a docker on the PATH that writes down how it was called
// and answers as a docker would with no containers, or with one already
// there when present is set.
func fakeDocker(t *testing.T, present bool) (calls func() []string) {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "calls")
	inspect := `echo "error: no such object: $3" >&2; exit 1` // as Docker 29 says it
	if present {
		inspect = `echo running`
	}
	// A program that fails to connect prints the address it was given.
	leak := `echo "panic: dial postgres://shop:s3cret-value@db/shop: connection refused"`
	script := "#!/bin/sh\necho \"$*\" >> " + log + "\ncase \"$1\" in\n  inspect) " + inspect + ";;\n  wait) echo 0;;\n  network) if [ \"$3\" = bridge ] && [ -z \"$NO_GATEWAY\" ]; then echo \"172.17.0.1 \"; fi;;\n  logs) " + leak + ";;\n  run) if [ -n \"$FAIL_JOB\" ]; then " + leak + "; exit 1; fi;;\nesac\n"
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return func() []string {
		raw, _ := os.ReadFile(log)
		return strings.Split(strings.TrimSpace(string(raw)), "\n")
	}
}

var jobImage = "registry.example.com/api/worker@sha256:" + strings.Repeat("d", 64)

func TestAJobsContainerIsNamedAfterItsRunAndNoServicesName(t *testing.T) {
	calls := fakeDocker(t, false)
	if err := (Docker{}).Finish(context.Background(), "r-0001/staging/0", "api", "worker", jobImage, hosts.Container{}, false); err != nil {
		t.Fatal(err)
	}
	service, _ := containerName("api-worker")
	for _, call := range calls() {
		if strings.Contains(call, " "+service+" ") || strings.HasSuffix(call, " "+service) {
			t.Fatalf("docker was told %q, which touches the container of the service api-worker", call)
		}
	}
	if run := calls()[len(calls())-1]; !strings.HasPrefix(run, "run --name ras-job.api.worker.") || !strings.Contains(run, "--label ras.job=api ") {
		t.Fatalf("the job ran as %q, want a container named after its run, kept when it ends and marked as a job's", run)
	}
	if prune := calls()[len(calls())-2]; prune != "container prune --force --filter label=ras.job --filter until=75m" {
		t.Fatalf("before the run docker was told %q, want the jobs' containers kept long enough let go", prune)
	}
}

func TestARunOrderedBeforeThatIsGoneIsNeverStartedAgain(t *testing.T) {
	calls := fakeDocker(t, false)
	err := (Docker{}).Finish(context.Background(), "r-0001/staging/0", "api", "migrate", jobImage, hosts.Container{}, true)
	if err == nil || !strings.Contains(err.Error(), "it may have run") {
		t.Fatalf("err = %v, want it said the job may have run", err)
	}
	for _, call := range calls() {
		if !strings.HasPrefix(call, "inspect ") {
			t.Fatalf("docker was told %q, want the run only looked for", call)
		}
	}
}

func TestTheSameRunOfAJobFoundAfterARestartIsWaitedForAndNotStartedAgain(t *testing.T) {
	calls := fakeDocker(t, true)
	if err := (Docker{}).Finish(context.Background(), "r-0001/staging/0", "api", "migrate", jobImage, hosts.Container{}, false); err != nil {
		t.Fatal(err)
	}
	for _, call := range calls() {
		if strings.HasPrefix(call, "run ") || strings.HasPrefix(call, "rm ") {
			t.Fatalf("docker was told %q, want the run that is there waited for", call)
		}
	}
	if last := calls()[len(calls())-1]; !strings.HasPrefix(last, "wait ras-job.api.migrate.") {
		t.Fatalf("the last call was %q, want a wait for the run that is there", last)
	}
}

func TestOnlyTheEndOfWhatACommandPrintsIsKept(t *testing.T) {
	out := &tail{max: 8}
	_, _ = out.Write([]byte("0123456789"))
	_, _ = out.Write([]byte("ab"))
	if string(out.kept) != "456789ab" {
		t.Fatalf("kept %q, want the last 8 bytes", out.kept)
	}
}

func TestAJobOfTheServicesOwnImageRunsWithItsCommand(t *testing.T) {
	calls := fakeDocker(t, false)
	if err := (Docker{}).Finish(context.Background(), "r-0001/staging/0", "api", "migrate", jobImage, hosts.Container{Command: []string{"api", "migrate"}}, false); err != nil {
		t.Fatal(err)
	}
	if run := calls()[len(calls())-1]; !strings.HasSuffix(run, jobImage+" api migrate") {
		t.Fatalf("the job ran as %q, want its image started with its command", run)
	}
}

func TestThePublicServiceLeavesPort80ToTheRouter(t *testing.T) {
	calls := fakeDocker(t, false)
	how := hosts.Container{Publish: []string{"20006:8080"}, Public: true}
	if err := (Docker{Secrets: t.TempDir()}).Replace(context.Background(), "frontend", jobImage, "", how); err != nil {
		t.Fatal(err)
	}
	if run := calls()[len(calls())-1]; !strings.Contains(run, "--publish 127.0.0.1:20006:8080 --publish 172.17.0.1:20006:8080 ") || strings.Contains(run, "--publish 80:") {
		t.Fatalf("docker ran %q, want the platform's port only, on the machine's own addresses: the router owns port 80", run)
	}
}

func TestAPortIsNeverPublishedOnEveryAddressEvenWithoutTheGateway(t *testing.T) {
	calls := fakeDocker(t, false)
	t.Setenv("NO_GATEWAY", "1")
	how := hosts.Container{Publish: []string{"20013:5432"}}
	if err := (Docker{Secrets: t.TempDir()}).Replace(context.Background(), "cart-db", jobImage, "", how); err != nil {
		t.Fatal(err)
	}
	if run := calls()[len(calls())-1]; !strings.Contains(run, " --publish 127.0.0.1:20013:5432 ") || strings.Count(run, "--publish") != 1 {
		t.Fatalf("docker ran %q, want the store's port on loopback alone until the gateway is found", run)
	}
}

func TestWhatAContainerPrintedIsReportedWithoutItsSecrets(t *testing.T) {
	fakeDocker(t, false)
	keep := t.TempDir()
	if err := os.MkdirAll(filepath.Join(keep, "7"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(keep, "7", "db-password"), []byte("s3cret-value\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	d := Docker{Secrets: keep}
	how := hosts.Container{Owner: "7", Secrets: []hosts.Secret{{Name: "DATABASE_URL", Key: "db-password", Form: "postgres://shop:{secret}@db/shop"}}}
	said, err := d.Said(context.Background(), "shop", how)
	if err != nil || strings.Contains(said, "s3cret-value") || !strings.Contains(said, "postgres://shop:[secret db-password]@db") {
		t.Fatalf("it said %q, %v; want what the container printed with its secret hidden", said, err)
	}
	t.Setenv("FAIL_JOB", "1")
	if err := d.Finish(context.Background(), "r-0001/staging/0", "shop", "migrate", jobImage, how, false); err == nil || strings.Contains(err.Error(), "s3cret-value") || !strings.Contains(err.Error(), "[secret db-password]") {
		t.Fatalf("the job failed with %v, want what it printed with its secret hidden", err)
	}
}

func TestOnlyASecretLongEnoughToBeToldFromTextIsHidden(t *testing.T) {
	got := hidden("port 80 refused; token abcdef123 rejected", map[string]string{"port": "80", "token": "abcdef123"})
	if got != "port 80 refused; token [secret token] rejected" {
		t.Fatalf("hidden = %q, want the token hidden and an ordinary short word left", got)
	}
}

func TestTheSlotOfAContainerIsReadWhetherItHasOneOrIsntThere(t *testing.T) {
	for _, present := range []bool{false, true} { // the fake prints no slot label for a container that is there
		fakeDocker(t, present)
		if slot, slotted, err := (Docker{}).Slot(context.Background(), "frontend"); err != nil || slotted || slot != 0 {
			t.Errorf("present %v: got %d %v %v, want no slot and no error", present, slot, slotted, err)
		}
	}
}

func TestAServiceLeftRunningAsNextIsRenamedBackNeverRemoved(t *testing.T) {
	calls := fakeDocker(t, false) // the service's own container is gone
	how := hosts.Container{Publish: []string{"20006:8080"}}
	err := (Docker{Secrets: t.TempDir()}).StartBeside(context.Background(), "frontend", jobImage, "", 1, how)
	got := strings.Join(calls(), "\n")
	if err == nil || !strings.Contains(got, "rename ras-frontend.next ras-frontend") || strings.Contains(got, "rm --force ras-frontend.next") {
		t.Fatalf("%v, docker was asked:\n%s\nwant the live .next renamed back and not removed", err, got)
	}
}
