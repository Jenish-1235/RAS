// Package server is the HTTP surface: the JSON API.
//
// It holds no rules. Each handler authenticates the caller, decodes and
// bounds the input, calls the engine and maps the result. What an actor may
// do is decided in the engine, so every surface gets the same answer.
package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Jenish-1235/ras/internal/engine"
	"github.com/Jenish-1235/ras/internal/policy"
)

const (
	maxBody  = 64 << 10
	maxBuild = 512 << 20
)

// Builds is where a build handed to RAS is put. It returns the build's
// SHA-256 and size.
type Builds interface {
	// Put's error says TooLarge() true for a build over limit, the sender's
	// to fix; any other is the store's own trouble.
	Put(r io.Reader, limit int64) (sum string, size int64, err error)
}

// Server answers the API.
type Server struct {
	engine *engine.Engine
	builds Builds
	actors map[string]policy.Actor // by SHA-256 of their token, in hex
	now    func() time.Time
	log    *slog.Logger

	// Pipelines, when set, identifies a caller whose token is not one of the
	// actors': a pipeline proving itself with an ID token from the forge. A
	// refusal is given to the caller, so it must only describe a token that
	// was genuine.
	Pipelines func(ctx context.Context, token string) (actor policy.Actor, refusal string, ok bool)

	// Codes makes a one-time code for a machine to join with, and its
	// SHA-256. Without it no machine can be added while RAS runs.
	Codes func() (code, sha256 string, err error)

	// Forge is the address of the GitLab RAS takes pipelines from, or "".
	// It is told to any caller RAS knows, so that a person's GitLab token
	// is sent there and nowhere else.
	Forge string

	// Checks, when set, looks at what RAS needs around it to release:
	// HTTPS, GitLab, machines and repositories. It may call other systems,
	// so it is given the request's context and must keep to a timeout.
	Checks func(ctx context.Context, actor policy.Actor) ([]Check, error)
}

// Check is one thing RAS needs around it, and whether it is so.
type Check struct {
	Name  string `json:"name"`
	State string `json:"state"`         // ok, "not yet" (nothing is wrong, something is still to do) or fix
	Said  string `json:"said"`          // what is true now, in a sentence
	Fix   string `json:"fix,omitempty"` // what to do, when it isn't ok
}

// New returns a server. actors maps the SHA-256 of each token to its owner;
// RAS never stores a token itself.
func New(e *engine.Engine, builds Builds, actors map[string]policy.Actor, now func() time.Time, log *slog.Logger) *Server {
	return &Server{engine: e, builds: builds, actors: actors, now: now, log: log}
}

// Actor identifies the caller from its bearer token.
func (s *Server) Actor(r *http.Request) (policy.Actor, bool) {
	actor, _, ok := s.who(r)
	return actor, ok
}

// who identifies the caller. When it can't, refusal is the reason to give
// the caller, or "" when the caller has proved nothing about itself and so
// is told nothing.
func (s *Server) who(r *http.Request) (actor policy.Actor, refusal string, ok bool) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || token == "" {
		return policy.Actor{}, "", false
	}
	sum := sha256.Sum256([]byte(token))
	if actor, ok := s.actors[hex.EncodeToString(sum[:])]; ok {
		return actor, "", true
	}
	if s.Pipelines == nil {
		return policy.Actor{}, "", false
	}
	return s.Pipelines(r.Context(), token)
}

// unauthorized answers a caller that who couldn't identify.
func (s *Server) unauthorized(w http.ResponseWriter, refusal string) {
	if refusal == "" {
		refusal = "Send a valid token in the Authorization header."
	}
	s.Fail(w, http.StatusUnauthorized, "unauthorized", refusal)
}

