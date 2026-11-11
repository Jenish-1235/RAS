package engine

import (
	"context"
	"fmt"
	"time"

	"github.com/Jenish-1235/ras/first-attempt/pkg/driver"
)

// Objective is what a service promises its users.
type Objective struct {
	Availability float64 `json:"availability"`         // percent of requests that must succeed, such as 99.9
	P95Ms        float64 `json:"p95Ms,omitempty"`      // p95 latency to stay under, in milliseconds
	WindowDays   int     `json:"windowDays,omitempty"` // how far back the promise is measured; 30 when left out
}

// The states a service can be in against its promise.
const (
	Healthy = "healthy" // inside its promise, or it made none
	Burning = "burning" // inside its promise, but using the budget far too fast
	Slow    = "slow"    // slower than it promised
	Spent   = "spent"   // it has failed more requests than its promise allows
	Quiet   = "quiet"   // no traffic to judge
)

// burnAlarm is how many times faster than sustainable the last hour may use
// the error budget. At ten times, a month's budget is gone in three days.
const burnAlarm = 10

// Health is how a service is doing where its users are: on the last stage of
// its path, across every version that served them.
type Health struct {
	At           time.Time `json:"at"`
	WindowHours  int       `json:"windowHours"`
	Requests     int64     `json:"requests"`
	Availability float64   `json:"availability"`         // percent of requests that succeeded
	P95          float64   `json:"p95"`                  // milliseconds
	BudgetLeft   *float64  `json:"budgetLeft,omitempty"` // percent of the error budget left; nil without an objective
	Burn         float64   `json:"burn,omitempty"`       // the last hour's use of the budget, in multiples of sustainable
	State        string    `json:"state"`
	Sentence     string    `json:"sentence"`
}

// Observe measures every service against its promise. The caller runs it on
// a timer. The readings aren't recorded: they are the target's own numbers
// and can be read again. What RAS decides because of them is recorded, with
// the release it changed.
func (e *Engine) Observe(ctx context.Context, now time.Time) {
	type watch struct {
		service  Service
		workload driver.Workload
		meter    driver.Meter
	}
	e.mu.Lock()
	var watches []watch
	for _, svc := range e.cfg.Services {
		last := svc.Path[len(svc.Path)-1]
		workload := driver.Workload{Target: last.Target, Service: svc.Name}
		if meter := e.cfg.Meters[last.Target]; meter != nil && e.state.live[workload] != "" {
			watches = append(watches, watch{svc, workload, meter})
		}
	}
	e.mu.Unlock()

	// Reading a target can take seconds, so it happens without the lock.
	readings := map[string]Health{}
	for _, w := range watches {
		window := 24 * time.Hour
		if w.service.SLO != nil {
			window = time.Duration(w.service.SLO.window()) * 24 * time.Hour
		}
		long, err := w.meter.Sample(ctx, w.workload, "", window)
		if err != nil {
			continue // keep the last reading; the next round tries again
		}
		hour, err := w.meter.Sample(ctx, w.workload, "", time.Hour)
		if err != nil {
			hour = driver.Sample{}
		}
		readings[w.service.Name] = assess(w.service.SLO, long, hour, window, now)
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	for name, h := range readings {
		e.health[name] = h
	}
}

func (o *Objective) window() int {
	if o.WindowDays == 0 {
		return 30
	}
	return o.WindowDays
}

// assess turns two readings into a verdict: long covers the objective's whole
// window, hour the last hour.
func assess(o *Objective, long, hour driver.Sample, window time.Duration, now time.Time) Health {
	h := Health{
		At: now, WindowHours: int(window.Hours()), Requests: long.Requests,
		Availability: 100 - long.ErrorRate, P95: long.P95, State: Healthy,
	}
	over := took(window)
	if window >= 48*time.Hour {
		over = fmt.Sprintf("%d days", int(window.Hours())/24)
	}
	if long.Requests == 0 {
		h.State, h.Sentence = Quiet, fmt.Sprintf("No requests in the last %s.", over)
		return h
	}
	h.Sentence = fmt.Sprintf("%.2f%% of requests succeeded over %s.", h.Availability, over)
	if o == nil {
		return h
	}

	// The budget is the share of requests the objective lets fail.
	allowed := 100 - o.Availability
	left := max(0, (1-long.ErrorRate/allowed)*100)
	h.BudgetLeft = &left
	if hour.Requests > 0 {
		h.Burn = hour.ErrorRate / allowed
	}
	switch {
	case left == 0:
		h.State = Spent
		h.Sentence = fmt.Sprintf("The error budget is spent: %.2f%% of requests succeeded over %s, and the objective is %g%%.", h.Availability, over, o.Availability)
	case h.Burn >= burnAlarm:
		h.State = Burning
		h.Sentence = fmt.Sprintf("Failing %.2f%% of requests this hour, %.0f times what the objective of %g%% can sustain. %.0f%% of the error budget is left.", hour.ErrorRate, h.Burn, o.Availability, left)
	case o.P95Ms > 0 && long.P95 > o.P95Ms:
		h.State = Slow
		h.Sentence = fmt.Sprintf("p95 latency is %.0f ms over %s, and the objective is %g ms.", long.P95, over, o.P95Ms)
	default:
		h.Sentence = fmt.Sprintf("%.2f%% of requests succeeded over %s, against an objective of %g%%. %.0f%% of the error budget is left.", h.Availability, over, o.Availability, left)
	}
	return h
}
