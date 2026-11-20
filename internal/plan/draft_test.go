package plan

import (
	"strings"
	"testing"
	"testing/fstest"

	"github.com/Jenish-1235/ras/internal/manifest"
)

func TestADraftKeepsApartWhatWasGuessedAndWhatMustBeAnswered(t *testing.T) {
	drafts, _ := Drafts(fstest.MapFS{
		"go.mod":             {Data: []byte("module example.com/api\n\ngo 1.26\n")},
		"main_test.go":       {Data: []byte("package main\n")},
		"Dockerfile":         {Data: []byte("FROM scratch\nEXPOSE 8080\n")},
		"Dockerfile.migrate": {Data: []byte("FROM scratch\n")},
		"Dockerfile.seed":    {Data: []byte("FROM scratch\n")},
	}, "api")
	if len(drafts) != 1 || drafts[0].File() != "ras.yaml" {
		t.Fatalf("drafts = %+v, want one, at the root", drafts)
	}
	d := drafts[0]
	m := d.Manifest
	if m.Service != "api" || m.Build.Dockerfile != "Dockerfile" || m.Listens.Port != 8080 {
		t.Fatalf("drafted %+v", m)
	}
	if m.Checks["test"].Image == "" || len(m.Checks["lint"].Run) == 0 {
		t.Fatalf("its checks are %+v, want Go's lint and test", m.Checks)
	}
	if m.Jobs["migrate"].When != manifest.Before || m.Jobs["seed"].When != "" {
		t.Fatalf("its jobs are %+v, want the migration before traffic and the other left to be answered", m.Jobs)
	}
	guessed, asks := strings.Join(d.Guessed, "\n"), strings.Join(d.Asked(), "\n")
	for _, want := range []string{"checks.test:", "build:", "listens.port: Dockerfile exposes 8080", "jobs.migrate:"} {
		if !strings.Contains(guessed, want) {
			t.Errorf("guessed:\n%s\nwant it to say why of %s", guessed, want)
		}
	}
	if !strings.Contains(asks, "jobs.seed.when") || strings.Contains(asks, "migrate") {
		t.Errorf("asks:\n%s\nwant only what RAS couldn't tell", asks)
	}
}

func TestADraftAsksForWhatNoFileShows(t *testing.T) {
	all, _ := Drafts(fstest.MapFS{"Dockerfile": {Data: []byte("FROM scratch\n")}}, "worker")
	d := all[0]
	if asks := strings.Join(d.Asked(), "\n"); !strings.Contains(asks, "listens.port: Dockerfile exposes no port") {
		t.Fatalf("asks:\n%s\nwant the port asked for", asks)
	}
	if _, err := d.Manifest.Write(); err != nil {
		t.Fatalf("a draft with a question open can't be written: %v", err)
	}
}

func TestAServiceThatHasAManifestGetsNoDraft(t *testing.T) {
	drafts, _ := Drafts(fstest.MapFS{
		"src/cart/Dockerfile": {Data: []byte("FROM scratch\nEXPOSE 7070\n")},
		"src/cart/ras.yaml":   {Data: []byte("service: cart\n")},
		"src/mail/Dockerfile": {Data: []byte("FROM scratch\nEXPOSE 8080\n")},
	}, "shop")
	if len(drafts) != 1 || drafts[0].Manifest.Service != "mail" || drafts[0].File() != "src/mail/ras.yaml" {
		t.Fatalf("drafts = %+v, want one for mail, named after its folder", drafts)
	}
}

func TestARepositoryWhoseDockerfilesAreKeptApartFromItsCodeIsOneService(t *testing.T) {
	repo := fstest.MapFS{
		"go.mod":                             {Data: []byte("module example.com/reader\n\ngo 1.26\n")},
		"packaging/debian/Dockerfile":        {Data: []byte("FROM debian\n")},
		"packaging/docker/alpine/Dockerfile": {Data: []byte("FROM alpine\nEXPOSE 8080\n")},
		"packaging/rpm/Dockerfile":           {Data: []byte("FROM fedora\n")},
	}
	drafts, _ := Drafts(repo, "reader")
	if len(drafts) != 1 || drafts[0].File() != "ras.yaml" {
		t.Fatalf("drafts = %+v, want the repository as one service", drafts)
	}
	m := drafts[0].Manifest
	if m.Service != "reader" || m.Build.Dockerfile != "packaging/docker/alpine/Dockerfile" || m.Build.Context != "" || m.Listens.Port != 8080 {
		t.Fatalf("drafted %+v, want the Dockerfile that exposes a port, building from the root", m)
	}
	if m.Checks["test"].Image == "" {
		t.Errorf("its checks are %+v, want those of the code at the root", m.Checks)
	}
	asks := strings.Join(drafts[0].Asked(), "\n")
	if !strings.Contains(asks, "packaging/debian/Dockerfile, packaging/rpm/Dockerfile build this repository too") || strings.Contains(asks, "found no Dockerfile") {
		t.Errorf("asks:\n%s\nwant the other Dockerfiles named, to choose between", asks)
	}

	// A folder with code of its own is a service, so nothing is merged.
	repo["packaging/rpm/package.json"] = &fstest.MapFile{Data: []byte(`{"scripts":{"test":"node test.js"}}`)}
	if drafts, _ := Drafts(repo, "reader"); len(drafts) != 3 {
		t.Fatalf("drafted %d services, want each folder as its own once one of them holds code", len(drafts))
	}
}
