package router

import (
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/Jenish-1235/ras/drivers/hosts"
)

const (
	window    = 60  // seconds a count covers
	keepTimes = 512 // timings kept a second for each port: a fixed cost however busy
)

// traffic counts the requests routed to each port, a second at a time over
// the last minute. It is safe for concurrent use.
type traffic struct {
	mu    sync.Mutex
	ports map[int]*[window]second
}

type second struct {
	at       int64 // the Unix second it counts; an older one is stale
	requests int64
	failures int64
	times    []float64 // milliseconds until the service began to answer
}

func (t *traffic) record(port int, at time.Time, failed bool, ms float64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.ports == nil {
		t.ports = map[int]*[window]second{}
	}
	seconds := t.ports[port]
	if seconds == nil {
		seconds = &[window]second{}
		t.ports[port] = seconds
	}
	now := at.Unix()
	s := &seconds[now%window]
	if s.at != now {
		*s = second{at: now, times: s.times[:0]}
	}
	s.requests++
	if failed {
		s.failures++
	}
	if ms >= 0 && len(s.times) < keepTimes { // a negative time is none to keep
		s.times = append(s.times, ms)
	}
}

// minute is what each port's requests did over the minute before at.
func (t *traffic) minute(at time.Time) map[string]hosts.Traffic {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := map[string]hosts.Traffic{}
	for port, seconds := range t.ports {
		var sum hosts.Traffic
		var times []float64
		for _, s := range seconds {
			if at.Unix()-s.at < window {
				sum.Requests, sum.Failures = sum.Requests+s.requests, sum.Failures+s.failures
				times = append(times, s.times...)
			}
		}
		if sum.Requests == 0 {
			continue
		}
		if len(times) > 0 {
			slices.Sort(times)
			sum.P95 = times[len(times)*95/100]
		}
		out[strconv.Itoa(port)] = sum
	}
	return out
}

// timed passes a response on and notes its status and when it began.
type timed struct {
	http.ResponseWriter
	status int
	began  time.Time
}

func (w *timed) WriteHeader(status int) {
	if w.status == 0 {
		w.status, w.began = status, time.Now()
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *timed) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(b)
}

// Unwrap lets the proxy flush a stream and take over a websocket.
func (w *timed) Unwrap() http.ResponseWriter { return w.ResponseWriter }
