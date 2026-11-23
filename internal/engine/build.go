package engine

import (
	"context"
	"fmt"
	"io"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/Jenish-1235/ras/internal/policy"
	"github.com/Jenish-1235/ras/pkg/driver"
)

// PushVersion records a build. A service that releases on push starts a
// release right away.
//
// A version that carries an artifact is uploaded, here, to every target that
// already runs the service: uploading serves it to nobody, and a build a
// target won't take should fail the pipeline, not a release an hour later.
// A target with nothing live gets the build when its stage starts.
func (e *Engine) PushVersion(ctx context.Context, actor policy.Actor, v Version, now time.Time) (*Release, error) {
	v.Refs, v.Env = nil, nil // RAS's own to set, never a caller's
	return e.admit(ctx, actor, policy.VersionPush, v, "", now)
}

// Drill releases a deliberately broken copy of the build that is running, to
// prove the path's checks catch it. The copy is the same build with the
// service's drill settings overridden, so no pipeline is involved.
func (e *Engine) Drill(ctx context.Context, actor policy.Actor, service, reason string, now time.Time) (*Release, error) {
	e.mu.Lock()
	v, err := e.drillBuild(service)
	e.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return e.admit(ctx, actor, policy.Drill, v, reason, now)
}

// settled checks a version's environment: that each entry is one thing,
// and that every address it asks for can be given on every stage of the
// path. A release must never find out at production that a stage has no
// database to point it at.
func (e *Engine) settled(svc Service, v Version) error {
	switch {
	case len(v.Settings) > maxSettings:
		return invalid("A version has at most %d settings.", maxSettings)
	case len(v.Command) > maxCommand || slices.ContainsFunc(v.Command, func(word string) bool { return len(word) > maxValue }):
		return invalid("A version's command has at most %d words.", maxCommand)
	case v.Data != "" && (!path.IsAbs(v.Data) || path.Clean(v.Data) != v.Data || len(v.Data) > maxRef):
		return invalid("A version's data is a folder inside its container, written in full, such as /data.")
	}
	if len(v.Needs) > maxSettings || (v.Alias != "" && !shortName.MatchString(v.Alias)) {
		return invalid("A version names at most %d services it needs, and its alias is a short name such as db.", maxSettings)
	}
	for _, needed := range v.Needs {
		switch {
		case needed == v.Service:
			return invalid("%s can't need itself.", v.Service)
		case e.services[needed].Name == "":
			return invalid("%s needs %s, which isn't a service RAS has. Attach it first.", v.Service, needed)
		case e.reaches(needed, v.Service, map[string]bool{}):
			return invalid("%s needs %s, which in turn needs %s: neither could start first.", v.Service, needed, v.Service)
		}
	}
	// Two services of one project under one name would each get half of
	// what is meant for the other.
	if v.Alias != "" {
		for _, other := range e.inOrder() {
			versions := e.state.versions[other.Name]
			if other.Name != v.Service && e.owner(other.Name) == e.owner(v.Service) && len(versions) > 0 && versions[len(versions)-1].Alias == v.Alias {
				return invalid("%s is also what %s is known as. Two services of one project can't share a name.", v.Alias, other.Name)
			}
		}
	}
	if v.Listens != nil && v.Listens.named() {
		if v.Listens.Port == 0 {
			return invalid("%s is reached by its name, which leads to a port, and this version answers on none.", v.Service)
		}
		if err := e.wayInTaken(v.Service, svc.Path, v.Listens.name(v.Service), v.Listens.Internal); err != nil {
			return err
		}
	}
	// What one machine keeps for a service, several would each keep
	// differently. A stage that has several is known now, so the build is
	// refused now, not after the stages before it have switched.
	if what := v.keptOnOne(); what != "" {
		for _, st := range svc.Path {
			if n := e.machines(st.Target); n > 1 {
				return invalid("%s has %s, and %s has %d machines, which would each have their own. It can run where a stage has one machine.", v.Service, what, st.Name, n)
			}
		}
	}
	for _, s := range v.Settings {
		switch {
		case !settingName.MatchString(s.Name) || len(s.Value) > maxValue:
			return invalid("%q can't be a setting: it is named like an environment variable, and its value has at most %d characters.", s.Name, maxValue)
		case s.Value != "" && (s.From != "" || s.Secret != ""), s.From != "" && s.Secret != "":
			return invalid("The setting %s is one thing: a value, the address of something, or a secret.", s.Name)
		case s.As != "" && !written(s):
			return invalid("The setting %s says how its value is written, so it names an address with from and has %s once, or a secret and has %s once, on one line.", s.Name, driver.Placeholder, driver.SecretPlaceholder)
		case s.Secret != "" && !shortName.MatchString(s.Secret), s.Generate && s.Secret == "":
			return invalid("The setting %s names its secret in lower-case letters, digits and dashes, and only a secret can be made by the target.", s.Name)
		case s.From == "" || s.From == v.Service:
			continue // its own address needs nobody else: a test of itself asks for it
		}
		for _, st := range svc.Path {
			if _, provided := e.cfg.Provides[st.Target][s.From]; !provided && e.services[s.From].Port == 0 {
				return invalid("%s is the address of %s, which is neither a service RAS gave a port nor something %s provides. Attach it, or say where it is in the target's provides.", s.Name, s.From, st.Name)
			}
		}
		// Each waits for the other to be live before it starts, so
		// neither ever would.
		if e.reaches(s.From, v.Service, map[string]bool{}) {
			return invalid("%s takes the address of %s, which in turn needs %s: neither could start first.", v.Service, s.From, v.Service)
		}
	}
	return nil
}

