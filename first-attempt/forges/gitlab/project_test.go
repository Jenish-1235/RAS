package gitlab

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestARemoteSaysWhichGitLabAndWhichProject(t *testing.T) {
	for address, want := range map[string][2]string{
		"https://gitlab.example.com/platform/links.git":              {"https://gitlab.example.com", "platform/links"},
		"https://oauth2:secret@gitlab.example.com:8443/a/b/c":        {"https://gitlab.example.com:8443", "a/b/c"},
		"http://gitlab.internal/platform/links.git\n":                {"http://gitlab.internal", "platform/links"},
		"git@gitlab.example.com:platform/links.git":                  {"https://gitlab.example.com", "platform/links"},
		"ssh://git@gitlab.example.com:2222/platform/tools/links.git": {"https://gitlab.example.com", "platform/tools/links"},
		"/srv/git/links.git":                                         {},
		"https://gitlab.example.com/":                                {},
		"file:///srv/git/links.git":                                  {},
	} {
		forge, project, ok := Remote(address)
		if forge != want[0] || project != want[1] || ok != (want[0] != "") {
			t.Errorf("%q: got %q, %q, %v; want %q, %q", address, forge, project, ok, want[0], want[1])
		}
	}
}

func TestAProjectIsFoundByItsPathAndPointedAtRASByItsID(t *testing.T) {
	var asked []string
	var settings map[string]any
	forge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.Method+" "+r.URL.EscapedPath())
		switch {
		case r.Header.Get("PRIVATE-TOKEN") != "a-person's-token":
			w.WriteHeader(http.StatusUnauthorized)
		case r.Method == http.MethodGet:
			io.WriteString(w, `{"id": 5, "path_with_namespace": "lab/shop", "description": "ignored"}`)
		default:
			if err := json.NewDecoder(r.Body).Decode(&settings); err != nil {
				t.Error(err)
			}
			io.WriteString(w, `{}`)
		}
	}))
	defer forge.Close()
	ctx, projects := context.Background(), Projects{URL: forge.URL + "/", Token: "a-person's-token"}

	project, err := projects.Find(ctx, "lab/shop")
	if err != nil || project != (Project{ID: "5", Path: "lab/shop"}) {
		t.Fatalf("found %+v, %v", project, err)
	}
	if err := projects.UsePipeline(ctx, project.ID, "https://ras.example.com/forge/gitlab/pipeline.yml"); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(asked, ", "); got != "GET /api/v4/projects/lab%2Fshop, PUT /api/v4/projects/5" {
		t.Fatalf("asked %s", got)
	}
	components, _ := settings["ci_id_token_sub_claim_components"].([]any)
	if settings["ci_config_path"] != "https://ras.example.com/forge/gitlab/pipeline.yml" || len(components) == 0 || components[0] != "project_id" {
		t.Fatalf("the project was set to %v, want RAS's pipeline and the project's ID leading its tokens' subject", settings)
	}

	projects.Token = "someone-else's"
	if _, err := projects.Find(ctx, "lab/shop"); err == nil || !strings.Contains(err.Error(), "api scope") {
		t.Fatalf("a refused token: %v, want to be told what the token needs", err)
	}
}
