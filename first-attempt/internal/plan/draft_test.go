package plan

import (
	"strings"
	"testing"
	"testing/fstest"

	"github.com/Jenish-1235/ras/first-attempt/internal/manifest"
)

func TestADraftKeepsApartWhatWasGuessedAndWhatMustBeAnswered(t *testing.T) {
	drafts := Drafts(fstest.MapFS{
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
	guessed, asks := strings.Join(d.Guessed, "\n"), strings.Join(d.Asks, "\n")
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
	d := Drafts(fstest.MapFS{"Dockerfile": {Data: []byte("FROM scratch\n")}}, "worker")[0]
	if asks := strings.Join(d.Asks, "\n"); !strings.Contains(asks, "listens.port: Dockerfile exposes no port") {
		t.Fatalf("asks:\n%s\nwant the port asked for", asks)
	}
	if _, err := d.Manifest.Write(); err != nil {
		t.Fatalf("a draft with a question open can't be written: %v", err)
	}
}

func TestAServiceThatHasAManifestGetsNoDraft(t *testing.T) {
	drafts := Drafts(fstest.MapFS{
		"src/cart/Dockerfile": {Data: []byte("FROM scratch\nEXPOSE 7070\n")},
		"src/cart/ras.yaml":   {Data: []byte("service: cart\n")},
		"src/mail/Dockerfile": {Data: []byte("FROM scratch\nEXPOSE 8080\n")},
	}, "shop")
	if len(drafts) != 1 || drafts[0].Manifest.Service != "mail" || drafts[0].File() != "src/mail/ras.yaml" {
		t.Fatalf("drafts = %+v, want one for mail, named after its folder", drafts)
	}
}