// triable checks the load test a version asks for, so that none is taken
// that could never run: it has an address to ask, a pace and a length RAS
// keeps to, and every stage it names exists and can drive it.
func (e *Engine) triable(v Version, svc Service) error {
	t := v.Trial
	switch {
	case t == nil:
		return nil
	case v.Listens == nil || v.Listens.Port == 0:
		return invalid("A load test asks the service on its port, and this version answers on none.")
	case !strings.HasPrefix(t.Path, "/") || len(t.Path) > maxHealth || t.Rate < 1 || t.Rate > maxTrialRate || t.Seconds < minTrialSeconds || t.Seconds > maxTrialSeconds:
		return invalid("A load test asks a path such as /healthz, between 1 and %d times a second, for between %d seconds and %d minutes.", maxTrialRate, minTrialSeconds, maxTrialSeconds/60)
	case len(t.On) == 0, t.Slower != nil && (*t.Slower < 0 || *t.Slower > 1000), t.Errors != nil && (*t.Errors < 0 || *t.Errors > 100):
		return invalid("A load test names the stages that run it, how many percent slower the new version may be, and how many percent of requests may fail.")
	}
	for _, stage := range t.On {
		i := slices.IndexFunc(svc.Path, func(st StageSpec) bool { return st.Name == stage })
		if i < 0 {
			return invalid("The load test runs on %s, which isn't a stage %s goes through.", stage, svc.Name)
		}
		if _, tries := e.cfg.Drivers[svc.Path[i].Target].(driver.Trier); !tries {
			return invalid("%s can't drive a load test.", capitalize(stage))
		}
	}
	return nil
}

// scheduled checks a job that runs every so often, so that none is taken
// that could never run: it has its part, a pace RAS keeps, and every stage
// it runs on can run jobs.
func scheduled(job Job, v Version, svc Service, runsJobs func(target string) bool) error {
	switch {
	case job.Every == 0:
		return nil
	case job.Every < minEvery || job.Every > maxEvery || job.After || !shortName.MatchString(job.Name):
		return invalid("The %s job runs on a schedule: a short name, its runs between a minute and 30 days apart, and no moment of a release.", job.Name)
	case v.Parts[job.Name] == "":
		return invalid("The %s job runs every %s, and this version came without a part named %s. Hand it over with the build: -part %s=IMAGE.", job.Name, time.Duration(job.Every)*time.Second, job.Name, job.Name)
	}
	for _, st := range svc.Path {
		if job.runsOn(st.Name) && !runsJobs(st.Target) {
			return invalid("%s can't run jobs, so the %s job can't run there.", capitalize(st.Name), job.Name)
		}
	}
	return nil
}

// written reports whether a setting's As can be followed: it is one line
// with the place of the address the setting names, or of its secret, once.
func written(s Setting) bool {
	place := driver.Placeholder
	if s.Secret != "" {
		place = driver.SecretPlaceholder
	}
	named := s.From != "" || s.Secret != ""
	return named && strings.Count(s.As, place) == 1 && len(s.As) <= maxValue && !strings.ContainsAny(s.As, "\r\n")
}

// keptOnOne says what ties a version to one machine, or "": data on that
// machine's disk, or a secret that machine makes for itself.
func (v Version) keptOnOne() string {
	switch {
	case v.Data != "":
		return "data on disk"
	case slices.ContainsFunc(v.Settings, func(s Setting) bool { return s.Generate }):
		return "a secret each machine makes for itself"
	}
	return ""
}

