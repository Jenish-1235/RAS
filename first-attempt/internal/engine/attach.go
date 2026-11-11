package engine

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Jenish-1235/ras/first-attempt/internal/policy"
	"github.com/Jenish-1235/ras/first-attempt/pkg/driver"
)

const (
	// maxAttached is how many services one request may attach: a repository
	// of many services is attached in one go.
	maxAttached = 64
	maxRun      = 4096
)

// An attached service's name becomes part of an image's and a container's
// name, so it is held to what both allow.
var (
	attachedName = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,62}$`)
	originID     = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
)

// Attach puts services under RAS while it runs: what a settings file and a
// restart did before. Attaching a service again replaces how it is
// described. Releases under way keep the path they started with.
//
// It returns the services with their gaps filled, in the order given. When
// a target refuses one, the services before it stay attached.
func (e *Engine) Attach(actor policy.Actor, services []Service, now time.Time) ([]Service, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	if err := e.allow(actor, policy.Attach, "", "", now); err != nil {
		return nil, err
	}
	if len(services) == 0 || len(services) > maxAttached {
		return nil, invalid("Attach between 1 and %d services at a time.", maxAttached)
	}
	for i, s := range services {
		if err := e.attachable(s, services[:i]); err != nil {
			return nil, err
		}
		if _, err := e.resolve(s); err != nil {
			return nil, invalid("%s.", capitalize(err.Error()))
		}
	}
	attached := make([]Service, len(services))
	for i, s := range services {
		if err := e.take(s); err != nil {
			if i == 0 {
				return nil, invalid("%s.", capitalize(err.Error()))
			}
			return nil, invalid("%s. Attached before it: %s.", capitalize(err.Error()), strings.Join(names(services[:i]), ", "))
		}
		attached[i] = e.services[s.Name]
		summary := fmt.Sprintf("%s attached %s. Its path: %s.", actor.Name, s.Name, strings.Join(attached[i].stages(), ", "))
		if s.Origin != nil {
			summary = fmt.Sprintf("%s attached %s, built from %s. Its path: %s.", actor.Name, s.Name, s.Origin.Path, strings.Join(attached[i].stages(), ", "))
		}
		if err := e.emit(now, evAttached, actor.ID, s.Name, "", summary, payload{Attached: &services[i]}); err != nil {
			return nil, err
		}
	}
	return attached, nil
}

// attachable refuses a service that can't be attached, whatever its path:
// a name or an origin that isn't one, or a name that is already taken.
func (e *Engine) attachable(s Service, earlier []Service) error {
	switch {
	case !attachedName.MatchString(s.Name):
		return invalid("%q can't be a service's name. Use lower-case letters, digits, dots and dashes, starting with a letter or a digit.", s.Name)
	case len(s.Run) > maxRun:
		return invalid("How %s runs is described in more than %d bytes.", s.Name, maxRun)
	case s.Origin != nil && (!originID.MatchString(s.Origin.ID) || s.Origin.Path == "" || len(s.Origin.Path) > 255):
		return invalid("%s is built from a project that needs the forge's ID for it and what it is called.", s.Name)
	case slices.ContainsFunc(earlier, func(other Service) bool { return other.Name == s.Name }):
		return invalid("%s is named twice.", s.Name)
	case slices.ContainsFunc(e.cfg.Services, func(fixed Service) bool { return fixed.Name == s.Name }):
		return invalid("%s is in RAS's settings file. Take it out there first, then attach it.", s.Name)
	}
	if now, known := e.services[s.Name]; known && now.Origin != nil && (s.Origin == nil || s.Origin.ID != now.Origin.ID) {
		return invalid("%s is already attached, built from %s. Two projects can't build one service.", s.Name, now.Origin.Path)
	}
	return nil
}

// resolve fills in what a service left out and checks that its path can
// work on the targets RAS has.
func (e *Engine) resolve(s Service) (Service, error) {
	switch {
	case len(s.Before) > 0 && len(s.Path) > 0:
		return Service{}, fmt.Errorf("service %s: before is for a service that takes the platform's path; one with its own path puts the job in a stage's steps", s.Name)
	case len(s.Before) > maxParts:
		return Service{}, fmt.Errorf("service %s: at most %d jobs can run before a stage's traffic", s.Name, maxParts)
	}
	hasDriver := func(t string) bool { return e.cfg.Drivers[t] != nil }
	hasMeter := func(t string) bool { return e.cfg.Meters[t] != nil }
	runsJobs := func(t string) bool { _, ok := e.cfg.Drivers[t].(driver.Jobs); return ok }
	s = s.withDefaults(e.cfg.Path, hasMeter)
	return s, s.validate(hasDriver, hasMeter, runsJobs)
}

// take makes a service one the engine releases: resolved, and each target
// on its path told how it runs there. The caller holds mu, or is New.
func (e *Engine) take(s Service) error {
	s, err := e.resolve(s)
	if err != nil {
		return err
	}
	for _, st := range s.Path {
		target, told := e.cfg.Drivers[st.Target].(driver.Configurer)
		if !told || len(s.Run) == 0 {
			continue
		}
		if err := target.Configure(driver.Workload{Target: st.Target, Service: s.Name}, s.Run); err != nil {
			return fmt.Errorf("service %s can't run on %s as described: %w", s.Name, st.Target, err)
		}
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

// names lists what the services are called, in order.
func names(services []Service) []string {
	out := make([]string, len(services))
	for i, s := range services {
		out[i] = s.Name
	}
	return out
}

// stages names the stages of the service's path, in order.
func (s Service) stages() []string {
	names := make([]string, len(s.Path))
	for i, st := range s.Path {
		names[i] = st.Name
	}
	return names
}
