// Package mcp is the surface agents use: the Model Context Protocol over
// HTTP, one JSON-RPC request per POST.
//
// It holds no rules and no credentials. Every tool calls the same engine as
// the HTTP API, as the agent's own identity, so policy and the ledger treat
// an agent exactly like anyone else. A refusal comes back as a sentence the
// agent can act on.
package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/Jenish-1235/ras/internal/engine"
	"github.com/Jenish-1235/ras/internal/policy"
)

const (
	maxBody         = 64 << 10
	protocolVersion = "2025-06-18"
)

// Handler serves MCP for one engine.
type Handler struct {
	engine *engine.Engine
	actor  func(*http.Request) (policy.Actor, bool)
	now    func() time.Time
}

// New returns the MCP handler. actor identifies the caller of a request.
func New(e *engine.Engine, actor func(*http.Request) (policy.Actor, bool), now func() time.Time) *Handler {
	return &Handler{engine: e, actor: actor, now: now}
}

type request struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	} `json:"params"`
}

type arguments struct {
	Service string `json:"service"`
	Version string `json:"version"`
	Release string `json:"release"`
	Reason  string `json:"reason"`
	Verdict string `json:"verdict"`
	Note    string `json:"note"`
}

type tool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
	run         func(h *Handler, ctx context.Context, actor policy.Actor, a arguments) (string, error)
}

func schema(required ...string) map[string]any {
	properties := map[string]any{}
	for _, name := range required {
		properties[name] = map[string]string{"type": "string"}
	}
	return map[string]any{"type": "object", "properties": properties, "required": required}
}

var tools = []tool{
	{
		Name:        "ras_status",
		Description: "What is running where, which releases are under way and why each one is where it is. Start here.",
		InputSchema: schema(),
		run:         (*Handler).status,
	},
	{
		Name:        "ras_rehearse",
		Description: "Play a release out ahead of time without touching anything: how long it takes if the version is healthy, and how far it gets if it is broken. Use before starting a release.",
		InputSchema: map[string]any{
			"type":       "object",
			"properties": map[string]any{"service": map[string]string{"type": "string"}, "version": map[string]string{"type": "string", "description": "A version tag. The newest when left out."}},
			"required":   []string{"service"},
		},
		run: func(h *Handler, ctx context.Context, _ policy.Actor, a arguments) (string, error) {
			r, err := h.engine.Rehearse(ctx, a.Service, a.Version, h.now())
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("%s %s\nIf it's healthy: %s\nIf it's broken: %s", r.Service, r.Version, r.Healthy.Answer, r.Broken.Answer), nil
		},
	},
	{
		Name:        "ras_release_start",
		Description: "Start releasing a pushed version along its service's path. Needs a grant for the service and a reason, which is recorded.",
		InputSchema: schema("service", "version", "reason"),
		run: func(h *Handler, _ context.Context, actor policy.Actor, a arguments) (string, error) {
			r, err := h.engine.StartRelease(actor, a.Service, a.Version, a.Reason, h.now())
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("Started %s: %s %s in %d stages. Call ras_status to follow it.", r.ID, r.Service, r.Version.Tag, len(r.Stages)), nil
		},
	},
	{
		Name:        "ras_release_brief",
		Description: "Everything needed to judge one release before it goes further: what is being released and why, where it is on its path, its live numbers, the service's health against its SLO, whether the path has been proven by a drill, how the service's last releases went, and a rehearsal of what happens next if the build is healthy and if it is broken. Read this before reviewing.",
		InputSchema: schema("release"),
		run:         (*Handler).brief,
	},
	{
		Name:        "ras_release_review",
		Description: "Record your verdict on a release, for the person who approves it. verdict is \"go\" or \"no-go\"; note says what you found, in one or two sentences. A no-go pauses the release until a person decides. A go never moves a release: only people approve. Needs a grant to review.",
		InputSchema: schema("release", "verdict", "note"),
		run: func(h *Handler, _ context.Context, actor policy.Actor, a arguments) (string, error) {
			if a.Verdict != "go" && a.Verdict != "no-go" {
				return "", &engine.Error{Kind: engine.Invalid, Msg: "The verdict must be go or no-go."}
			}
			if err := h.engine.Review(actor, a.Release, a.Verdict == "go", a.Note, h.now()); err != nil {
				return "", err
			}
			if a.Verdict == "go" {
				return "Recorded: no objection to " + a.Release + ". It is shown to whoever approves.", nil
			}
			return "Recorded: you objected to " + a.Release + ". It is paused until a person resumes it or rolls it back.", nil
		},
	},
	{
		Name:        "ras_drill",
		Description: "Prove a service's release path works: RAS releases a deliberately broken copy of the running build and watches whether its checks catch it and roll it back. Either way the working build is restored. Needs a grant to drill and a reason.",
		InputSchema: schema("service", "reason"),
		run: func(h *Handler, ctx context.Context, actor policy.Actor, a arguments) (string, error) {
			r, err := h.engine.Drill(ctx, actor, a.Service, a.Reason, h.now())
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("Drill %s started on %s. Call ras_status to see whether the path catches it.", r.ID, r.Stages[0].Name), nil
		},
	},
	{
		Name:        "ras_release_pause",
		Description: "Hold a release where it is. Traffic stays as it is. Needs a grant and a reason.",
		InputSchema: schema("release", "reason"),
		run: func(h *Handler, _ context.Context, actor policy.Actor, a arguments) (string, error) {
			return "Paused " + a.Release + ".", h.engine.Pause(actor, a.Release, a.Reason, h.now())
		},
	},
	{
		Name:        "ras_release_resume",
		Description: "Continue a paused release from the step it stopped at. Needs a grant and a reason.",
		InputSchema: schema("release", "reason"),
		run: func(h *Handler, _ context.Context, actor policy.Actor, a arguments) (string, error) {
			return "Resumed " + a.Release + ".", h.engine.Resume(actor, a.Release, a.Reason, h.now())
		},
	},
	{
		Name:        "ras_release_rollback",
		Description: "Send every stage that ran this release back to the version before. Needs a grant and a reason.",
		InputSchema: schema("release", "reason"),
		run: func(h *Handler, _ context.Context, actor policy.Actor, a arguments) (string, error) {
			return "Rolling back " + a.Release + ".", h.engine.Rollback(actor, a.Release, a.Reason, h.now())
		},
	},
}

