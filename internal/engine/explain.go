package engine

import (
	"fmt"
	"strings"
	"time"

	"github.com/Jenish-1235/ras/internal/gates"
)

// Explanation is a release's state in one sentence: what it is doing, why,
// and what happens next. Every surface reads this same sentence, so no two
// of them can tell different stories.
type Explanation struct {
	Sentence string    `json:"sentence"`
	Brief    string    `json:"brief,omitempty"` // the sentence without the numbers, for a screen that draws them
	Needs    string    `json:"needs,omitempty"` // what it can't go on without: "approval" from a person, "resume", or a "dependency" that isn't live
	NextAt   time.Time `json:"nextAt,omitzero"` // when it will next move without anyone
}

func (e *Engine) explain(s *state, r *Release, now time.Time) Explanation {
	// What the last tick saw only describes the present, not a replayed past.
	latest, trouble := e.latest[r.ID], e.trouble[r.ID]
	if s != e.state {
		latest, trouble = nil, ""
	}
	tag := r.Version.Tag
	switch r.Status {
	case Completed:
		lasted := took(r.FinishedAt.Sub(r.StartedAt))
		return Explanation{Sentence: fmt.Sprintf("%s is live on every stage. It took %s.", tag, lasted), Brief: fmt.Sprintf("Live on every stage. It took %s.", lasted)}
	case Superseded:
		return Explanation{Sentence: fmt.Sprintf("Replaced by %s before it finished.", r.SupersededBy)}
	case RolledBack:
		return Explanation{Sentence: strings.TrimSpace(r.Cause + " Every stage it touched is back on the version before.")}
	case RollingBack:
		if trouble != "" {
			return Explanation{Sentence: trouble}
		}
		return Explanation{Sentence: strings.TrimSpace("Rolling back. " + r.Cause)}
	case Paused:
		return Explanation{Sentence: r.Cause, Needs: "resume"}
	}

	i := r.current()
	if i < 0 {
		return Explanation{Sentence: "Finishing."}
	}
	st := r.Stages[i]
	if st.Status == StagePending {
		if needed := e.awaits(s, r, st.Target); needed != "" {
			return Explanation{Sentence: fmt.Sprintf("Waiting for %s to be live on %s: %s needs it.", needed, st.Name, r.Service), Needs: "dependency"}
		}
		return explainGate(s, r, i, now)
	}

	step := st.Steps[st.Step]
	switch {
	case trouble != "" && (step.isJob() || !st.Applied):
		return Explanation{Sentence: trouble}
	case step.isTrial():
		return Explanation{Sentence: fmt.Sprintf("Load testing %s on %s.", r.Version.Tag, st.Name)}
	case step.isJob():
		return Explanation{Sentence: fmt.Sprintf("Running the %s job on %s.", step.Run, st.Name)}
	case !st.Applied:
		return Explanation{Sentence: fmt.Sprintf("Moving %s to %d%%.", st.Name, step.Weight)}
	}

	next := fmt.Sprintf("Then %s is done.", st.Name)
	if st.Step < len(st.Steps)-1 {
		next = fmt.Sprintf("Then %d%%.", st.Steps[st.Step+1].Weight)
		if job := st.Steps[st.Step+1]; job.isTrial() {
			next = "Then the load test."
		} else if job.isJob() {
			next = fmt.Sprintf("Then the %s job.", job.Run)
		}
	}
	numbers := reading(latest)
	elapsed := now.Sub(st.Since)
	if left := step.hold() - elapsed; left > 0 {
		nextAt := st.Since.Add(step.hold())
		if elapsed < step.hold()/4 {
			nextAt = st.Since.Add(step.hold() / 4)
		}
		return Explanation{
			Sentence: fmt.Sprintf("Holding %s at %d%% for %s more.%s %s", st.Name, step.Weight, clock(left), numbers, next),
			Brief:    fmt.Sprintf("Holding %s at %d%%. %s", st.Name, step.Weight, next),
			NextAt:   nextAt,
		}
	}
	if trouble != "" {
		return Explanation{Sentence: trouble}
	}
	// The hold is over. With nothing to check, the next tick moves on; with
	// checks, it moves on once there is the traffic to trust them.
	if len(st.Checks) == 0 {
		return Explanation{Sentence: fmt.Sprintf("%s held at %d%%. Moving on.", capitalize(st.Name), step.Weight)}
	}
	return Explanation{Sentence: fmt.Sprintf("Waiting for traffic on %s: too few requests at %d%% to judge it yet.%s", st.Name, step.Weight, numbers)}
}

// explainGate says what a stage that hasn't started is waiting for.
func explainGate(s *state, r *Release, i int, now time.Time) Explanation {
	st := r.Stages[i]
	for _, other := range s.releases {
		if other.Service == r.Service && other.Status == RollingBack {
			return Explanation{Sentence: fmt.Sprintf("Waiting for %s to finish rolling back.", other.Version.Tag)}
		}
	}
	if left := soakLeft(r, i, now); left > 0 {
		return Explanation{
			Sentence: fmt.Sprintf("Soaking: %s starts in %s, once %s has run %s for a while.", st.Name, clock(left), r.Stages[i-1].Name, r.Version.Tag),
			NextAt:   now.Add(left),
		}
	}
	if st.Approval && st.ApprovedBy == "" {
		return Explanation{Sentence: fmt.Sprintf("Ready for %s. Waiting for a person to approve.", st.Name), Needs: "approval"}
	}
	return Explanation{Sentence: fmt.Sprintf("Starting %s.", st.Name)}
}

// reading turns in-flight check numbers into a short clause.
func reading(results []gates.Result) string {
	if len(results) == 0 {
		return ""
	}
	parts := make([]string, len(results))
	for i, r := range results {
		parts[i] = fmt.Sprintf("%s %s", capitalize(gates.Label(r.Metric)), gates.Format(r.Metric, r.Candidate))
		if !r.NoLimit {
			parts[i] += fmt.Sprintf(" (limit %s)", gates.Format(r.Metric, r.Limit))
		}
	}
	return " " + strings.Join(parts, ", ") + "."
}

// clock writes a short wait as m:ss and a long one in hours and minutes.
func clock(d time.Duration) string {
	d = d.Round(time.Second)
	if d < time.Hour {
		return fmt.Sprintf("%d:%02d", int(d.Minutes()), int(d.Seconds())%60)
	}
	return fmt.Sprintf("%d h %02d min", int(d.Hours()), int(d.Minutes())%60)
}

// took writes how long something lasted.
func took(d time.Duration) string {
	d = d.Round(time.Second)
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%d s", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%d min %d s", int(d.Minutes()), int(d.Seconds())%60)
	}
	return fmt.Sprintf("%d h %d min", int(d.Hours()), int(d.Minutes())%60)
}
