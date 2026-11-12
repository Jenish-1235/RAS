// Package gates judges whether a new version is healthy enough to go on.
package gates

import (
	"fmt"
	"strings"

	"github.com/Jenish-1235/ras/pkg/driver"
)

// The metrics a check can watch.
const (
	ErrorRate  = "error-rate"
	P95Latency = "p95-latency"
)

// Check is a limit on one metric of the new version. Max is an absolute limit.
// MaxIncreasePercent is a limit relative to the version it replaces. With
// both set, the stricter one applies.
//
// IgnoreBelow is the value under which the metric is too small to matter. A
// relative limit needs one: going from 2 ms to 5 ms is a 150% increase and
// also nothing, and without a floor it rolls a healthy release back.
type Check struct {
	Metric             string  `json:"metric"`
	Max                float64 `json:"max,omitempty"`
	MaxIncreasePercent float64 `json:"maxIncreasePercent,omitempty"`
	IgnoreBelow        float64 `json:"ignoreBelow,omitempty"`
}

// Validate reports a check that could never be judged.
func (c Check) Validate() error {
	if c.Metric != ErrorRate && c.Metric != P95Latency {
		return fmt.Errorf("unknown metric %q: use %s or %s", c.Metric, ErrorRate, P95Latency)
	}
	if c.Max <= 0 && c.MaxIncreasePercent <= 0 {
		return fmt.Errorf("check on %s needs max or maxIncreasePercent", c.Metric)
	}
	if c.MaxIncreasePercent > 0 && c.IgnoreBelow <= 0 {
		return fmt.Errorf("check on %s compares with the version before, so it needs ignoreBelow: against a version with none, a single one would end the release", c.Metric)
	}
	return nil
}

// Result is one check's verdict with the numbers behind it. Stable is nil
// when there is no earlier version to compare with. NoLimit is set when the
// check only compares and there was nothing to compare with.
type Result struct {
	Metric    string   `json:"metric"`
	Stable    *float64 `json:"stable"`
	Candidate float64  `json:"candidate"`
	Limit     float64  `json:"limit"`
	NoLimit   bool     `json:"noLimit,omitempty"`
	Pass      bool     `json:"pass"`
}

// Evaluate judges candidate against every check. stable is nil when there is
// no earlier version to compare with.
func Evaluate(checks []Check, candidate driver.Sample, stable *driver.Sample) []Result {
	results := make([]Result, 0, len(checks))
	for _, c := range checks {
		r := Result{Metric: c.Metric, Candidate: value(c.Metric, candidate), Limit: c.Max, NoLimit: c.Max <= 0}
		if stable != nil {
			base := value(c.Metric, *stable)
			r.Stable = &base
			if c.MaxIncreasePercent > 0 {
				// The floor is part of the limit: an old version at zero must not
				// make the limit zero, and the limit shown is the one applied.
				relative := max(base*(1+c.MaxIncreasePercent/100), c.IgnoreBelow)
				if r.NoLimit || relative < r.Limit {
					r.Limit, r.NoLimit = relative, false
				}
			}
		}
		r.Pass = r.NoLimit || r.Candidate <= r.Limit || r.Candidate < c.IgnoreBelow
		results = append(results, r)
	}
	return results
}

// Passed reports whether every check passed.
func Passed(results []Result) bool {
	for _, r := range results {
		if !r.Pass {
			return false
		}
	}
	return true
}

// Failure describes the checks that failed, as one clause of a sentence.
func Failure(results []Result) string {
	var failed []string
	for _, r := range results {
		if !r.Pass {
			failed = append(failed, fmt.Sprintf("%s reached %s, limit %s", Label(r.Metric), Format(r.Metric, r.Candidate), Format(r.Metric, r.Limit)))
		}
	}
	return strings.Join(failed, " and ")
}

// Label is a metric's name in a sentence.
func Label(metric string) string {
	if metric == P95Latency {
		return "p95 latency"
	}
	return "error rate"
}

// Format writes a metric's value with its unit.
func Format(metric string, v float64) string {
	if metric == P95Latency {
		return fmt.Sprintf("%.0f ms", v)
	}
	return fmt.Sprintf("%.2f%%", v)
}

func value(metric string, s driver.Sample) float64 {
	if metric == P95Latency {
		return s.P95
	}
	return s.ErrorRate
}