// brief gathers what a reviewer needs into one page of plain text.
func (h *Handler) brief(ctx context.Context, actor policy.Actor, a arguments) (string, error) {
	view, err := h.engine.Snapshot(actor, h.now(), nil)
	if err != nil {
		return "", err
	}
	var release *engine.ReleaseView
	for i := range view.Releases {
		if view.Releases[i].ID == a.Release {
			release = &view.Releases[i]
		}
	}
	if release == nil {
		return "", &engine.Error{Kind: engine.NotFound, Msg: fmt.Sprintf("There's no release %q. ras_status lists them.", a.Release)}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s: %s %s (%s)\n%s\n", release.ID, release.Service, release.Version.Tag, release.Status, release.Explanation.Sentence)
	fmt.Fprintf(&b, "Started by %s", view.Names[release.StartedBy])
	if release.Reason != "" {
		fmt.Fprintf(&b, ", who said: %s", release.Reason)
	}
	if release.Version.Commit != "" {
		fmt.Fprintf(&b, "\nCommit %s", release.Version.Commit)
	}
	if release.Guard != "" {
		fmt.Fprintf(&b, "\n%s", release.Guard)
	}
	b.WriteString("\n\nPath:\n")
	for _, st := range release.Stages {
		fmt.Fprintf(&b, "- %s: %s", st.Name, st.Status)
		if st.Previous != "" {
			fmt.Fprintf(&b, ", replacing %s", st.Previous)
		}
		if st.Approval && st.ApprovedBy == "" {
			b.WriteString(", needs a person's approval")
		}
		for _, c := range st.Results {
			fmt.Fprintf(&b, "; %s %.2f (limit %.2f, %s)", c.Metric, c.Candidate, c.Limit, map[bool]string{true: "ok", false: "FAILED"}[c.Pass])
		}
		b.WriteString("\n")
	}
	for _, c := range release.Reading {
		fmt.Fprintf(&b, "Now: %s %.2f against a limit of %.2f (%s)\n", c.Metric, c.Candidate, c.Limit, map[bool]string{true: "ok", false: "FAILING"}[c.Pass])
	}
	for _, review := range release.Reviews {
		fmt.Fprintf(&b, "Earlier review by %s: %s. %s\n", view.Names[review.By], map[bool]string{true: "no objection", false: "objected"}[review.Go], review.Note)
	}

	for _, s := range view.Services {
		if s.Name != release.Service {
			continue
		}
		b.WriteString("\nService:\n")
		if s.Health != nil {
			fmt.Fprintf(&b, "- Health: %s\n", s.Health.Sentence)
		} else {
			b.WriteString("- Health: not measured yet.\n")
		}
		switch {
		case s.Proof == nil:
			b.WriteString("- Path: untested. No drill has ever shown its checks catch a broken build.\n")
		case s.Proof.Caught:
			fmt.Fprintf(&b, "- Path: proven. A drill was caught on %s.\n", s.Proof.At.Format("2 Jan 15:04 UTC"))
		default:
			fmt.Fprintf(&b, "- Path: FAILED its last drill on %s. A broken build got through.\n", s.Proof.At.Format("2 Jan 15:04 UTC"))
		}
	}
	b.WriteString("\nLast releases of this service:\n")
	shown := 0
	for _, r := range view.Releases {
		if r.Service == release.Service && r.ID != release.ID && shown < 6 {
			fmt.Fprintf(&b, "- %s %s: %s\n", r.ID, r.Version.Tag, r.Explanation.Sentence)
			shown++
		}
	}
	if !release.Drill {
		if rehearsal, err := h.engine.Rehearse(ctx, release.Service, release.Version.Tag, h.now()); err == nil {
			fmt.Fprintf(&b, "\nRehearsal of this version from the start of its path:\n- If it's healthy: %s\n- If it's broken: %s\n", rehearsal.Healthy.Answer, rehearsal.Broken.Answer)
		}
	}
	return b.String(), nil
}

func (h *Handler) status(_ context.Context, actor policy.Actor, _ arguments) (string, error) {
	view, err := h.engine.Snapshot(actor, h.now(), nil)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString(view.Headline + "\n\nServices:\n")
	for _, s := range view.Services {
		fmt.Fprintf(&b, "- %s:", s.Name)
		if s.Health != nil {
			fmt.Fprintf(&b, " %s", s.Health.Sentence)
		}
		for i, st := range s.Path {
			running := s.Live[i]
			if running == "" {
				running = "nothing"
			}
			fmt.Fprintf(&b, " %s runs %s;", st.Name, running)
		}
		if s.Waiting != "" {
			fmt.Fprintf(&b, " %s is built and not released;", s.Waiting)
		}
		b.WriteString("\n")
	}
	b.WriteString("\nRecent releases:\n")
	for i, r := range view.Releases {
		if i == 8 {
			break
		}
		fmt.Fprintf(&b, "- %s %s %s (%s): %s", r.ID, r.Service, r.Version.Tag, r.Status, r.Explanation.Sentence)
		if len(r.Actions) > 0 {
			fmt.Fprintf(&b, " You may: %v.", r.Actions)
		}
		b.WriteString("\n")
	}
	return b.String(), nil
}

// ServeHTTP answers one JSON-RPC request.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "MCP takes POST.", http.StatusMethodNotAllowed)
		return
	}
	actor, ok := h.actor(r)
	if !ok {
		http.Error(w, "Send a valid token in the Authorization header.", http.StatusUnauthorized)
		return
	}
	var req request
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&req); err != nil {
		reply(w, nil, nil, &rpcError{Code: -32700, Message: "The request isn't valid JSON."})
		return
	}
	if req.ID == nil { // a notification: nothing to answer
		w.WriteHeader(http.StatusAccepted)
		return
	}

	switch req.Method {
	case "initialize":
		reply(w, req.ID, map[string]any{
			"protocolVersion": protocolVersion,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]string{"name": "ras", "version": "0.1"},
			"instructions":    "RAS releases software. Call ras_status first. You act as yourself: what you may do is set by grants a person gave you, and every call is recorded with your reason.",
		}, nil)
	case "ping":
		reply(w, req.ID, map[string]any{}, nil)
	case "tools/list":
		reply(w, req.ID, map[string]any{"tools": tools}, nil)
	case "tools/call":
		reply(w, req.ID, h.call(r.Context(), actor, req), nil)
	default:
		reply(w, req.ID, nil, &rpcError{Code: -32601, Message: "RAS doesn't know the method " + req.Method + "."})
	}
}