// Routes returns the API. The caller may add more routes.
func (s *Server) Routes() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/state", s.handle(s.state))
	mux.HandleFunc("GET /api/events", s.handle(s.events))
	mux.HandleFunc("GET /api/ledger/verify", s.handle(s.verify))
	mux.HandleFunc("GET /api/ledger", s.ledger)
	mux.HandleFunc("GET /api/forge", s.handle(s.forge))
	mux.HandleFunc("GET /api/checks", s.handle(s.checks))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { s.Write(w, http.StatusOK, map[string]bool{"ok": true}) })
	mux.HandleFunc("GET /api/services/{name}/format", s.handle(s.format))
	mux.HandleFunc("POST /api/artifacts", s.upload)
	mux.HandleFunc("POST /api/drills", s.handle(s.drill))
	mux.HandleFunc("POST /api/versions", s.handle(s.pushVersion))
	mux.HandleFunc("POST /api/adoptions", s.handle(s.adopt))
	mux.HandleFunc("POST /api/retirements", s.handle(s.retire))
	mux.HandleFunc("POST /api/attachments", s.handle(s.attach))
	mux.HandleFunc("POST /api/hosts", s.handle(s.invite))
	mux.HandleFunc("POST /agent/join", s.join)
	mux.HandleFunc("POST /api/releases", s.handle(s.startRelease))
	mux.HandleFunc("POST /api/releases/{id}/{action}", s.handle(s.act))
	mux.HandleFunc("POST /api/rehearsals", s.handle(s.rehearse))
	mux.HandleFunc("POST /api/grants", s.handle(s.grant))
	mux.HandleFunc("DELETE /api/grants/{id}", s.handle(s.revoke))
	return mux
}

type handler func(r *http.Request, actor policy.Actor) (any, error)

// handle wraps a handler with authentication, a body limit and error mapping.
func (s *Server) handle(h handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		actor, refusal, ok := s.who(r)
		if !ok {
			s.unauthorized(w, refusal)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxBody)
		result, err := h(r, actor)
		if err != nil {
			s.failWith(w, err)
			return
		}
		s.Write(w, http.StatusOK, result)
	}
}

// forge says which GitLab RAS takes pipelines from. It holds nothing
// secret, but it is answered only to a caller RAS knows, so nothing new is
// open to anyone.
func (s *Server) forge(_ *http.Request, _ policy.Actor) (any, error) {
	if s.Forge == "" {
		return nil, &engine.Error{Kind: engine.NotFound, Msg: "RAS has no GitLab in its settings, so it takes no pipelines and nothing can be attached to it."}
	}
	return map[string]string{"url": s.Forge}, nil
}

func (s *Server) checks(r *http.Request, actor policy.Actor) (any, error) {
	if s.Checks == nil {
		return nil, &engine.Error{Kind: engine.NotFound, Msg: "This RAS doesn't check what it needs around it."}
	}
	checks, err := s.Checks(r.Context(), actor)
	if err != nil {
		return nil, err
	}
	return map[string][]Check{"checks": checks}, nil
}

func (s *Server) state(r *http.Request, actor policy.Actor) (any, error) {
	at, err := moment(r)
	if err != nil {
		return nil, err
	}
	view, err := s.engine.Snapshot(actor, s.now(), at)
	if err != nil {
		return nil, err
	}
	return view, nil
}

