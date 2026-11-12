package main

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Jenish-1235/ras/chats/slack"
	"github.com/Jenish-1235/ras/drivers/simulator"
	"github.com/Jenish-1235/ras/internal/engine"
	"github.com/Jenish-1235/ras/internal/ledger"
	"github.com/Jenish-1235/ras/internal/policy"
	"github.com/Jenish-1235/ras/pkg/driver"
)

func TestTheChatIsToldTheNewsInOrderAndAgainAfterAFailure(t *testing.T) {
	production := simulator.New(100)
	pipeline := policy.Actor{ID: "ci", Name: "pipeline", Kind: policy.CI}
	e, err := engine.New(engine.Config{
		Services: []engine.Service{{Name: "links", ReleaseOn: "push", Path: []engine.StageSpec{
			{Name: "production", Target: "production", Steps: []engine.Step{{Weight: 100, HoldSeconds: 20}}, Approval: true},
		}}},
		Actors: []policy.Actor{pipeline}, Ledger: ledger.Memory(),
		Drivers: map[string]driver.Driver{"production": production},
		Meters:  map[string]driver.Meter{"production": production},
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, now := context.Background(), time.Date(2026, 11, 12, 9, 0, 0, 0, time.UTC)
	r, err := e.PushVersion(ctx, pipeline, engine.Version{Service: "links", Tag: "1.0.0", Ref: "sim:err=0.2,p95=80"}, now)
	if err != nil {
		t.Fatal(err)
	}
	e.Tick(ctx, now)

	var posted []string
	down := true
	chat := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if down {
			http.Error(w, "try later", http.StatusServiceUnavailable)
			return
		}
		var message map[string]string
		raw, _ := io.ReadAll(req.Body)
		_ = json.Unmarshal(raw, &message)
		posted = append(posted, message["text"])
	}))
	defer chat.Close()
	webhook, logger := slack.Webhook{URL: chat.URL}, slog.New(slog.NewTextHandler(io.Discard, nil))

	// A chat that is down is told nothing, and nothing is given up on.
	if told := announce(ctx, e, webhook, "https://ras.example.com", 0, now, logger); told != 0 || len(posted) != 0 {
		t.Fatalf("told up to %d and posted %q while the chat was down", told, posted)
	}
	down = false
	told := announce(ctx, e, webhook, "https://ras.example.com", 0, now, logger)
	if len(posted) != 2 || !strings.Contains(posted[0], "1.0.0 started") || posted[1] != "links 1.0.0 is ready for production and waits for a person to approve.  <https://ras.example.com|"+r.ID+">" {
		t.Fatalf("posted %q, want the start and then the wait for approval, with where to read more", posted)
	}
	// Told once: asking again posts nothing.
	if again := announce(ctx, e, webhook, "https://ras.example.com", told, now, logger); again != told || len(posted) != 2 {
		t.Fatalf("posted %q on a second pass", posted)
	}
	// News that is hours old is passed over, not sent late.
	if late := announce(ctx, e, webhook, "", 0, now.Add(2*time.Hour), logger); late != told || len(posted) != 2 {
		t.Fatalf("posted %q for news that was two hours old", posted)
	}
	// A message the chat refuses for good is passed over: the news after
	// it is still told.
	refusing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		http.Error(w, "invalid_payload", http.StatusBadRequest)
	}))
	defer refusing.Close()
	if past := announce(ctx, e, slack.Webhook{URL: refusing.URL}, "", 0, now, logger); past != told {
		t.Fatalf("told up to %d, want past every message the chat refused, to %d", past, told)
	}
}
