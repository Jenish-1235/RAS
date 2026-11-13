package mcp_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Jenish-1235/ras/drivers/simulator"
	"github.com/Jenish-1235/ras/internal/engine"
	"github.com/Jenish-1235/ras/internal/ledger"
	"github.com/Jenish-1235/ras/internal/mcp"
	"github.com/Jenish-1235/ras/internal/policy"
	"github.com/Jenish-1235/ras/pkg/driver"
)

var (
	now   = time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC)
	you   = policy.Actor{ID: "you", Name: "You", Kind: policy.Person}
	ci    = policy.Actor{ID: "ci", Name: "ci", Kind: policy.CI}
	agent = policy.Actor{ID: "bot", Name: "bot", Kind: policy.Agent}
)

// call sends one tools/call as the agent and returns the text and isError.
func call(t *testing.T, h http.Handler, tool string, args map[string]string) (string, bool) {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": tool, "arguments": args}})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(string(body))))
	var out struct {
		Result struct {
			Content []struct{ Text string }
			IsError bool
		}
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || len(out.Result.Content) != 1 {
		t.Fatalf("unreadable answer %s: %v", rec.Body, err)
	}
	return out.Result.Content[0].Text, out.Result.IsError
}

func TestAnAgentIsRefusedWithAReasonItCanActOnThenAllowedOnceGranted(t *testing.T) {
	sim := simulator.New(100)
	e, err := engine.New(engine.Config{
		Services: []engine.Service{{Name: "notes", ReleaseOn: "manual", Path: []engine.StageSpec{
			{Name: "production", Target: "prod", Steps: []engine.Step{{Weight: 100, HoldSeconds: 10}}},
		}}},
		Actors: []policy.Actor{you, ci, agent}, Ledger: ledger.Memory(),
		Drivers: map[string]driver.Driver{"prod": sim}, Meters: map[string]driver.Meter{"prod": sim},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.PushVersion(context.Background(), ci, engine.Version{Service: "notes", Tag: "1.0.0"}, now); err != nil {
		t.Fatal(err)
	}
	h := mcp.New(e, func(*http.Request) (policy.Actor, bool) { return agent, true }, func() time.Time { return now })
	start := map[string]string{"service": "notes", "version": "1.0.0", "reason": "asked by the apps team"}

	text, refused := call(t, h, "ras_release_start", start)
	if !refused || !strings.Contains(text, "No live grant") {
		t.Fatalf("without a grant: %q (isError %v), want a refusal that names the missing grant", text, refused)
	}

	grant := policy.Grant{Agent: agent.ID, Services: []string{"notes"}, Actions: []policy.Action{policy.ReleaseStart}, Expires: now.Add(time.Hour)}
	if _, err := e.Grant(you, grant, now); err != nil {
		t.Fatal(err)
	}
	if text, refused := call(t, h, "ras_release_start", start); refused || !strings.Contains(text, "Started r-0001") {
		t.Fatalf("with a grant: %q (isError %v), want the release started", text, refused)
	}
	if text, _ := call(t, h, "ras_status", nil); !strings.Contains(text, "notes 1.0.0 is rolling out") {
		t.Fatalf("status = %q, want the release in it", text)
	}
}

func TestAnArgumentNoToolTakesIsRefused(t *testing.T) {
	e, err := engine.New(engine.Config{Actors: []policy.Actor{you, agent}, Ledger: ledger.Memory()})
	if err != nil {
		t.Fatal(err)
	}
	h := mcp.New(e, func(*http.Request) (policy.Actor, bool) { return agent, true }, func() time.Time { return now })
	if text, refused := call(t, h, "ras_status", map[string]string{"versoin": "2.0.0"}); !refused || !strings.Contains(text, "versoin") {
		t.Fatalf("got %q (isError %v), want a misspelled argument refused, not passed over", text, refused)
	}
}

func TestWithoutATokenNothingIsAnswered(t *testing.T) {
	h := mcp.New(nil, func(*http.Request) (policy.Actor, bool) { return policy.Actor{}, false }, time.Now)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"id":1,"method":"tools/list"}`)))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
}
