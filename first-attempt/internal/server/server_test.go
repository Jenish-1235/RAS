package server_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Jenish-1235/ras/first-attempt/drivers/simulator"
	"github.com/Jenish-1235/ras/first-attempt/internal/engine"
	"github.com/Jenish-1235/ras/first-attempt/internal/ledger"
	"github.com/Jenish-1235/ras/first-attempt/internal/policy"
	"github.com/Jenish-1235/ras/first-attempt/internal/server"
	"github.com/Jenish-1235/ras/first-attempt/pkg/driver"
)

func hash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func newAPI(t *testing.T) http.Handler {
	t.Helper()
	return newServer(t).Routes()
}

func newServer(t *testing.T) *server.Server {
	t.Helper()
	sim := simulator.New(100)
	actors := []policy.Actor{{ID: "you", Name: "You", Kind: policy.Person}, {ID: "ci", Name: "ci", Kind: policy.CI}, {ID: "bot", Name: "bot", Kind: policy.Agent}}
	e, err := engine.New(engine.Config{
		Services: []engine.Service{{Name: "links", ReleaseOn: "push", Path: []engine.StageSpec{
			{Name: "production", Target: "prod", Steps: []engine.Step{{Weight: 100, HoldSeconds: 10}}, Approval: true},
		}}},
		Actors: actors, Ledger: ledger.Memory(),
		Drivers: map[string]driver.Driver{"prod": sim}, Meters: map[string]driver.Meter{"prod": sim},
	})
	if err != nil {
		t.Fatal(err)
	}
	tokens := map[string]policy.Actor{hash("person-token"): actors[0], hash("ci-token"): actors[1], hash("agent-token"): actors[2]}
	now := func() time.Time { return time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC) }
	return server.New(e, nil, tokens, now, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func do(api http.Handler, method, path, token, body string) (int, string) {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	api.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

func TestTheAPIAnswersEachCallerByWhoTheyAre(t *testing.T) {
	api := newAPI(t)
	push := `{"service":"links","tag":"1.0.0"}`
	cases := []struct {
		name               string
		method, path, auth string
		body               string
		status             int
		contains           string
	}{
		{"no token", "GET", "/api/state", "", "", 401, "unauthorized"},
		{"a wrong token", "GET", "/api/state", "nope", "", 401, "unauthorized"},
		{"an agent can't push versions", "POST", "/api/versions", "agent-token", push, 403, "denied"},
		{"the pipeline pushes and the release starts", "POST", "/api/versions", "ci-token", push, 200, `"id":"r-0001"`},
		{"the same tag can't be pushed twice", "POST", "/api/versions", "ci-token", push, 400, "already pushed"},
		{"the pipeline can't approve", "POST", "/api/releases/r-0001/approve", "ci-token", "", 403, "denied"},
		{"an agent can't approve", "POST", "/api/releases/r-0001/approve", "agent-token", "", 403, "Only a person can approve"},
		{"a person approves", "POST", "/api/releases/r-0001/approve", "person-token", "", 200, `"ok":true`},
		{"an unknown release", "POST", "/api/releases/r-9999/pause", "person-token", "", 404, "not_found"},
		{"an unknown field is refused", "POST", "/api/versions", "ci-token", `{"service":"links","tag":"2","admin":true}`, 400, "invalid"},
		{"an oversized body is refused", "POST", "/api/versions", "ci-token", `{"tag":"` + strings.Repeat("x", 70_000) + `"}`, 400, "invalid"},
		{"a bad time is refused", "GET", "/api/state?at=yesterday", "person-token", "", 400, "invalid"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			status, body := do(api, c.method, c.path, c.auth, c.body)
			if status != c.status || !strings.Contains(body, c.contains) {
				t.Fatalf("got %d %s; want %d containing %q", status, body, c.status, c.contains)
			}
		})
	}
}

func TestStateShowsEachViewerOnlyTheirOwnButtons(t *testing.T) {
	api := newAPI(t)
	do(api, "POST", "/api/versions", "ci-token", `{"service":"links","tag":"1.0.0"}`)

	actions := func(token string) []string {
		_, body := do(api, "GET", "/api/state", token, "")
		var view struct{ Releases []struct{ Actions []string } }
		if err := json.Unmarshal([]byte(body), &view); err != nil || len(view.Releases) != 1 {
			t.Fatalf("unreadable state: %v", err)
		}
		return view.Releases[0].Actions
	}
	if got := strings.Join(actions("person-token"), " "); got != "release.approve release.pause release.rollback" {
		t.Fatalf("a person sees %q", got)
	}
	if got := actions("agent-token"); len(got) != 0 {
		t.Fatalf("an agent without a grant sees %v, want nothing", got)
	}
}

func TestTheAddressItselfSaysWhatAnswersThereAndNothingElseIsServed(t *testing.T) {
	if code, body := do(newAPI(t), http.MethodGet, "/", "", ""); code != http.StatusOK || !strings.Contains(body, "RAS is running") {
		t.Fatalf("GET /: %d %q, want a line that says what this is", code, body)
	}
	if code, _ := do(newAPI(t), http.MethodGet, "/app.js", "", ""); code != http.StatusNotFound {
		t.Fatalf("GET /app.js: %d, want nothing served but the API", code)
	}
}

func TestAPipelineIsWhoTheForgeSaysItIs(t *testing.T) {
	srv := newServer(t)
	srv.Pipelines = func(_ context.Context, token string) (policy.Actor, string, bool) {
		switch token {
		case "links-on-main":
			return policy.Actor{ID: "gitlab:platform/links", Name: "platform/links pipeline", Kind: policy.CI, Services: []string{"links"}}, "", true
		case "links-on-a-branch":
			return policy.Actor{}, "RAS takes builds only from a protected branch or tag.", false
		}
		return policy.Actor{}, "", false
	}
	api := srv.Routes()

	if code, body := do(api, http.MethodPost, "/api/versions", "links-on-main", `{"service":"links","tag":"1.0.0","ref":"v1"}`); code != http.StatusOK {
		t.Fatalf("its own service: %d %s", code, body)
	}
	if code, body := do(api, http.MethodPost, "/api/versions", "links-on-main", `{"service":"payments","tag":"1.0.0","ref":"v1"}`); code == http.StatusOK {
		t.Fatalf("another service: %d %s, want it refused", code, body)
	}
	code, body := do(api, http.MethodPost, "/api/versions", "links-on-a-branch", `{"service":"links","tag":"1.0.1","ref":"v2"}`)
	if code != http.StatusUnauthorized || !strings.Contains(body, "protected branch") {
		t.Fatalf("an unprotected branch: %d %s, want 401 with the reason", code, body)
	}
	code, body = do(api, http.MethodPost, "/api/versions", "made-up", `{"service":"links","tag":"1.0.2","ref":"v3"}`)
	if code != http.StatusUnauthorized || !strings.Contains(body, "Send a valid token") {
		t.Fatalf("a made-up token: %d %s, want 401 and nothing more", code, body)
	}
	if code, _ := do(api, http.MethodGet, "/api/state", "person-token", ""); code != http.StatusOK {
		t.Fatalf("an actor's own token still works: %d", code)
	}
}

func TestAPersonAttachesAServiceAndItIsThereAtOnce(t *testing.T) {
	api := newAPI(t)
	cart := `{"services": [{"name": "cart", "origin": {"id": "5", "path": "lab/shop"},
		"path": [{"name": "production", "target": "prod", "steps": [{"weight": 100, "holdSeconds": 10}]}]}]}`

	if code, body := do(api, http.MethodPost, "/api/attachments", "ci-token", cart); code != http.StatusForbidden {
		t.Fatalf("a pipeline attaching: %d %s, want 403", code, body)
	}
	code, body := do(api, http.MethodPost, "/api/attachments", "person-token", cart)
	if code != http.StatusOK || !strings.Contains(body, `"releaseOn":"push"`) {
		t.Fatalf("a person attaching: %d %s, want the service back with its gaps filled", code, body)
	}
	if code, body := do(api, http.MethodPost, "/api/versions", "ci-token", `{"service":"cart","tag":"1.0.0","ref":"v1"}`); code != http.StatusOK {
		t.Fatalf("a build of the attached service: %d %s", code, body)
	}
	if code, body := do(api, http.MethodPost, "/api/attachments", "person-token", `{"services": [{"name": "links"}]}`); code != http.StatusBadRequest || !strings.Contains(body, "settings file") {
		t.Fatalf("attaching over a service in the settings: %d %s, want 400 with the reason", code, body)
	}
}

func TestAMachineJoinsWithTheCodeAPersonMadeAndWithNothingElse(t *testing.T) {
	srv := newServer(t)
	srv.Codes = func() (string, string, error) { return "the-code", hash("the-code"), nil }
	api := srv.Routes()

	if code, body := do(api, http.MethodPost, "/api/hosts", "ci-token", `{"target":"prod"}`); code != http.StatusForbidden {
		t.Fatalf("a pipeline adding a machine: %d %s, want 403", code, body)
	}
	// The simulator isn't made of machines, so there is nothing to join.
	code, body := do(api, http.MethodPost, "/api/hosts", "person-token", `{"target":"prod"}`)
	if code != http.StatusBadRequest || !strings.Contains(body, "isn't a target made of machines") {
		t.Fatalf("adding a machine to a target that has none: %d %s", code, body)
	}
	// A machine has no token of RAS's: only a code it can't guess.
	code, body = do(api, http.MethodPost, "/agent/join", "", `{"code":"a-guess","tokenSha256":"`+hash("its-token")+`"}`)
	if code != http.StatusBadRequest || !strings.Contains(body, "isn't good") {
		t.Fatalf("joining with a guessed code: %d %s, want it refused", code, body)
	}
}
