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
	script := "#!/bin/sh\necho \"$*\" >> " + log + "\ncase \"$1\" in\n  inspect) " + inspect + ";;\n  wait) echo 0;;\nesac\n"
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
	if err := (Docker{}).Finish(context.Background(), "r-0001/staging/0", "api", "worker", jobImage, hosts.Container{}); err != nil {
		t.Fatal(err)
	}
	service, _ := containerName("api-worker")
	for _, call := range calls() {
		if strings.Contains(call, " "+service+" ") || strings.HasSuffix(call, " "+service) {
			t.Fatalf("docker was told %q, which touches the container of the service api-worker", call)
		}
	}
	if run := calls()[len(calls())-1]; !strings.HasPrefix(run, "run --rm --name ras-job.api.worker.") {
		t.Fatalf("the job ran as %q, want a container named after its run", run)
	}
}

func TestTheSameRunOfAJobFoundAfterARestartIsWaitedForAndNotStartedAgain(t *testing.T) {
	calls := fakeDocker(t, true)
	if err := (Docker{}).Finish(context.Background(), "r-0001/staging/0", "api", "migrate", jobImage, hosts.Container{}); err != nil {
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
	if err := (Docker{}).Finish(context.Background(), "r-0001/staging/0", "api", "migrate", jobImage, hosts.Container{Command: []string{"api", "migrate"}}); err != nil {
		t.Fatal(err)
	}
	if run := calls()[len(calls())-1]; !strings.HasSuffix(run, jobImage+" api migrate") {
		t.Fatalf("the job ran as %q, want its image started with its command", run)
	}
}

func TestThePublicServiceAnswersOnTheMachinesPort80Too(t *testing.T) {
	calls := fakeDocker(t, false)
	how := hosts.Container{Publish: []string{"20006:8080"}, Public: true}
	if err := (Docker{Secrets: t.TempDir()}).Replace(context.Background(), "frontend", jobImage, "", how); err != nil {
		t.Fatal(err)
	}
	run := calls()[len(calls())-1]
	if !strings.Contains(run, "--publish 20006:8080 --publish 80:8080 ") {
		t.Fatalf("docker ran %q, want the platform's port and port 80 both leading to the container's", run)
	}
	how.Public = false
	if err := (Docker{Secrets: t.TempDir()}).Replace(context.Background(), "frontend", jobImage, "", how); err != nil {
		t.Fatal(err)
	}
	if run := calls()[len(calls())-1]; strings.Contains(run, "--publish 80:") {
		t.Fatalf("docker ran %q, want only the platform's port for a service that isn't public", run)
	}
}
