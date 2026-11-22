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

func TestARemoteIsAProjectOnlyOnTheGitLabRASTrusts(t *testing.T) {
	for _, c := range []struct{ forge, address, want string }{
		{"https://gitlab.example.com", "https://gitlab.example.com/platform/links.git", "platform/links"},
		{"https://gitlab.example.com", "https://oauth2:secret@GitLab.Example.com:443/a/b/c\n", "a/b/c"},
		{"https://gitlab.example.com:8443", "https://gitlab.example.com:8443/a/b", "a/b"},
		{"http://gitlab.internal", "http://gitlab.internal/platform/links.git", "platform/links"},
		{"https://gitlab.example.com", "git@gitlab.example.com:platform/links.git", "platform/links"},
		{"https://gitlab.example.com:8443", "ssh://git@gitlab.example.com:2222/platform/tools/links.git", "platform/tools/links"},
		// Anywhere else, the person's token would go where RAS doesn't trust.
		{"https://gitlab.example.com", "https://github.com/platform/links.git", ""},
		{"https://gitlab.example.com", "git@github.com:platform/links.git", ""},
		{"https://gitlab.example.com", "https://gitlab.example.com.evil.test/platform/links", ""},
		{"https://gitlab.example.com", "https://gitlab.example.com:8443/platform/links", ""},
		{"https://gitlab.example.com", "http://gitlab.example.com/platform/links", ""},
		// And what is no project at all.
		{"https://gitlab.example.com", "/srv/git/links.git", ""},
		{"https://gitlab.example.com", "https://gitlab.example.com/", ""},
		{"https://gitlab.example.com", "file:///srv/git/links.git", ""},
		{"", "https://gitlab.example.com/platform/links.git", ""},
	} {
		project, ok := ProjectOn(c.forge, c.address)
		if project != c.want || ok != (c.want != "") {
			t.Errorf("%q on %q: got %q, %v; want %q", c.address, c.forge, project, ok, c.want)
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
	if err := projects.UsePipeline(ctx, project, "https://ras.example.com/forge/gitlab/pipeline.yml"); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(asked, ", "); got != "GET /api/v4/projects/lab%2Fshop, PUT /api/v4/projects/5" {
		t.Fatalf("asked %s", got)
	}
	components, _ := settings["ci_id_token_sub_claim_components"].([]any)
	if settings["ci_config_path"] != "https://ras.example.com/forge/gitlab/pipeline.yml" || len(components) == 0 || components[0] != "project_id" {
		t.Fatalf("the project was set to %v, want RAS's pipeline and the project's ID leading its tokens' subject", settings)
	}
	if _, touched := settings["builds_access_level"]; touched {
		t.Fatalf("the project was set to %v, want who sees its pipelines left as it was", settings)
	}

	projects.Token = "someone-else's"
	if _, err := projects.Find(ctx, "lab/shop"); err == nil || !strings.Contains(err.Error(), "api scope") {
		t.Fatalf("a refused token: %v, want to be told what the token needs", err)
	}
}

func TestAProjectWithItsPipelinesOffHasThemSwitchedOnForItsMembers(t *testing.T) {
	var settings map[string]any
	forge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			io.WriteString(w, `{"id": 5, "path_with_namespace": "lab/shop", "builds_access_level": "disabled"}`)
			return
		}
		if err := json.NewDecoder(r.Body).Decode(&settings); err != nil {
			t.Error(err)
		}
		io.WriteString(w, `{}`)
	}))
	defer forge.Close()
	ctx, projects := context.Background(), Projects{URL: forge.URL, Token: "a-person's-token"}
	project, err := projects.Find(ctx, "lab/shop")
	if err != nil || !project.PipelinesOff {
		t.Fatalf("found %+v, %v; want its pipelines known to be off", project, err)
	}
	if err := projects.UsePipeline(ctx, project, "https://ras.example.com/forge/gitlab/pipeline.yml"); err != nil {
		t.Fatal(err)
	}
	if settings["builds_access_level"] != "private" || settings["ci_config_path"] == nil {
		t.Fatalf("the project was set to %v, want RAS's pipeline, run for the project's members", settings)
	}
}

