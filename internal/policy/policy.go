// Package policy decides who may do what. A missing rule means no.
//
// People may do everything. A CI pipeline may only push versions. An agent
// may do only what a live grant names, must always say why, and can never
// approve, skip a wait, add a machine, touch grants, change how an attached
// service is released or read the whole ledger, whatever its grants say. It
// may attach a service only when a grant names that very service. An actor
// tied to named services may act on no other.
package policy

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Kind is what sort of actor is asking.
type Kind string

const (
	Person Kind = "person"
	Agent  Kind = "agent"
	CI     Kind = "ci"
)

// Actor is a person, an agent or a pipeline with its own identity.
type Actor struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind Kind   `json:"kind"`
	// Services, when set, are the only services this actor may act on. A
	// project's pipeline is tied to the services built from that project.
	Services []string `json:"services,omitempty"`
}

// Action is something an actor can ask RAS to do.
type Action string

const (
	Read         Action = "read"
	VersionPush  Action = "version.push"
	Adopt        Action = "version.adopt"
	ReleaseStart Action = "release.start"
	Approve      Action = "release.approve"
	Pause        Action = "release.pause"
	Resume       Action = "release.resume"
	Rollback     Action = "release.rollback"
	SkipWait     Action = "release.skip-wait"
	Drill        Action = "release.drill"
	Review       Action = "release.review"
	Retire       Action = "service.retire"
	Attach       Action = "service.attach"
	// Change is attaching again a service that is attached already, with a
	// different path, approvals, checks, origin or objective: it changes
	// what guards the service's releases.
	Change Action = "service.change"
	// LedgerRead is reading every event with all it holds: the whole
	// history of every service, and what a second RAS starts from.
	LedgerRead  Action = "ledger.read"
	HostInvite  Action = "host.invite"
	GrantCreate Action = "grant.create"
	GrantRevoke Action = "grant.revoke"
)

// Phrase is the action as it reads in a sentence: "asked to roll back".
func (a Action) Phrase() string {
	switch a {
	case VersionPush:
		return "push a version"
	case Adopt:
		return "adopt a running version"
	case ReleaseStart:
		return "start a release"
	case Approve:
		return "approve"
	case Pause:
		return "pause"
	case Resume:
		return "resume"
	case Rollback:
		return "roll back"
	case SkipWait:
		return "end a wait early"
	case Drill:
		return "run a drill"
	case Review:
		return "review a release"
	case Retire:
		return "retire a service"
	case Attach:
		return "attach a service"
	case Change:
		return "change how a service is released"
	case LedgerRead:
		return "read the whole ledger"
	case HostInvite:
		return "add a machine"
	case GrantCreate, GrantRevoke:
		return "change a grant"
	}
	return string(a)
}

// grantable reports whether a grant may give an agent this action.
func grantable(a Action) bool {
	switch a {
	case ReleaseStart, Pause, Resume, Rollback, Drill, Review, Attach:
		return true
	}
	return false
}

// Grant lets one agent take the named actions on the named services until it
// expires. A service of "*" means every service.
type Grant struct {
	ID       string    `json:"id"`
	Agent    string    `json:"agent"`
	Services []string  `json:"services"`
	Actions  []Action  `json:"actions"`
	Expires  time.Time `json:"expires,omitzero"` // when it ends
	// Permanent makes it last until a person takes it back. It has to be
	// said: a grant with no end by mistake is refused.
	Permanent bool      `json:"permanent,omitempty"`
	By        string    `json:"by"`
	Created   time.Time `json:"created"`
}

// How long a grant that ends may last, and how much one may name.
const (
	minGrant, maxGrant       = time.Hour, 90 * 24 * time.Hour
	maxGranted, maxGrantActs = 100, 20
)

// Live reports whether the grant still holds: it has no end, or its end
// has not come. A grant recorded with no end before Permanent was said
// has none either.
func (g Grant) Live(now time.Time) bool {
	return g.Permanent || g.Expires.IsZero() || g.Expires.After(now)
}

// Validate reports a grant that gives nothing or gives too much: it names
// an agent, at most 100 services and 20 actions, and ends between an hour
// and 90 days from now, or says it is permanent.
func (g Grant) Validate(now time.Time) error {
	switch {
	case g.Agent == "":
		return errors.New("a grant needs an agent")
	case len(g.Services) == 0:
		return errors.New("a grant needs at least one service")
	case len(g.Actions) == 0:
		return errors.New("a grant needs at least one action")
	case len(g.Services) > maxGranted || len(g.Actions) > maxGrantActs:
		return fmt.Errorf("a grant names at most %d services and %d actions", maxGranted, maxGrantActs)
	case g.Permanent && !g.Expires.IsZero():
		return errors.New("a permanent grant has no end")
	case !g.Permanent && (g.Expires.Before(now.Add(minGrant)) || g.Expires.After(now.Add(maxGrant))):
		return errors.New("a grant lasts between 1 hour and 90 days, or says it is permanent")
	}
	for _, a := range g.Actions {
		if !grantable(a) {
			return fmt.Errorf("agents can't be granted %s", a)
		}
	}
	return nil
}

// Request is one actor asking to take one action.
type Request struct {
	Actor   Actor
	Action  Action
	Service string
	Reason  string
}

// Decide returns nil when the request is allowed, and otherwise an error
// that says why not in words the actor can act on.
func Decide(req Request, grants []Grant, now time.Time) error {
	if req.Action == Read {
		return nil
	}
	if len(req.Actor.Services) > 0 && !slices.Contains(req.Actor.Services, req.Service) {
		return fmt.Errorf("%s may only act on %s", req.Actor.Name, strings.Join(req.Actor.Services, ", "))
	}
	switch req.Actor.Kind {
	case Person:
		return nil
	case CI:
		if req.Action == VersionPush {
			return nil
		}
		return errors.New("a pipeline can only push versions")
	case Agent:
		return decideAgent(req, grants, now)
	}
	return errors.New("unknown kind of actor")
}

func decideAgent(req Request, grants []Grant, now time.Time) error {
	switch req.Action {
	case Approve:
		return errors.New("only a person can approve")
	case SkipWait:
		return errors.New("only a person can end a wait early")
	case GrantCreate, GrantRevoke:
		return errors.New("only a person can change what agents may do")
	case HostInvite:
		return errors.New("only a person can add a machine")
	case Change:
		return errors.New("only a person can change how an attached service is released")
	case LedgerRead:
		return errors.New("only a person can read the whole ledger")
	}
	if strings.TrimSpace(req.Reason) == "" {
		return errors.New("an agent must say why; add a reason")
	}
	for _, g := range grants {
		if g.Agent != req.Actor.ID || !g.Live(now) {
			continue
		}
		// Every service doesn't reach as far as ones that don't exist yet:
		// a service is attached under a grant that names it.
		every := slices.Contains(g.Services, "*") && req.Action != Attach
		if (every || slices.Contains(g.Services, req.Service)) && slices.Contains(g.Actions, req.Action) {
			return nil
		}
	}
	return fmt.Errorf("no live grant lets %s %s on %s; a person can grant it", req.Actor.Name, req.Action.Phrase(), req.Service)
}