// machines is how many machines of a target are online, or 0 for a target
// that isn't made of machines.
func (e *Engine) machines(target string) int {
	inventory, ok := e.cfg.Drivers[target].(driver.Inventory)
	if !ok {
		return 0
	}
	online := 0
	for _, host := range inventory.Hosts() {
		if host.Online {
			online++
		}
	}
	return online
}

// reaches reports whether the newest version of from takes, directly or
// through others, the address of the service to. The caller holds mu.
func (e *Engine) reaches(from, to string, seen map[string]bool) bool {
	if from == to {
		return true
	}
	if seen[from] {
		return false
	}
	seen[from] = true
	versions := e.state.versions[from]
	if len(versions) == 0 {
		return false
	}
	newest := versions[len(versions)-1]
	for _, s := range newest.Settings {
		if s.From != "" && e.reaches(s.From, to, seen) {
			return true
		}
	}
	for _, needed := range newest.Needs {
		if e.reaches(needed, to, seen) {
			return true
		}
	}
	return false
}

// drillBuild describes the broken copy a drill of service would release.
func (e *Engine) drillBuild(service string) (Version, error) {
	svc, ok := e.services[service]
	if !ok {
		return Version{}, notFound("There's no service %q.", service)
	}
	if svc.Drill == nil || len(svc.Drill.Env) == 0 {
		return Version{}, invalid("%s doesn't say how to break a build. Give the service a drill with the settings to override, or push a broken build with -drill.", service)
	}
	stage := svc.plan(Version{Drill: true})[0]
	tag := e.state.live[driver.Workload{Target: stage.Target, Service: service}]
	running, _ := e.state.version(service, tag)
	if running.Artifact == "" {
		return Version{}, invalid("A drill reuses the build that is running on %s, and RAS doesn't hold it. Release through `ras release` once, then drill.", stage.Name)
	}
	drills := 1
	for _, v := range e.state.versions[service] {
		if v.Drill {
			drills++
		}
	}
	return Version{
		Service: service, Tag: fmt.Sprintf("%s-drill.%d", tag, drills), Commit: running.Commit,
		Artifact: running.Artifact, Parts: running.Parts, Env: svc.Drill.Env, Drill: true,
		Listens: running.Listens, Jobs: running.Jobs, Settings: running.Settings,
		Command: running.Command, Data: running.Data, Needs: running.Needs, Alias: running.Alias,
	}, nil
}

