package engine

import "time"

// StepState is where one step of a release stands.
type StepState string

const (
	StepDone    StepState = "done"
	StepNow     StepState = "now"     // the release is on it
	StepNext    StepState = "next"    // not reached yet
	StepFailed  StepState = "failed"  // it ended the release
	StepStopped StepState = "stopped" // the release was taken back while it was on it
	StepSkipped StepState = "skipped" // never reached, and won't be
)

// StepView is one step of a stage as a person follows it: what it is, where
// it stands, and how long it took once it has ended.
type StepView struct {
	Run     string    `json:"run,omitempty"`    // a job's name; a traffic step has none
	Weight  int       `json:"weight,omitempty"` // the share of traffic a traffic step moves to
	State   StepState `json:"state"`
	EndedAt time.Time `json:"endedAt,omitzero"`
	Seconds int       `json:"seconds,omitempty"`
}

// sheet lists the steps of every stage of a release, in order, each with
// its state. It is the release as a sequence, for a surface to show.
func sheet(r *Release) [][]StepView {
	stages := make([][]StepView, len(r.Stages))
	for i := range r.Stages {
		st := &r.Stages[i]
		steps := make([]StepView, len(st.Steps))
		for j, step := range st.Steps {
			steps[j] = StepView{Run: step.Run, Weight: step.Weight, State: stepState(r, st, j)}
			if j < len(st.Passed) {
				began := st.StartedAt
				if j > 0 {
					began = st.Passed[j-1]
				}
				steps[j].EndedAt, steps[j].Seconds = st.Passed[j], int(st.Passed[j].Sub(began).Round(time.Second).Seconds())
			}
		}
		stages[i] = steps
	}
	return stages
}

// stepState tells where step j of a stage stands from the stage's own
// state and how the release ended.
func stepState(r *Release, st *Stage, j int) StepState {
	switch st.Status {
	case StageCompleted:
		return StepDone
	case StagePending:
		return StepNext
	case StageHalted:
		return StepSkipped
	}
	// A stage that was finished and then taken back did all its steps: the
	// release ended somewhere later.
	if st.Status == StageRolledBack && !st.CompletedAt.IsZero() {
		return StepDone
	}
	switch {
	case j < st.Step:
		return StepDone
	case j > st.Step && st.Status == StageRolledBack:
		return StepSkipped
	case j > st.Step:
		return StepNext
	case st.Status != StageRolledBack:
		return StepNow
	case r.ByCheck:
		return StepFailed
	}
	return StepStopped
}
