package agent

import (
	"context"
	"io"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/Jenish-1235/ras/drivers/hosts"
	"github.com/Jenish-1235/ras/pkg/driver"
)

const (
	// A load test is bounded whatever it was ordered with: it runs on a
	// machine that serves real requests too.
	maxTrialRate    = 500
	maxTrialSeconds = 300
	// maxTrialWaiting is how many requests may be unanswered at once. One
	// that can't be sent because that many are waiting counts as failed: the
	// service didn't keep up.
	maxTrialWaiting = 256
	trialTimeout    = 5 * time.Second
)

// try asks the service for the trial's address at its rate for as long as
// it says, and measures the answers. Requests are sent on the clock, not
// one after another, so a service that slows down gets no relief.
func (a *Agent) try(ctx context.Context, order hosts.TrialOrder) driver.Measure {
	rate, seconds := min(max(order.Rate, 1), maxTrialRate), min(max(order.Seconds, 1), maxTrialSeconds)
	ctx, cancel := context.WithTimeout(ctx, time.Duration(seconds)*time.Second+trialTimeout)
	defer cancel()

	var (
		mu      sync.Mutex
		took    []float64 // milliseconds, of the requests that were answered well
		failed  int64
		waiting = make(chan struct{}, maxTrialWaiting)
		sent    sync.WaitGroup
	)
	ask := func() {
		defer sent.Done()
		defer func() { <-waiting }()
		ctx, cancel := context.WithTimeout(ctx, trialTimeout)
		defer cancel()
		start := time.Now()
		ok := false
		if req, err := http.NewRequestWithContext(ctx, http.MethodGet, order.URL, nil); err == nil {
			if res, err := a.client.Do(req); err == nil {
				// The whole answer is read: a service is not done until it has said it all.
				_, err = io.Copy(io.Discard, io.LimitReader(res.Body, maxPage))
				_ = res.Body.Close() // nothing more is wanted from it
				ok = err == nil && res.StatusCode < 400
			}
		}
		mu.Lock()
		defer mu.Unlock()
		if ok {
			took = append(took, float64(time.Since(start).Microseconds())/1000)
		} else {
			failed++
		}
	}

	every := time.NewTicker(time.Second / time.Duration(rate))
	defer every.Stop()
	for n := rate * seconds; n > 0; n-- {
		select {
		case <-ctx.Done():
			n = 0
		case <-every.C:
			select {
			case waiting <- struct{}{}:
				sent.Add(1)
				go ask()
			default:
				mu.Lock()
				failed++
				mu.Unlock()
			}
		}
	}
	sent.Wait()

	slices.Sort(took)
	at := func(share float64) float64 {
		if len(took) == 0 {
			return 0
		}
		return took[min(len(took)-1, int(share*float64(len(took))))]
	}
	total := int64(len(took)) + failed
	measure := driver.Measure{Requests: total, P50: at(0.50), P95: at(0.95), P99: at(0.99)}
	if total > 0 {
		measure.ErrorRate = 100 * float64(failed) / float64(total)
	}
	return measure
}