// admit checks a build, uploads it where that is harmless, records it and
// starts its release when the service releases on push or the build is a drill.
func (e *Engine) admit(ctx context.Context, actor policy.Actor, action policy.Action, v Version, reason string, now time.Time) (*Release, error) {
	e.mu.Lock()
	targets, err := e.admissible(actor, action, v, reason, now)
	e.mu.Unlock()
	if err != nil {
		return nil, err
	}

	// Uploads can take seconds, so they run without the lock. Nothing is
	// recorded until they have all worked.
	refs := map[string]string{}
	for _, target := range targets {
		ref, err := e.prepare(ctx, v, target)
		if err != nil {
			return nil, invalid("%s wouldn't take the build: %v.", target, err)
		}
		refs[target] = ref
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	if _, exists := e.state.version(v.Service, v.Tag); exists {
		return nil, invalid("%s %s was already pushed. Versions never change; push a new tag.", v.Service, v.Tag)
	}
	if len(refs) > 0 {
		v.Refs = refs
	}
	v.PushedAt, v.PushedBy = now, actor.ID
	summary := fmt.Sprintf("%s pushed %s %s.", actor.Name, v.Service, v.Tag)
	if v.Artifact != "" {
		summary = fmt.Sprintf("%s handed RAS %s %s.", actor.Name, v.Service, v.Tag)
	}
	if err := e.emit(now, evVersionPushed, actor.ID, v.Service, "", summary, payload{Version: &v}); err != nil {
		return nil, err
	}
	svc := e.services[v.Service]
	if (svc.ReleaseOn != "push" || v.OnRequest) && !v.Drill {
		return nil, nil
	}
	return e.start(actor, svc, v, reason, now)
}

// admissible reports whether a build may be recorded and, if so, the targets
// it should be uploaded to before it is. The caller holds the lock.
func (e *Engine) admissible(actor policy.Actor, action policy.Action, v Version, reason string, now time.Time) ([]string, error) {
	svc, ok := e.services[v.Service]
	if !ok {
		return nil, notFound("There's no service %q.", v.Service)
	}
	if err := e.allow(actor, action, v.Service, reason, now); err != nil {
		return nil, err
	}
	if v.Tag == "" || len(v.Tag) > maxTag || len(v.Ref) > maxRef || len(v.Digest) > 128 || len(v.Commit) > 64 || len(v.Artifact) > 64 || len(reason) > maxReason {
		return nil, invalid("A version needs a tag of at most %d characters.", maxTag)
	}
	if _, exists := e.state.version(v.Service, v.Tag); exists {
		return nil, invalid("%s %s was already pushed. Versions never change; push a new tag.", v.Service, v.Tag)
	}
	if err := e.wellFormed(v, svc); err != nil {
		return nil, err
	}
	// A release must never find out at a stage that it can't run one of its jobs.
	for _, st := range svc.plan(v) {
		for _, step := range st.Steps {
			switch {
			case !step.isJob() || step.isTrial():
			case !shortName.MatchString(step.Run):
				return nil, invalid("%q can't be a job's name.", step.Run)
			case v.Parts[step.Run] == "":
				return nil, invalid("%s runs the %s job, and this version came without a part named %s. Hand it over with the build: -part %s=IMAGE.", capitalize(st.Name), step.Run, step.Run, step.Run)
			case !e.runsJobs(st.Target):
				return nil, invalid("%s can't run jobs, so the %s job can't run there.", capitalize(st.Name), step.Run)
			}
		}
	}
	if v.Artifact != "" && (e.cfg.Builds == nil || !e.cfg.Builds.Has(v.Artifact)) {
		return nil, invalid("RAS doesn't hold that build. Upload it first; `ras release` does both.")
	}

	if v.Drill {
		// A drill takes over a stage for a minute or two. Doing that under a
		// real release would replace it, and the real release must win.
		for _, r := range e.state.releases {
			if r.Service == svc.Name && r.isActive() {
				return nil, invalid("%s %s is being released. Drill when it has finished.", svc.Name, r.Version.Tag)
			}
		}
	}

	var targets []string
	for _, st := range svc.plan(v) {
		running := e.state.live[driver.Workload{Target: st.Target, Service: svc.Name}] != ""
		if v.Drill && !running {
			return nil, invalid("A drill needs a version already running on %s to fall back to.", st.Name)
		}
		_, uploads := e.cfg.Drivers[st.Target].(driver.Preparer)
		if v.Artifact != "" && running && uploads && !slices.Contains(targets, st.Target) {
			targets = append(targets, st.Target)
		}
	}
	return targets, nil
}

// wellFormed reports a version whose contents its service can't run: a
// job with a name that isn't one or nowhere to run, a schedule out of
// bounds, a load test no stage can give, a port or health path that isn't
// one, or settings that can't be met. A pushed version and an adopted one
// are both held to it, so nothing recorded can stop the engine later. The
// caller holds mu.
func (e *Engine) wellFormed(v Version, svc Service) error {
	if len(v.Parts) > maxParts || len(v.Jobs) > maxParts {
		return invalid("A version has at most %d parts.", maxParts)
	}
	for _, job := range v.Jobs {
		// The name is a step's and a container's: "load test", RAS's own
		// step, is not one.
		if !shortName.MatchString(job.Name) {
			return invalid("%q can't be a job's name. Use lower-case letters, digits and dashes.", job.Name)
		}
		if len(job.Command) > maxCommand || slices.ContainsFunc(job.Command, func(word string) bool { return len(word) > maxValue }) {
			return invalid("The %s job's command has at most %d words.", job.Name, maxCommand)
		}
		// A job on a stage the path doesn't have would never run, and
		// nobody would be told.
		for _, stage := range job.On {
			if !slices.ContainsFunc(svc.Path, func(st StageSpec) bool { return st.Name == stage }) {
				return invalid("The %s job runs on %s, which isn't a stage %s goes through.", job.Name, stage, svc.Name)
			}
		}
		if err := scheduled(job, v, svc, e.runsJobs); err != nil {
			return err
		}
	}
	if err := e.triable(v, svc); err != nil {
		return err
	}
	if l := v.Listens; l != nil && (l.Port < 0 || l.Port > 65535 || len(l.Health) > maxHealth || (l.Health != "" && (l.Port == 0 || !strings.HasPrefix(l.Health, "/")))) {
		return invalid("A version's port is one a program can listen on, and its health is a path on that port, such as /healthz.")
	}
	if l := v.Listens; l != nil && l.Expect != "" && (l.Health == "" || len(l.Expect) > maxHealth) {
		return invalid("A text to expect goes with a health path, and is short.")
	}
	if err := e.settled(svc, v); err != nil {
		return err
	}
	for name, ref := range v.Parts {
		if name == "" || len(name) > maxTag || ref == "" || len(ref) > maxRef {
			return invalid("Each part of a version needs a name of at most %d characters and what it is.", maxTag)
		}
	}
	return nil
}

// prepare uploads a version's build to one target and returns the target's
// name for it. It touches no engine state, so it runs without the lock.
func (e *Engine) prepare(ctx context.Context, v Version, target string) (string, error) {
	preparer, uploads := e.cfg.Drivers[target].(driver.Preparer)
	if !uploads {
		return "", fmt.Errorf("%s takes no uploads", target)
	}
	build := driver.Artifact{SHA256: v.Artifact, Open: func() (io.ReadCloser, error) { return e.cfg.Builds.Open(v.Artifact) }}
	workload := driver.Workload{Target: target, Service: v.Service}
	return preparer.Prepare(ctx, workload, build, driver.Options{Tag: v.Tag, Env: v.Env})
}

// Format is the kind of build a service's targets take, so the command line
// knows how to pack one. Targets that take any build don't count.
func (e *Engine) Format(service string) (string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	svc, ok := e.services[service]
	if !ok {
		return "", notFound("There's no service %q.", service)
	}
	format := ""
	for _, st := range svc.Path {
		switch f := e.cfg.Formats[st.Target]; {
		case f == "" || f == format:
		case format == "":
			format = f
		default:
			return "", invalid("%s runs on targets that take different kinds of build (%s and %s). Give each its own service.", service, format, f)
		}
	}
	if format == "" {
		format = "archive"
	}
	return format, nil
}

// AllowUpload reports whether actor may hand RAS a build for a service.
func (e *Engine) AllowUpload(actor policy.Actor, service string, now time.Time) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if _, ok := e.services[service]; !ok {
		return notFound("There's no service %q.", service)
	}
	return e.allow(actor, policy.VersionPush, service, "", now)
}