func (s *Server) events(r *http.Request, actor policy.Actor) (any, error) {
	at, err := moment(r)
	if err != nil {
		return nil, err
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	return s.engine.Events(actor, r.URL.Query().Get("release"), r.URL.Query().Get("actor"), limit, at), nil
}

// ledger answers with the whole ledger, one event to a line, exactly as
// RAS keeps it: a copy of it is a backup, and a RAS started on the copy
// knows everything this one knew. Who may take it is policy's to say.
func (s *Server) ledger(w http.ResponseWriter, r *http.Request) {
	actor, refusal, ok := s.who(r)
	if !ok {
		s.unauthorized(w, refusal)
		return
	}
	events, err := s.engine.Ledger(actor, s.now())
	if err != nil {
		s.failWith(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Cache-Control", "no-store")
	lines := json.NewEncoder(w)
	for _, event := range events {
		if err := lines.Encode(event); err != nil {
			return // the reader has gone; it checks the chain of what it got
		}
	}
}

func (s *Server) verify(*http.Request, policy.Actor) (any, error) {
	count, err := s.engine.VerifyLedger()
	result := map[string]any{"events": count, "intact": err == nil}
	if err != nil {
		result["problem"] = err.Error()
	}
	return result, nil
}

func (s *Server) format(r *http.Request, _ policy.Actor) (any, error) {
	format, err := s.engine.Format(r.PathValue("name"))
	return map[string]string{"format": format}, err
}

// upload takes a build. Its body is the build itself, not JSON, so it has
// its own size limit and its own deadline: a build over a slow link can
// take minutes, and the server's usual read timeout would cut it off.
// uploadTime is how long a build has to arrive.
const uploadTime = 10 * time.Minute

func (s *Server) upload(w http.ResponseWriter, r *http.Request) {
	actor, refusal, ok := s.who(r)
	if !ok {
		s.unauthorized(w, refusal)
		return
	}
	if err := s.engine.AllowUpload(actor, r.URL.Query().Get("service"), s.now()); err != nil {
		s.failWith(w, err)
		return
	}
	// Not every connection can move its deadline; one that can't keeps the
	// usual timeout. The answer is written after the build is read, so the
	// time to write it moves too.
	control := http.NewResponseController(w)
	_ = control.SetReadDeadline(s.now().Add(uploadTime))
	_ = control.SetWriteDeadline(s.now().Add(uploadTime + time.Minute))
	sum, size, err := s.builds.Put(http.MaxBytesReader(w, r.Body, maxBuild+1), maxBuild)
	var over *http.MaxBytesError
	var big interface{ TooLarge() bool }
	switch {
	case errors.As(err, &over) || (errors.As(err, &big) && big.TooLarge()):
		s.Fail(w, http.StatusBadRequest, "invalid", fmt.Sprintf("A build is at most %d MB.", maxBuild>>20))
		return
	case err != nil:
		// RAS's own trouble, such as a full disk: its details stay in the log.
		s.failWith(w, err)
		return
	}
	s.Write(w, http.StatusOK, map[string]any{"sha256": sum, "size": size})
}

func (s *Server) retire(r *http.Request, actor policy.Actor) (any, error) {
	var in struct{ Service, Reason string }
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	err := s.engine.Retire(r.Context(), actor, in.Service, in.Reason, s.now())
	return map[string]bool{"ok": err == nil}, err
}

// attach puts services under RAS: a repository's, in one request.
func (s *Server) attach(r *http.Request, actor policy.Actor) (any, error) {
	var in struct {
		Services []engine.Service
		Reason   string
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	attached, err := s.engine.Attach(actor, in.Services, in.Reason, s.now())
	return map[string][]engine.Service{"services": attached}, err
}

// invite makes the one-time code a machine joins a target with. The code
// is in the answer and nowhere else: RAS keeps only its SHA-256.
func (s *Server) invite(r *http.Request, actor policy.Actor) (any, error) {
	var in struct{ Target, Name string }
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if s.Codes == nil {
		return nil, &engine.Error{Kind: engine.Invalid, Msg: "This RAS can't make join codes."}
	}
	code, sum, err := s.Codes()
	if err != nil {
		return nil, err
	}
	invite, err := s.engine.Invite(actor, in.Target, in.Name, sum, s.now())
	if err != nil {
		return nil, err
	}
	return map[string]any{"code": code, "target": invite.Target, "expires": invite.Expires}, nil
}

// join takes a machine into its target. The caller proves nothing but that
// it holds a join code, which a person made for one machine and which
// works once. It sends the SHA-256 of a token it made and keeps.
func (s *Server) join(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	var in struct {
		Code        string `json:"code"`
		TokenSHA256 string `json:"tokenSha256"`
	}
	if err := decode(r, &in); err != nil {
		s.failWith(w, err)
		return
	}
	sum := sha256.Sum256([]byte(in.Code))
	machine, err := s.engine.Join(hex.EncodeToString(sum[:]), in.TokenSHA256, s.now())
	if err != nil {
		s.failWith(w, err)
		return
	}
	s.Write(w, http.StatusOK, map[string]string{"id": machine.ID, "target": machine.Target})
}

func (s *Server) drill(r *http.Request, actor policy.Actor) (any, error) {
	var in struct{ Service, Reason string }
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	return s.engine.Drill(r.Context(), actor, in.Service, in.Reason, s.now())
}

func (s *Server) pushVersion(r *http.Request, actor policy.Actor) (any, error) {
	var v engine.Version
	if err := decode(r, &v); err != nil {
		return nil, err
	}
	release, err := s.engine.PushVersion(r.Context(), actor, v, s.now())
	if err != nil {
		return nil, err
	}
	return map[string]any{"version": v.Tag, "release": release}, nil
}

func (s *Server) adopt(r *http.Request, actor policy.Actor) (any, error) {
	var v engine.Version
	if err := decode(r, &v); err != nil {
		return nil, err
	}
	err := s.engine.Adopt(actor, v, s.now())
	return map[string]bool{"ok": err == nil}, err
}

func (s *Server) startRelease(r *http.Request, actor policy.Actor) (any, error) {
	var in struct{ Service, Version, Reason string }
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	return s.engine.StartRelease(actor, in.Service, in.Version, in.Reason, s.now())
}

func (s *Server) act(r *http.Request, actor policy.Actor) (any, error) {
	var in struct {
		Reason string
		Note   string
		// Go is a review's verdict. It has to be said: a review that says
		// neither is a mistake, not an objection.
		Go *bool
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	id, now := r.PathValue("id"), s.now()
	var err error
	switch r.PathValue("action") {
	case "approve":
		err = s.engine.Approve(actor, id, now)
	case "pause":
		err = s.engine.Pause(actor, id, in.Reason, now)
	case "resume":
		err = s.engine.Resume(actor, id, in.Reason, now)
	case "rollback":
		err = s.engine.Rollback(actor, id, in.Reason, now)
	case "skip-wait":
		err = s.engine.SkipWait(actor, id, in.Reason, now)
	case "review":
		if in.Go == nil {
			return nil, &engine.Error{Kind: engine.Invalid, Msg: "A review says go (true) or no-go (false)."}
		}
		err = s.engine.Review(actor, id, *in.Go, in.Note, now)
	default:
		err = &engine.Error{Kind: engine.NotFound, Msg: "A release can be approved, paused, resumed, rolled back, reviewed or told to skip a wait."}
	}
	return map[string]bool{"ok": err == nil}, err
}

func (s *Server) rehearse(r *http.Request, _ policy.Actor) (any, error) {
	var in struct{ Service, Version string }
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	return s.engine.Rehearse(r.Context(), in.Service, in.Version, s.now())
}

func (s *Server) grant(r *http.Request, actor policy.Actor) (any, error) {
	var in struct {
		Agent    string
		Services []string
		Actions  []policy.Action
		Hours    int
		// Permanent makes it last until a person takes it back. It has to
		// be said: leaving the hours out is a mistake, not a wish.
		Permanent bool
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	// How long a grant may last is policy's to say; this only reads it.
	now := s.now()
	grant := policy.Grant{Agent: in.Agent, Services: in.Services, Actions: in.Actions, Permanent: in.Permanent}
	if in.Hours > 0 && in.Hours <= 24*365 {
		grant.Expires = now.Add(time.Duration(in.Hours) * time.Hour)
	}
	return s.engine.Grant(actor, grant, now)
}

func (s *Server) revoke(r *http.Request, actor policy.Actor) (any, error) {
	err := s.engine.Revoke(actor, r.PathValue("id"), s.now())
	return map[string]bool{"ok": err == nil}, err
}

// moment reads the optional ?at= of a request: a past moment to replay.
func moment(r *http.Request) (*time.Time, error) {
	raw := r.URL.Query().Get("at")
	if raw == "" {
		return nil, nil
	}
	at, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return nil, &engine.Error{Kind: engine.Invalid, Msg: "at must be a time like 2026-11-10T09:30:00Z."}
	}
	return &at, nil
}

func decode(r *http.Request, into any) error {
	if r.ContentLength == 0 {
		return nil
	}
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(into); err != nil {
		return &engine.Error{Kind: engine.Invalid, Msg: "The request body isn't the JSON this endpoint expects: " + err.Error()}
	}
	return nil
}

// Write sends v as JSON.
func (s *Server) Write(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		s.log.Warn("write response", "err", err)
	}
}

// Fail sends an error in the API's one error shape.
func (s *Server) Fail(w http.ResponseWriter, status int, code, message string) {
	s.Write(w, status, map[string]any{"error": map[string]string{"code": code, "message": message}})
}

func (s *Server) failWith(w http.ResponseWriter, err error) {
	var refusal *engine.Error
	if !errors.As(err, &refusal) {
		s.log.Error("request failed", "err", err)
		s.Fail(w, http.StatusInternalServerError, "internal", "RAS couldn't do that. The server log has the details.")
		return
	}
	switch refusal.Kind {
	case engine.Denied:
		s.Fail(w, http.StatusForbidden, "denied", refusal.Msg)
	case engine.NotFound:
		s.Fail(w, http.StatusNotFound, "not_found", refusal.Msg)
	default:
		s.Fail(w, http.StatusBadRequest, "invalid", refusal.Msg)
	}
}
