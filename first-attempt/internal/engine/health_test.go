package engine

import (
	"testing"
	"time"

	"github.com/Jenish-1235/ras/first-attempt/pkg/driver"
)

func TestAssess(t *testing.T) {
	month := 30 * 24 * time.Hour
	nines := &Objective{Availability: 99.9, P95Ms: 300}
	cases := []struct {
		name       string
		objective  *Objective
		long, hour driver.Sample
		state      string
		budgetLeft float64 // -1 when there is no budget to speak of
	}{
		{"no traffic is quiet, not healthy", nines, driver.Sample{}, driver.Sample{}, Quiet, -1},
		{"no objective is only measured", nil, driver.Sample{Requests: 1000, ErrorRate: 4}, driver.Sample{}, Healthy, -1},
		{"inside the objective", nines, driver.Sample{Requests: 1e6, ErrorRate: 0.025, P95: 120}, driver.Sample{Requests: 1000, ErrorRate: 0.02}, Healthy, 75},
		{"exactly at the objective has nothing left", nines, driver.Sample{Requests: 1e6, ErrorRate: 0.1}, driver.Sample{}, Spent, 0},
		{"past the objective is spent, never negative", nines, driver.Sample{Requests: 1e6, ErrorRate: 0.8}, driver.Sample{}, Spent, 0},
		{"a bad hour with budget left is burning", nines, driver.Sample{Requests: 1e6, ErrorRate: 0.05}, driver.Sample{Requests: 1000, ErrorRate: 1.5}, Burning, 50},
		{"a quiet hour can't raise the alarm", nines, driver.Sample{Requests: 1e6, ErrorRate: 0.05}, driver.Sample{Requests: 0, ErrorRate: 50}, Healthy, 50},
		{"reliable but slower than promised", nines, driver.Sample{Requests: 1e6, ErrorRate: 0.01, P95: 450}, driver.Sample{}, Slow, 90},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := assess(c.objective, c.long, c.hour, month, time.Time{})
			if got.State != c.state || got.Sentence == "" {
				t.Fatalf("state = %s (%q), want %s", got.State, got.Sentence, c.state)
			}
			switch {
			case c.budgetLeft < 0 && got.BudgetLeft != nil:
				t.Fatalf("budget = %v, want none", *got.BudgetLeft)
			case c.budgetLeft >= 0 && (got.BudgetLeft == nil || *got.BudgetLeft < c.budgetLeft-0.01 || *got.BudgetLeft > c.budgetLeft+0.01):
				t.Fatalf("budget = %v, want %v", got.BudgetLeft, c.budgetLeft)
			}
		})
	}
}
