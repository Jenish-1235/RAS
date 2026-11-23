package engine

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"time"

	"github.com/Jenish-1235/ras/internal/policy"
	"github.com/Jenish-1235/ras/pkg/driver"
)

const (
	// maxAttached is how many services one request may attach: a repository
	// of many services is attached in one go.
	maxAttached = 64
	// The ports of a machine the platform gives out, one to each attached
	// service. They sit below the range a machine picks its own from.
	firstPort, lastPort = 20000, 29999
)

// originID is what a forge may call a project.
var originID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// Attach puts services under RAS while it runs: what a settings file and a
// restart did before. Each one is given a port of its own on the platform's
// machines, which it keeps for good. Attaching a service again replaces how
// it is described, and only a person may change that description: it holds
// the approvals and checks that guard the service's releases. Releases
// under way keep the path they started with.
//
// It returns the services with their gaps filled, in the order given.
// Every one is checked before any is attached.
func (e *Engine) Attach(actor policy.Actor, services []Service, reason string, now time.Time) ([]Service, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	if len(services) == 0 || len(services) > maxAttached {
		return nil, invalid("Attach between 1 and %d services at a time.", maxAttached)
	}
	// Each service is asked for by name, so an agent attaches only the
	// ones a grant names, and none of them when one is refused.
	for _, s := range services {
		if err := e.allow(actor, policy.Attach, s.Name, reason, now); err != nil {
			return nil, err
		}
	}
	for i, s := range services {
		if err := e.attachable(s, services[:i]); err != nil {
			return nil, err
		}
		host, internal := s.Host, s.Internal
		s.Host, s.Internal, services[i].Host, services[i].Internal = "", false, "", false
		resolved, err := e.resolve(s)
		if err != nil {
			return nil, invalid("%s.", capitalize(err.Error()))
		}
		if host != "" {
			if err := e.wayInTaken(s.Name, resolved.Path, host, internal); err != nil {
				return nil, err
			}
		}
		if was, known := e.services[s.Name]; known && !sameDescription(was, resolved) {
			if err := e.allow(actor, policy.Change, s.Name, reason, now); err != nil {
				return nil, err
			}
		}
	}
	attached := make([]Service, len(services))
	for i, s := range services {
		port, err := e.port(s.Name)
		if err != nil {
			return nil, err
		}
		s.Port = port
		summary := fmt.Sprintf("%s attached %s, on port %d of each machine.", actor.Name, s.Name, port)
		if s.Origin != nil {
			summary = fmt.Sprintf("%s attached %s, built from %s, on port %d of each machine.", actor.Name, s.Name, s.Origin.Path, port)
		}
		if err := e.emit(now, evAttached, actor.ID, s.Name, "", summary, payload{Attached: &s}); err != nil {
			return nil, err
		}
		if err := e.take(s); err != nil {
			return nil, err
		}
		attached[i] = e.services[s.Name]
	}
	return attached, nil
}

// attachable refuses a service that can't be attached, whatever its path:
// a name or an origin that isn't one, or a name that is already taken.
func (e *Engine) attachable(s Service, earlier []Service) error {
	switch {
	case !shortName.MatchString(s.Name):
		return invalid("%q can't be a service's name. Use lower-case letters, digits and dashes, starting with a letter or a digit.", s.Name)
	case s.Origin != nil && (!originID.MatchString(s.Origin.ID) || s.Origin.Path == "" || len(s.Origin.Path) > 255):
		return invalid("%s is built from a project that needs the forge's ID for it and what it is called.", s.Name)
	case slices.ContainsFunc(earlier, func(other Service) bool { return other.Name == s.Name }):
		return invalid("%s is named twice.", s.Name)
	case slices.ContainsFunc(e.cfg.Services, func(fixed Service) bool { return fixed.Name == s.Name }):
		return invalid("%s is in RAS's settings file. Take it out there first, then attach it.", s.Name)
	}
	// A retired service runs nowhere, so another project may take it over:
	// it keeps its port and its history, and is built from there on.
	if now, known := e.services[s.Name]; known && now.Origin != nil && (s.Origin == nil || s.Origin.ID != now.Origin.ID) && !e.state.retired[s.Name] {
		return invalid("%s is already attached, built from %s. Two projects can't build one service: retire it first if %s no longer does.", s.Name, now.Origin.Path, now.Origin.Path)
	}
	return nil
}

// sameDescription reports whether two descriptions of a service say the
// same thing, leaving out the port, which attaching never changes. They are
// compared as they are recorded, so a list left empty and a list left out
// count as one.
func sameDescription(a, b Service) bool {
	a.Port, b.Port = 0, 0
	left, errA := json.Marshal(a)
	right, errB := json.Marshal(b)
	return errA == nil && errB == nil && bytes.Equal(left, right)
}

// port returns the port of each machine a service is reached on: the one
// it has, or the lowest that no service holds. The caller holds mu.
func (e *Engine) port(service string) (int, error) {
	if now := e.services[service]; now.Port != 0 {
		return now.Port, nil
	}
	taken := map[int]bool{}
	for _, s := range e.services {
		taken[s.Port] = true
	}
	for port := firstPort; port <= lastPort; port++ {
		if !taken[port] {
			return port, nil
		}
	}
	return 0, invalid("Every port RAS gives out, %d to %d, is held by a service.", firstPort, lastPort)
}

// resolve fills in what a service left out and checks that its path can
// work on the targets RAS has.
func (e *Engine) resolve(s Service) (Service, error) {
	if len(s.Stages) > 0 && len(s.Path) > 0 {
		return Service{}, fmt.Errorf("service %s: it names stages of the platform's path or a path of its own, not both", s.Name)
	}
	for _, stage := range s.Stages {
		if !slices.ContainsFunc(e.cfg.Path, func(st StageSpec) bool { return st.Name == stage }) {
			return Service{}, fmt.Errorf("service %s: %s isn't a stage of the platform's path", s.Name, stage)
		}
	}
	hasDriver := func(t string) bool { return e.cfg.Drivers[t] != nil }
	hasMeter := func(t string) bool { return e.cfg.Meters[t] != nil }
	s = s.withDefaults(e.cfg.Path, hasMeter)
	return s, s.validate(hasDriver, hasMeter, e.runsJobs)
}

// runsJobs reports whether a target can run a job beside a workload.
func (e *Engine) runsJobs(target string) bool {
	_, ok := e.cfg.Drivers[target].(driver.Jobs)
	return ok
}

// take makes a service one the engine releases. The caller holds mu, or is New.
func (e *Engine) take(s Service) error {
	s, err := e.resolve(s)
	if err != nil {
		return err
	}
	if _, known := e.services[s.Name]; !known {
		e.order = append(e.order, s.Name)
	}
	e.services[s.Name] = s
	return nil
}

// inOrder lists every service: the fixed ones, then the attached as they
// came. The caller holds mu.
func (e *Engine) inOrder() []Service {
	all := make([]Service, len(e.order))
	for i, name := range e.order {
		all[i] = e.services[name]
	}
	return all
}

// BuiltFrom returns the services built from one forge project, and what the
// project is called. A pipeline of that project may hand over those.
func (e *Engine) BuiltFrom(projectID string) (path string, services []string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, s := range e.inOrder() {
		if s.Origin != nil && s.Origin.ID == projectID {
			path, services = s.Origin.Path, append(services, s.Name)
		}
	}
	return path, services
}
