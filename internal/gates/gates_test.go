package gates

import (
	"testing"

	"github.com/Jenish-1235/ras/pkg/driver"
)

func TestEvaluate(t *testing.T) {
	old := &driver.Sample{ErrorRate: 0.2, P95: 100}
	cases := []struct {
		name      string
		check     Check
		candidate driver.Sample
		stable    *driver.Sample
		limit     float64
		pass      bool
	}{
		{"under an absolute limit", Check{Metric: ErrorRate, Max: 1}, driver.Sample{ErrorRate: 0.4}, old, 1, true},
		{"over an absolute limit", Check{Metric: ErrorRate, Max: 1}, driver.Sample{ErrorRate: 1.2}, old, 1, false},
		{"within a relative limit", Check{Metric: P95Latency, MaxIncreasePercent: 50}, driver.Sample{P95: 149}, old, 150, true},
		{"over a relative limit", Check{Metric: P95Latency, MaxIncreasePercent: 50}, driver.Sample{P95: 151}, old, 150, false},
		{"the stricter of two limits applies", Check{Metric: P95Latency, Max: 120, MaxIncreasePercent: 50}, driver.Sample{P95: 130}, old, 120, false},
		{"a relative check with nothing to compare with passes", Check{Metric: P95Latency, MaxIncreasePercent: 50}, driver.Sample{P95: 900}, nil, 0, true},
		{"a jump between two tiny values is ignored", Check{Metric: P95Latency, MaxIncreasePercent: 50, IgnoreBelow: 50}, driver.Sample{P95: 5}, &driver.Sample{P95: 2}, 50, true},
		{"a jump past the floor still fails", Check{Metric: P95Latency, MaxIncreasePercent: 50, IgnoreBelow: 50}, driver.Sample{P95: 400}, &driver.Sample{P95: 2}, 50, false},
		{"an old version with no errors still limits the new one", Check{Metric: ErrorRate, MaxIncreasePercent: 50, IgnoreBelow: 1}, driver.Sample{ErrorRate: 40}, &driver.Sample{ErrorRate: 0}, 1, false},
		{"a relative check against zero with no floor allows nothing", Check{Metric: ErrorRate, MaxIncreasePercent: 50}, driver.Sample{ErrorRate: 0.5}, &driver.Sample{ErrorRate: 0}, 0, false},
		{"an absolute limit holds on a first deploy", Check{Metric: ErrorRate, Max: 1}, driver.Sample{ErrorRate: 3}, nil, 1, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Evaluate([]Check{c.check}, c.candidate, c.stable)[0]
			if got.Pass != c.pass || got.Limit != c.limit {
				t.Fatalf("pass = %v, limit = %v; want %v, %v", got.Pass, got.Limit, c.pass, c.limit)
			}
		})
	}
}

func TestFailureNamesEveryFailedCheck(t *testing.T) {
	results := Evaluate(
		[]Check{{Metric: ErrorRate, Max: 1}, {Metric: P95Latency, Max: 200}},
		driver.Sample{ErrorRate: 8, P95: 450}, nil,
	)
	want := "error rate reached 8.00%, limit 1.00% and p95 latency reached 450 ms, limit 200 ms"
	if got := Failure(results); got != want {
		t.Fatalf("Failure = %q, want %q", got, want)
	}
}

func TestARelativeCheckNeedsAFloor(t *testing.T) {
	if (Check{Metric: ErrorRate, MaxIncreasePercent: 50}).Validate() == nil {
		t.Fatal("a check that compares with no floor was accepted: one error against a version with none would end a release")
	}
	if err := (Check{Metric: ErrorRate, MaxIncreasePercent: 50, IgnoreBelow: 1}).Validate(); err != nil {
		t.Fatalf("a check with a floor was refused: %v", err)
	}
}
