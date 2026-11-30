package engine

import (
	"encoding/json"
	"slices"

	"github.com/Jenish-1235/ras/internal/gates"
	"github.com/Jenish-1235/ras/internal/ledger"
	"github.com/Jenish-1235/ras/internal/policy"
	"github.com/Jenish-1235/ras/pkg/driver"
)

// The events the engine writes. State changes only in apply, one case each.
const (
	evVersionPushed   = "version.pushed"
	evAdopted         = "version.adopted"
	evRetired         = "service.retired"
	evAttached        = "service.attached"
	evHostInvited     = "host.invited"
	evHostJoined      = "host.joined"
	evPrepared        = "version.prepared"
	evReviewed        = "release.reviewed"
	evReleaseStarted  = "release.started"
	evGateWaiting     = "gate.waiting"
	evGateApproved    = "gate.approved"
	evWaitSkipped     = "wait.skipped"
	evStageStarted    = "stage.started"
	evStepApplied     = "step.applied"
	evStepPassed      = "step.passed"
	evStepFailed      = "step.failed"
	evPaused          = "release.paused"
	evResumed         = "release.resumed"
	evRollbackStarted = "release.rollback_started"
	evSuperseded      = "release.superseded"
	evStageReverted   = "stage.reverted"
	evRolledBack      = "release.rolled_back"
	evCompleted       = "release.completed"
	evGrantCreated    = "grant.created"
	evGrantRevoked    = "grant.revoked"
	evJobStarted      = "job.started"
	evJobRan          = "job.ran"
	evJobFailed       = "job.failed"
	evRollbackStuck   = "release.rollback_stuck"
	evJobStuck        = "job.stuck"
	evDenied          = "action.denied"
)

// payload is the structured detail of an event. Each event uses a few fields.
type payload struct {
	Version  *Version       `json:"version,omitempty"`
	Attached *Service       `json:"attached,omitempty"` // a service as it was attached, before its gaps were filled
	Invite   *Invite        `json:"invite,omitempty"`   // a machine's one-time permission to join
	Machine  *Machine       `json:"machine,omitempty"`  // a machine that joined, and the hash of the code it used
	Code     string         `json:"code,omitempty"`     // the SHA-256 of a join code that was used
	Release  *Release       `json:"release,omitempty"`
	Grant    *policy.Grant  `json:"grant,omitempty"`
	GrantID  string         `json:"grantId,omitempty"`
	Stage    int            `json:"stage,omitempty"`
	Previous string         `json:"previous,omitempty"`
	Targets  []string       `json:"targets,omitempty"`
	Target   string         `json:"target,omitempty"`
	Tag      string         `json:"tag,omitempty"`
	Ref      string         `json:"ref,omitempty"`
	Go       bool           `json:"go,omitempty"`
	Note     string         `json:"note,omitempty"`
	Checks   []gates.Result `json:"checks,omitempty"`
	Baseline *driver.Sample `json:"baseline,omitempty"`
	Cause    string         `json:"cause,omitempty"`
	ByCheck  bool           `json:"byCheck,omitempty"`
	Missed   bool           `json:"missed,omitempty"`
	Stopped  bool           `json:"stopped,omitempty"` // a reverted stage whose target now runs nothing
	Said     string         `json:"said,omitempty"`    // what the target or a job said when it failed
	By       string         `json:"by,omitempty"`
	Action   policy.Action  `json:"action,omitempty"`
	Trial    *TrialRun      `json:"trial,omitempty"` // a load test that ended
	Job      string         `json:"job,omitempty"`   // a scheduled job that ran
	Slot     int64          `json:"slot,omitempty"`  // which of its runs: the time it was due, counted in its intervals
}

// state is everything the engine knows, rebuilt from the ledger.
type state struct {
	attached []Service            // the services attached while RAS ran, as they were given, in the order they first came
	invites  []Invite             // permissions to join that were not used yet
	machines []Machine            // the machines that joined while RAS ran
	versions map[string][]Version // by service, oldest first
	releases []*Release           // oldest first
	live     map[driver.Workload]string
	grants   []policy.Grant
	proof    map[string]Proof      // by service
	acted    map[string]int        // changes made, by actor
	denied   map[string]int        // requests refused, by actor
	ran      map[due]int64         // the last run of each scheduled job that ended, well or not
	started  map[due]int64         // the run of each scheduled job that started and hasn't ended
	trials   map[string][]TrialRun // by service: every load test that ended, oldest first
	retired  map[string]bool       // services retired, with nothing of them left running, and not attached, built or released since
}