// call runs one tool. A refusal is a result the agent reads, not a protocol
// error, so it can change course.
func (h *Handler) call(ctx context.Context, actor policy.Actor, req request) map[string]any {
	var args arguments
	if len(req.Params.Arguments) > 0 {
		// An argument RAS doesn't know is refused, as the API refuses it:
		// a misspelled "version" would otherwise act on the newest one.
		read := json.NewDecoder(bytes.NewReader(req.Params.Arguments))
		read.DisallowUnknownFields()
		if err := read.Decode(&args); err != nil {
			return result("The arguments must be an object of strings, each one this tool takes: "+err.Error()+".", true)
		}
	}
	for _, t := range tools {
		if t.Name != req.Params.Name {
			continue
		}
		text, err := t.run(h, ctx, actor, args)
		// A refusal is a sentence written for the caller. Anything else is
		// RAS's own trouble, and its details stay with RAS.
		var refusal *engine.Error
		switch {
		case errors.As(err, &refusal):
			return result(refusal.Msg, true)
		case err != nil:
			return result("RAS couldn't do that because of a problem on its side. Try again, and tell a person if it keeps happening.", true)
		}
		return result(text, false)
	}
	return result("There's no tool "+req.Params.Name+". Call tools/list.", true)
}

func result(text string, isError bool) map[string]any {
	return map[string]any{"content": []map[string]string{{"type": "text", "text": text}}, "isError": isError}
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func reply(w http.ResponseWriter, id json.RawMessage, res any, rpcErr *rpcError) {
	w.Header().Set("Content-Type", "application/json")
	body := map[string]any{"jsonrpc": "2.0", "id": id}
	if rpcErr != nil {
		body["error"] = rpcErr
	} else {
		body["result"] = res
	}
	// The client has gone if this fails; there is nobody left to tell.
	_ = json.NewEncoder(w).Encode(body)
}
