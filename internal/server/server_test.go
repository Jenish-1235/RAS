package server_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Jenish-1235/ras/drivers/simulator"
	"github.com/Jenish-1235/ras/internal/engine"
	"github.com/Jenish-1235/ras/internal/ledger"
	"github.com/Jenish-1235/ras/internal/policy"
	"github.com/Jenish-1235/ras/internal/server"
	"github.com/Jenish-1235/ras/pkg/driver"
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
	return newServerWith(t, nil)
}

func newServerWith(t *testing.T, builds server.Builds) *server.Server {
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
	return server.New(e, builds, tokens, now, slog.New(slog.NewTextHandler(io.Discard, nil)))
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

func TestNothingIsServedButTheAPI(t *testing.T) {
	// The page people watch RAS on is its own package, mounted by the wiring.
	for _, path := range []string{"/", "/app.js"} {
		if code, _ := do(newAPI(t), http.MethodGet, path, "", ""); code != http.StatusNotFound {
			t.Fatalf("GET %s: %d, want nothing served but the API", path, code)
		}
	}
}

func TestRASSaysWhichGitLabItTrustsToWhoeverItKnows(t *testing.T) {
	srv := newServer(t)
	if code, body := do(srv.Routes(), http.MethodGet, "/api/forge", "person-token", ""); code != http.StatusNotFound || !strings.Contains(body, "no GitLab in its settings") {
		t.Fatalf("with no GitLab: %d %s, want a plain no", code, body)
	}
	srv.Forge = "https://gitlab.example.com"
	if code, _ := do(srv.Routes(), http.MethodGet, "/api/forge", "", ""); code != http.StatusUnauthorized {
		t.Fatalf("without a token: %d, want it kept from strangers", code)
	}
	for _, token := range []string{"person-token", "ci-token", "agent-token"} {
		if code, body := do(srv.Routes(), http.MethodGet, "/api/forge", token, ""); code != http.StatusOK || !strings.Contains(body, `"url":"https://gitlab.example.com"`) {
			t.Fatalf("%s: %d %s, want the GitLab's address", token, code, body)
		}
	}
}

func TestChecksAreToldToWhoeverRASKnows(t *testing.T) {
	srv := newServer(t)
	if code, _ := do(srv.Routes(), http.MethodGet, "/api/checks", "person-token", ""); code != http.StatusNotFound {
		t.Fatalf("with nothing to check: %d, want not found", code)
	}
	var asked policy.Actor
	srv.Checks = func(_ context.Context, actor policy.Actor) ([]server.Check, error) {
		asked = actor
		return []server.Check{{Name: "Machines", State: "not yet", Said: "No machine calls in on staging.", Fix: "ras host add -target staging"}}, nil
	}
	if code, _ := do(srv.Routes(), http.MethodGet, "/api/checks", "", ""); code != http.StatusUnauthorized {
		t.Fatalf("without a token: %d, want it kept from strangers", code)
	}
	code, body := do(srv.Routes(), http.MethodGet, "/api/checks", "agent-token", "")
	if code != http.StatusOK || !strings.Contains(body, `"state":"not yet"`) || !strings.Contains(body, `"fix":"ras host add -target staging"`) || asked.ID != "bot" {
		t.Fatalf("%d %s asked as %q, want the checks, looked at as the caller", code, body, asked.ID)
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

func TestACopyOfTheLedgerIsEnoughToStartRASAgain(t *testing.T) {
	api := newAPI(t)
	if code, body := do(api, http.MethodPost, "/api/versions", "ci-token", `{"service":"links","tag":"1.0.0","ref":"sim:err=0.2,p95=80"}`); code != http.StatusOK {
		t.Fatalf("push: %d %s", code, body)
	}
	if code, body := do(api, http.MethodPost, "/api/releases/r-0001/approve", "person-token", ""); code != http.StatusOK {
		t.Fatalf("approve: %d %s", code, body)
	}

	// One actor's part of the record can be asked for by itself.
	if code, body := do(api, http.MethodGet, "/api/events?actor=you", "person-token", ""); code != http.StatusOK || !strings.Contains(body, "gate.approved") || strings.Contains(body, "version.pushed") {
		t.Fatalf("the events of one actor: %d %s; want the approval and not the pipeline's push", code, body)
	}

	// Only a person takes the whole history.
	if code, _ := do(api, http.MethodGet, "/api/ledger", "agent-token", ""); code != http.StatusForbidden {
		t.Fatalf("an agent got %d for the whole ledger, want it refused", code)
	}
	code, copied := do(api, http.MethodGet, "/api/ledger", "person-token", "")
	if code != http.StatusOK {
		t.Fatalf("GET /api/ledger: %d", code)
	}
	var events []ledger.Event
	for _, line := range strings.Split(strings.TrimSpace(copied), "\n") {
		var event ledger.Event
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatalf("a line of the copy can't be read: %v", err)
		}
		events = append(events, event)
	}
	if err := ledger.Verify(events); err != nil || len(events) < 3 {
		t.Fatalf("the copy holds %d events and checks out as %v, want a chain that follows", len(events), err)
	}

	// A second RAS started on the copy knows what the first one knew: the
	// release, where it stands and who approved it.
	sim := simulator.New(100)
	restored, err := engine.New(engine.Config{
		Services: []engine.Service{{Name: "links", ReleaseOn: "push", Path: []engine.StageSpec{
			{Name: "production", Target: "prod", Steps: []engine.Step{{Weight: 100, HoldSeconds: 10}}, Approval: true},
		}}},
		Actors: []policy.Actor{{ID: "you", Name: "You", Kind: policy.Person}, {ID: "ci", Name: "ci", Kind: policy.CI}}, Ledger: ledger.Memory(events...),
		Drivers: map[string]driver.Driver{"prod": sim}, Meters: map[string]driver.Meter{"prod": sim},
	})
	if err != nil {
		t.Fatal(err)
	}
	view, err := restored.Snapshot(policy.Actor{ID: "you", Kind: policy.Person}, time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC), nil)
	if err != nil || len(view.Releases) != 1 || view.Releases[0].ID != "r-0001" || view.Releases[0].Stages[0].ApprovedBy != "you" {
		t.Fatalf("the second RAS knows %+v, %v; want the release and its approval", view.Releases, err)
	}
	// And the tamper check holds for a copy: one changed word breaks the chain.
	events[1].Summary += " (edited)"
	if ledger.Verify(events) == nil {
		t.Fatal("a copy with a changed event checked out")
	}
}

func TestAGrantIsPermanentOnlyWhenItSaysSo(t *testing.T) {
	api := newAPI(t)
	if code, body := do(api, http.MethodPost, "/api/grants", "person-token", `{"agent":"bot","services":["links"],"actions":["release.pause"]}`); code != http.StatusBadRequest || !strings.Contains(body, "or says it is permanent") {
		t.Fatalf("a grant with no length: %d %s; want it refused, not made permanent by accident", code, body)
	}
	code, body := do(api, http.MethodPost, "/api/grants", "person-token", `{"agent":"bot","services":["links"],"actions":["release.pause"],"permanent":true}`)
	if code != http.StatusOK || strings.Contains(body, `"expires"`) {
		t.Fatalf("a permanent grant: %d %s; want it made, with no end", code, body)
	}
	if _, state := do(api, http.MethodGet, "/api/state", "person-token", ""); !strings.Contains(state, `"actions":["release.pause"]`) {
		t.Fatalf("the grant isn't among the agent's live ones: %s", state[:min(len(state), 300)])
	}
	if code, events := do(api, http.MethodGet, "/api/events?limit=1", "person-token", ""); code != http.StatusOK || !strings.Contains(events, "until someone takes it back") {
		t.Fatalf("the ledger says %s, want that it lasts until taken back", events)
	}
}

func TestAReviewMustSayGoOrNoGo(t *testing.T) {
	api := newAPI(t)
	if code, body := do(api, http.MethodPost, "/api/releases/r-0001/review", "person-token", `{"note": "looked fine"}`); code != http.StatusBadRequest || !strings.Contains(body, "go (true) or no-go (false)") {
		t.Fatalf("a review that said neither got %d %s, want it refused, not taken as an objection", code, body)
	}
}

// store is a build store that fails as it is told to.
type store struct{ err error }

func (s store) Put(io.Reader, int64) (string, int64, error) { return "", 0, s.err }

type tooLarge struct{}

func (tooLarge) Error() string  { return "the build is larger than 1 MB" }
func (tooLarge) TooLarge() bool { return true }

func TestABuildTooLargeIsTheSendersToFixAndAFullDiskIsRASsOwn(t *testing.T) {
	for err, want := range map[error]int{tooLarge{}: http.StatusBadRequest, errors.New("write /var/lib/ras/builds/incoming-1: no space left on device"): http.StatusInternalServerError} {
		code, body := do(newServerWith(t, store{err: err}).Routes(), http.MethodPost, "/api/artifacts?service=links", "ci-token", "build")
		if code != want || strings.Contains(body, "/var/lib") {
			t.Errorf("a store that said %q was answered %d %s, want %d and nothing of RAS's own", err, code, body, want)
		}
	}
}
