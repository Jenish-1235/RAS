// Package simulator is a target that exists only in memory. It splits
// pretend traffic like a real platform and reports each version's numbers,
// so RAS can be tried, tested and demonstrated without an account anywhere.
//
// A version's behavior is written in its name: "sim:err=7.5,p95=310" fails
// 7.5% of requests with a p95 of 310 ms. Anything else is healthy. A build
// handed to it is read the same way: its first bytes are its behavior.
package simulator

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Jenish-1235/ras/pkg/driver"
)

const (
	healthyErrorRate = 0.2
	healthyP95       = 80.0
)

// Target is one simulated platform. It is safe for concurrent use.
type Target struct {
	requestsPerSecond float64

	mu        sync.Mutex
	splits    map[driver.Workload]driver.Split
	incidents map[driver.Workload]float64 // percent of requests failing whatever version serves them
	down      bool
}

// New returns a target serving requestsPerSecond to each workload.
func New(requestsPerSecond float64) *Target {
	return &Target{requestsPerSecond: requestsPerSecond, splits: map[driver.Workload]driver.Split{}, incidents: map[driver.Workload]float64{}}
}

// Apply sets a workload's split.
func (t *Target) Apply(_ context.Context, w driver.Workload, s driver.Split) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.down {
		return errors.New("simulated outage")
	}
	t.splits[w] = s
	return nil
}

// Sample reports what version served over window, from its share of traffic.
func (t *Target) Sample(_ context.Context, w driver.Workload, version string, window time.Duration) (driver.Sample, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.down {
		return driver.Sample{}, errors.New("simulated outage")
	}
	split := t.splits[w]
	if split.RunsNothing() {
		return driver.Sample{}, nil // nothing runs, so nothing is served
	}
	canary := 0.0
	if split.Candidate != "" {
		canary = float64(split.Weight) / 100
	}
	if version == "" {
		// The whole workload: each version's numbers, weighted by its share.
		oldErrors, oldP95 := behavior(split.Stable)
		newErrors, newP95 := behavior(split.Candidate)
		return driver.Sample{
			Requests:  int64(t.requestsPerSecond * window.Seconds()),
			ErrorRate: oldErrors*(1-canary) + newErrors*canary + t.incidents[w],
			P95:       max(oldP95, newP95*min(canary*1000, 1)),
		}, nil
	}
	share := 0.0
	switch version {
	case split.Candidate:
		share = canary
	case split.Stable:
		share = 1 - canary
	}
	requests := int64(t.requestsPerSecond * window.Seconds() * share)
	errorRate, p95 := behavior(version)
	wobble := wobble(version, requests)
	return driver.Sample{Requests: requests, ErrorRate: errorRate*wobble + t.incidents[w], P95: p95 * wobble}, nil
}

// Prepare reads a build's behavior from its first bytes, applies the
// overrides "err" and "p95", and returns the name that behaves that way.
func (t *Target) Prepare(_ context.Context, _ driver.Workload, a driver.Artifact, o driver.Options) (string, error) {
	build, err := a.Open()
	if err != nil {
		return "", err
	}
	defer build.Close()
	head, err := io.ReadAll(io.LimitReader(build, 256))
	if err != nil {
		return "", err
	}
	errorRate, p95 := behavior(string(head))
	for key, raw := range o.Env {
		value, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			return "", fmt.Errorf("the simulator can only override err and p95 with numbers, got %s=%q", key, raw)
		}
		switch key {
		case "err":
			errorRate = value
		case "p95":
			p95 = value
		}
	}
	// The tag goes first: a later setting wins, and a tag such as
	// "2,err=0" must not make a broken build behave.
	return fmt.Sprintf("sim:v=%s,err=%g,p95=%g", o.Tag, errorRate, p95), nil
}

// SetIncident makes a share of a workload's requests fail whatever version
// serves them, like an outage that no release caused. Zero ends it.
func (t *Target) SetIncident(w driver.Workload, errorPercent float64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.incidents[w] = errorPercent
}

// Split returns what a workload serves right now.
func (t *Target) Split(w driver.Workload) driver.Split {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.splits[w]
}

// SetDown makes every call fail, or work again, like a platform outage.
func (t *Target) SetDown(down bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.down = down
}

// behavior reads a version's error rate in percent and p95 in milliseconds
// from its ref.
func behavior(ref string) (errorRate, p95 float64) {
	errorRate, p95 = healthyErrorRate, healthyP95
	spec, ok := strings.CutPrefix(ref, "sim:")
	if !ok {
		return errorRate, p95
	}
	for _, pair := range strings.Split(spec, ",") {
		key, raw, _ := strings.Cut(pair, "=")
		value, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			continue // an unreadable setting keeps the healthy default
		}
		switch key {
		case "err":
			errorRate = value
		case "p95":
			p95 = value
		}
	}
	return errorRate, p95
}

// wobble varies a reading by up to 10% either way. It depends only on its
// inputs, so the same moment always reads the same.
func wobble(version string, requests int64) float64 {
	h := fnv.New32a()
	h.Write([]byte(version))
	h.Write([]byte(strconv.FormatInt(requests, 10)))
	return 0.9 + float64(h.Sum32()%2000)/10000
}