// due names a scheduled job of a service on one target.
type due struct {
	driver.Workload
	Job string
}

func newState() *state {
	return &state{
		versions: map[string][]Version{},
		live:     map[driver.Workload]string{},
		proof:    map[string]Proof{},
		acted:    map[string]int{},
		denied:   map[string]int{},
		ran:      map[due]int64{},
		started:  map[due]int64{},
		trials:   map[string][]TrialRun{},
		retired:  map[string]bool{},
	}
}

// fold replays events into a fresh state.
func fold(events []ledger.Event) (*state, error) {
	s := newState()
	for _, e := range events {
		if err := s.apply(e); err != nil {
			return nil, err
		}
	}
	return s, nil
}

func (s *state) release(id string) *Release {
	for _, r := range s.releases {
		if r.ID == id {
			return r
		}
	}
	return nil
}

func (s *state) version(service, tag string) (Version, bool) {
	for _, v := range s.versions[service] {
		if v.Tag == tag {
			return v, true
		}
	}
	return Version{}, false
}

// apply is the only place state changes.
func (s *state) apply(e ledger.Event) error {
	var p payload
	if len(e.Data) > 0 {
		if err := json.Unmarshal(e.Data, &p); err != nil {
			return err
		}
	}
	if e.Type == evDenied {
		s.denied[e.Actor]++
		return nil
	}
	s.acted[e.Actor]++

	switch e.Type {
	case evVersionPushed:
		s.versions[e.Service] = append(s.versions[e.Service], *p.Version)
		delete(s.retired, e.Service)
		return nil
	case evAdopted:
		s.versions[e.Service] = append(s.versions[e.Service], *p.Version)
		delete(s.retired, e.Service)
		for _, target := range p.Targets {
			s.live[driver.Workload{Target: target, Service: e.Service}] = p.Version.Tag
		}
		return nil
	case evAttached:
		delete(s.retired, p.Attached.Name)
		if i := slices.IndexFunc(s.attached, func(a Service) bool { return a.Name == p.Attached.Name }); i >= 0 {
			s.attached[i] = *p.Attached
			return nil
		}
		s.attached = append(s.attached, *p.Attached)
		return nil
	case evJobStarted:
		s.started[due{driver.Workload{Target: p.Target, Service: e.Service}, p.Job}] = p.Slot
	case evJobRan, evJobFailed:
		key := due{driver.Workload{Target: p.Target, Service: e.Service}, p.Job}
		s.ran[key] = p.Slot
		if s.started[key] <= p.Slot {
			delete(s.started, key)
		}
		return nil
	case evHostInvited:
		s.invites = append(s.invites, *p.Invite)
		return nil
	case evHostJoined:
		s.invites = slices.DeleteFunc(s.invites, func(i Invite) bool { return i.CodeSHA256 == p.Code })
		s.machines = append(s.machines, *p.Machine)
		return nil
	case evRetired:
		for _, target := range p.Targets {
			delete(s.live, driver.Workload{Target: target, Service: e.Service})
		}
		// A target that kept running it, or one it couldn't be told about,
		// still holds it.
		s.retired[e.Service] = true
		for w := range s.live {
			if w.Service == e.Service {
				delete(s.retired, e.Service)
			}
		}
		return nil
	case evPrepared:
		versions := s.versions[e.Service]
		for i := range versions {
			if versions[i].Tag != p.Tag {
				continue
			}
			// Each version owns its map: a drill build is a copy of another.
			refs := map[string]string{p.Target: p.Ref}
			for target, ref := range versions[i].Refs {
				if target != p.Target {
					refs[target] = ref
				}
			}
			versions[i].Refs = refs
		}
		return nil
	case evReleaseStarted:
		s.releases = append(s.releases, p.Release)
		delete(s.retired, e.Service)
		return nil
	case evGrantCreated:
		s.grants = append(s.grants, *p.Grant)
		return nil
	case evGrantRevoked:
		s.grants = slices.DeleteFunc(s.grants, func(g policy.Grant) bool { return g.ID == p.GrantID })
		return nil
	}

	r := s.release(e.Release)
	if r == nil {
		return nil
	}
	var st *Stage
	if p.Stage < len(r.Stages) {
		st = &r.Stages[p.Stage]
	}
	workload := driver.Workload{Service: r.Service}
	if st != nil {
		workload.Target = st.Target
	}

	switch e.Type {
	case evReviewed:
		r.Reviews = append(r.Reviews, Review{By: e.Actor, Go: p.Go, Note: p.Note, At: e.At})
	case evGateWaiting:
		st.AskedAt = e.At
	case evGateApproved:
		st.ApprovedBy = e.Actor
	case evWaitSkipped:
		if st.Status == StagePending {
			st.SoakSkipped = true
		} else {
			st.HoldSkipped = true
		}
	case evStageStarted:
		st.Status, st.Previous, st.Step, st.Baseline = StageProgressing, p.Previous, 0, p.Baseline
		st.StartedAt, st.Passed = e.At, nil
		if p.Previous == "" {
			// Nothing to compare with or fall back to: a first deploy goes
			// straight to 100%. Its jobs still run, each in its place.
			st.Steps = withoutPartialShifts(st.Steps)
		}
	case evStepApplied:
		st.Applied, st.Since, st.HoldSkipped = true, e.At, false
	case evStepFailed:
		st.Results = p.Checks
		if p.Trial != nil {
			st.Trial, s.trials[r.Service] = p.Trial, append(s.trials[r.Service], *p.Trial)
		}
	case evStepPassed:
		if p.Trial != nil {
			st.Trial, s.trials[r.Service] = p.Trial, append(s.trials[r.Service], *p.Trial)
		} else {
			st.Results = p.Checks
		}
		st.Passed = append(st.Passed, e.At)
		if p.Baseline != nil {
			st.Baseline = p.Baseline
		}
		if st.Step < len(st.Steps)-1 {
			st.Step++
			st.Applied = false
			break
		}
		st.Status, st.CompletedAt = StageCompleted, e.At
		s.live[workload] = r.Version.Tag
	case evPaused:
		r.Status, r.Cause = Paused, p.Cause
	case evResumed:
		r.Status, r.Cause = Progressing, ""
	case evRollbackStarted:
		r.Status, r.Cause, r.Said, r.ByCheck, r.Missed = RollingBack, p.Cause, p.Said, p.ByCheck, p.Missed
	case evSuperseded:
		r.Status, r.SupersededBy = RollingBack, p.By
	case evStageReverted:
		st.Status = StageRolledBack
		switch {
		case st.Previous != "":
			s.live[workload] = st.Previous
		case p.Stopped:
			// A first version that failed and was stopped is not live. Events
			// from before stopping existed don't say so, and mean what they
			// meant: the version stayed.
			delete(s.live, workload)
		}
	case evRolledBack:
		r.Status, r.FinishedAt = RolledBack, e.At
		if r.SupersededBy != "" {
			r.Status = Superseded
		}
		for i := range r.Stages {
			if r.Stages[i].Status == StagePending {
				r.Stages[i].Status = StageHalted
			}
		}
		// A drill proves something only when it ran its course: the checks
		// caught it, or they let it through. One that a person stopped, or that
		// made way for a real release, says nothing about the path.
		if r.Drill && r.SupersededBy == "" && (r.ByCheck || r.Missed) {
			s.proof[r.Service] = Proof{At: e.At, Release: r.ID, Caught: r.ByCheck}
		}
	case evCompleted:
		r.Status, r.FinishedAt = Completed, e.At
	}
	return nil
}

// withoutPartialShifts returns steps with every traffic step but the last
// one, the move to 100%, taken out. Jobs stay where they were.
func withoutPartialShifts(steps []Step) []Step {
	last := len(steps) - 1
	for last >= 0 && steps[last].isJob() {
		last--
	}
	var kept []Step
	for i, step := range steps {
		if step.isJob() || i == last {
			kept = append(kept, step)
		}
	}
	return kept
}

// weight is the share of traffic the new version has on the stage right
// now: the last weight it was moved to, whatever step it is on since.
func (st *Stage) weight() int {
	for i := min(st.Step, len(st.Steps)-1); i >= 0; i-- {
		if step := st.Steps[i]; !step.isJob() && (i < st.Step || st.Applied) {
			return step.Weight
		}
	}
	return 0
}