func TestAProposalIsABranchOfItsOwnAndAMergeRequestAndIsNeverMadeTwice(t *testing.T) {
	var asked []string
	var commit, request map[string]any
	forge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.Method+" "+r.URL.Path)
		switch {
		case r.Method == http.MethodGet && request == nil:
			io.WriteString(w, `[]`)
		case r.Method == http.MethodGet:
			io.WriteString(w, `[{"web_url": "https://gitlab.example.com/lab/shop/-/merge_requests/7"}]`)
		case strings.HasSuffix(r.URL.Path, "/repository/commits") && r.URL.Query().Get("fail") == "" && commit != nil:
			w.WriteHeader(http.StatusBadRequest)
			io.WriteString(w, `{"message": "A branch called 'ras/describe-services' already exists"}`)
		case strings.HasSuffix(r.URL.Path, "/repository/commits"):
			_ = json.NewDecoder(r.Body).Decode(&commit)
			io.WriteString(w, `{}`)
		default:
			_ = json.NewDecoder(r.Body).Decode(&request)
			io.WriteString(w, `{"web_url": "https://gitlab.example.com/lab/shop/-/merge_requests/7"}`)
		}
	}))
	defer forge.Close()
	ctx, projects := context.Background(), Projects{URL: forge.URL, Token: "a-person's-token"}
	project := Project{ID: "5", Path: "lab/shop", Branch: "main"}
	proposal := Proposal{Branch: "ras/describe-services", Title: "Describe each service", Description: "What RAS guessed.",
		Files: map[string]string{"src/mail/ras.yaml": "service: mail\n", "src/cart/ras.yaml": "service: cart\n"}}

	address, fresh, err := projects.Propose(ctx, project, proposal)
	if err != nil || !fresh || address != "https://gitlab.example.com/lab/shop/-/merge_requests/7" {
		t.Fatalf("proposed: %q, %v, %v", address, fresh, err)
	}
	files := commit["actions"].([]any)
	if commit["start_branch"] != "main" || len(files) != 2 || files[0].(map[string]any)["file_path"] != "src/cart/ras.yaml" || files[0].(map[string]any)["action"] != "create" {
		t.Fatalf("the commit is %v, want both files created, in order, on a branch off main", commit)
	}
	if request["source_branch"] != "ras/describe-services" || request["target_branch"] != "main" || request["description"] != "What RAS guessed." {
		t.Fatalf("the merge request is %v", request)
	}

	asked = nil
	address, fresh, err = projects.Propose(ctx, project, proposal)
	if err != nil || fresh || address == "" || len(asked) != 1 {
		t.Fatalf("proposed again: %q, %v, %v, after asking %v; want the open one and nothing written", address, fresh, err, asked)
	}

	// A branch left behind with no merge request is said, in GitLab's words.
	request = nil
	if _, _, err := projects.Propose(ctx, project, proposal); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("got %v, want GitLab's reason passed on", err)
	}
}

func TestAPersonsTokenIsNeverCarriedToWhereGitLabSendsIt(t *testing.T) {
	var carried string
	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		carried = r.Header.Get("PRIVATE-TOKEN")
		_, _ = io.WriteString(w, `{"id": 5, "path_with_namespace": "lab/shop"}`)
	}))
	defer elsewhere.Close()
	forge := httptest.NewServer(http.RedirectHandler(elsewhere.URL+"/api/v4/projects/lab%2Fshop", http.StatusFound))
	defer forge.Close()

	if _, err := (Projects{URL: forge.URL, Token: "a-person's-token"}).Find(context.Background(), "lab/shop"); err == nil {
		t.Fatal("a redirect was taken for GitLab's answer")
	}
	if carried != "" {
		t.Fatalf("the token reached the address GitLab redirected to: %q", carried)
	}
}