// Review records what someone who looked at a release thinks of it. An
// objection pauses the release for a person: a reviewer can make a release
// safer, never faster.
func (e *Engine) Review(actor policy.Actor, id string, ok bool, note string, now time.Time) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	r, _, _, err := e.waiting(actor, policy.Review, id, note, now)
	if err != nil {
		return err
	}
	if note == "" {
		return invalid("Say what you found. It's shown to whoever approves.")
	}
	if r.Status != Progressing && r.Status != Paused {
		return invalid("Only a release under way can be reviewed. %s is %s.", id, r.Status)
	}
	summary := fmt.Sprintf("%s reviewed %s %s and has no objection: %s", actor.Name, r.Service, r.Version.Tag, note)
	if !ok {
		summary = fmt.Sprintf("%s objected to %s %s: %s", actor.Name, r.Service, r.Version.Tag, note)
	}
	if err := e.emit(now, evReviewed, actor.ID, r.Service, id, summary, payload{Go: ok, Note: note}); err != nil {
		return err
	}
	if ok || r.Status != Progressing {
		return nil
	}
	cause := sentence(fmt.Sprintf("Paused: %s objected", actor.Name), note) + " A person decides: resume or roll back."
	return e.emit(now, evPaused, actor.ID, r.Service, id, cause, payload{Cause: cause})
}

// wayInTaken refuses a service reached by name a name another service
// holds on a stage they share. A machine has one port 80: under a domain
// each service has a name of its own there; without one, a stage has one
// way in, and two services answering there would take it from each other.
// An internal service also needs each stage to have a domain and to name
// its edge, or nothing keeps it from the internet.
func (e *Engine) wayInTaken(service string, path []StageSpec, mine string, internal bool) error {
	for _, st := range path {
		if internal && (e.cfg.Domains[st.Target] == "" || !e.cfg.Edged[st.Target]) {
			return invalid("%s is internal, and %s can't keep it inside: its target needs a domain, for its name, and an edge, the address its public way in comes from.", service, st.Name)
		}
	}
	for _, other := range e.inOrder() {
		versions := e.state.versions[other.Name]
		if other.Name == service || e.state.retired[other.Name] || len(versions) == 0 || versions[len(versions)-1].Listens == nil || !versions[len(versions)-1].Listens.named() {
			continue
		}
		theirs := versions[len(versions)-1].Listens.name(other.Name)
		for _, st := range path {
			domain := e.cfg.Domains[st.Target]
			switch {
			case !slices.ContainsFunc(other.Path, func(o StageSpec) bool { return o.Target == st.Target }):
			case domain == "":
				return invalid("%s is the way in from outside on %s already, and a stage without a domain has one. Give the stage's target a domain, so each public service is reached by its own name, or take public off one of them.", other.Name, st.Name)
			case theirs == mine:
				return invalid("%s.%s is %s's already on %s. Give one of them another name under listens.host.", mine, domain, other.Name, st.Name)
			}
		}
	}
	return nil
}
