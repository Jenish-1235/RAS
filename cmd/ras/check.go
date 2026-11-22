package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/Jenish-1235/ras/internal/engine"
	"github.com/Jenish-1235/ras/internal/policy"
	"github.com/Jenish-1235/ras/internal/server"
)

// checkTimeout is how long one look at another system may take: the
// screen asks for the checks as it opens.
const checkTimeout = 5 * time.Second

// What a check says: all is well, something is still to do, or something must be put right.
const (
	isOK   = "ok"
	notYet = "not yet"
	toFix  = "fix"
)

// tailnet is where Tailscale's addresses come from; GitLab counts it as a local network.
var tailnet = netip.MustParsePrefix("100.64.0.0/10")

// surroundings looks at what RAS needs around it to release: an HTTPS
// address, a GitLab it can reach and that reaches it, machines on every
// stage, and repositories. `ras check` and the screen read the same list.
type surroundings struct {
	public string             // the address RAS is reached at
	gitlab string             // the GitLab it takes pipelines from; "" without one
	stages []engine.StageSpec // the path every service takes, unless it says otherwise
	kinds  map[string]string  // each target's kind, by name
	view   func(policy.Actor) (engine.View, error)
	web    *http.Client
	lookup func(ctx context.Context, network, host string) ([]netip.Addr, error)

	// When GitLab last fetched the pipeline, and when a pipeline's job last
	// proved itself to RAS, in Unix nanoseconds; 0 since RAS started. Kept
	// in memory, like health readings: after a restart they wait for the
	// next pipeline.
	fetched, proved atomic.Int64
}

// check returns every check, in the order a person sets RAS up.
func (s *surroundings) check(ctx context.Context, actor policy.Actor) ([]server.Check, error) {
	view, err := s.view(actor)
	if err != nil {
		return nil, err
	}
	checks := []server.Check{s.https(ctx)}
	near := s.gitlab != "" && s.onTailnet(ctx, s.gitlab)
	if s.gitlab != "" {
		checks = append(checks, s.keys(ctx, near))
	}
	if c, ok := machines(view, s.stages, s.kinds); ok {
		checks = append(checks, c)
	}
	// The pipelines reach RAS only once a repository is attached and its
	// first pipeline runs, so they come last.
	if s.gitlab != "" {
		checks = append(checks, repositories(view), s.gitlabReaches(near), s.runnersReach(near))
	}
	return checks, nil
}

func (s *surroundings) https(ctx context.Context) server.Check {
	c := server.Check{Name: "HTTPS"}
	if s.public == "" {
		c.State, c.Said, c.Fix = toFix, "RAS doesn't know the address it is reached at.", "Set publicUrl in RAS's settings to its https:// address, and restart RAS."
		return c
	}
	if err := s.get(ctx, s.public+"/healthz", nil); err != nil {
		host := hostOf(s.public)
		c.State, c.Said = toFix, fmt.Sprintf("RAS can't reach itself at %s: %v.", s.public, err)
		c.Fix = fmt.Sprintf("Point %s at RAS's machine, let in 80 and 443, and put RAS behind TLS. %s", host, withCaddy(host))
		if strings.HasSuffix(host, ".ts.net") {
			c.Fix = "On RAS's machine: tailscale serve --bg 7300. The tailnet needs MagicDNS and HTTPS certificates on."
		}
		return c
	}
	c.State, c.Said = isOK, fmt.Sprintf("RAS answers at %s.", s.public)
	return c
}

func (s *surroundings) keys(ctx context.Context, near bool) server.Check {
	c := server.Check{Name: "GitLab"}
	var keys struct {
		Keys []json.RawMessage `json:"keys"`
	}
	err := s.get(ctx, s.gitlab+"/oauth/discovery/keys", &keys)
	if err == nil && len(keys.Keys) == 0 {
		err = errors.New("it publishes no keys")
	}
	if err != nil {
		c.State = toFix
		c.Said = fmt.Sprintf("RAS can't fetch GitLab's signing keys from %s: %v. Until it can, no pipeline can prove which project it runs for.", s.gitlab, err)
		c.Fix = "Let RAS's machine reach GitLab on 443."
		if near {
			c.Fix = "Let RAS's machine reach GitLab on 443 in the tailnet's access rules."
		}
		return c
	}
	c.State, c.Said = isOK, fmt.Sprintf("GitLab answers at %s and publishes the keys its pipelines prove themselves with.", s.gitlab)
	return c
}

func (s *surroundings) gitlabReaches(near bool) server.Check {
	c := server.Check{Name: "GitLab reaches RAS"}
	if at := s.fetched.Load(); at != 0 {
		c.State, c.Said = isOK, "GitLab last fetched the pipeline from RAS at "+clock(at)+"."
		return c
	}
	c.State, c.Said = notYet, "GitLab hasn't fetched the pipeline from RAS since RAS started. It does as each pipeline of an attached repository starts."
	c.Fix = "Start a pipeline on the default branch of an attached repository."
	if near {
		c.Fix += ` If it fails with "Requests to the shared address space are not allowed", allow RAS in GitLab: Admin, Settings, Network, Outbound requests, add RAS's name and address to the allowlist.`
	}
	return c
}

func (s *surroundings) runnersReach(near bool) server.Check {
	c := server.Check{Name: "Pipelines reach RAS"}
	if at := s.proved.Load(); at != 0 {
		c.State, c.Said = isOK, "A pipeline's job last proved itself to RAS at "+clock(at)+"."
		return c
	}
	c.State, c.Said = notYet, "No pipeline's job has called RAS since RAS started. A release job does, once its build is done."
	c.Fix = "Start a pipeline on the default branch of an attached repository."
	if near {
		c.Fix += ` If its release job can't resolve RAS's name, add dns = ["100.100.100.100"] under [runners.docker] in the runner's config.toml.`
	}
	return c
}

// machines says whether every stage of the path that is a group of
// machines has one calling in. It is not a check when no stage is one.
func machines(view engine.View, stages []engine.StageSpec, kinds map[string]string) (server.Check, bool) {
	c := server.Check{Name: "Machines", State: isOK}
	var counts []string
	for _, stage := range stages {
		if kinds[stage.Target] != "hosts" {
			continue
		}
		var total, online int
		for _, t := range view.Targets {
			if t.Name != stage.Target {
				continue
			}
			for _, h := range t.Hosts {
				total++
				if h.Online {
					online++
				}
			}
		}
		counts = append(counts, fmt.Sprintf("%s %d of %d", stage.Name, online, total))
		switch {
		case c.State != isOK:
		case total == 0:
			c.State, c.Said, c.Fix = notYet, fmt.Sprintf("No machine has joined %s yet.", stage.Name), fmt.Sprintf("ras host add -target %s, then run the line it prints on the machine.", stage.Target)
		case online == 0:
			c.State, c.Said, c.Fix = toFix, fmt.Sprintf("None of the machines of %s is calling in.", stage.Name), "On each of them: journalctl -u ras-agent -n 50"
		}
	}
	if counts == nil {
		return server.Check{}, false
	}
	if c.State == isOK {
		c.Said = "Every stage has a machine calling in: " + strings.Join(counts, ", ") + "."
	}
	return c, true
}

// repositories says which repositories are attached.
func repositories(view engine.View) server.Check {
	c := server.Check{Name: "Repositories"}
	var paths []string
	for _, s := range view.Services {
		if s.Origin != nil && !slices.Contains(paths, s.Origin.Path) {
			paths = append(paths, s.Origin.Path)
		}
	}
	if len(paths) == 0 {
		c.State, c.Said, c.Fix = notYet, "No repository is attached yet.", "In a checkout of one, with RAS_URL, RAS_TOKEN and GITLAB_TOKEN set: ras attach"
		return c
	}
	slices.Sort(paths)
	c.State, c.Said = isOK, "Attached: "+strings.Join(paths, ", ")+"."
	return c
}

// get fetches address within checkTimeout and, when into is given, reads
// the JSON answer into it. Anything but 200 is an error.
func (s *surroundings) get(ctx context.Context, address string, into any) error {
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return err
	}
	res, err := s.web.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode != http.StatusOK:
		return fmt.Errorf("it answered %s", res.Status)
	case into != nil:
		return json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(into)
	}
	return nil
}

// onTailnet says whether address's host is on a tailnet. A name that
// doesn't resolve isn't.
func (s *surroundings) onTailnet(ctx context.Context, address string) bool {
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	addrs, err := s.lookup(ctx, "ip", hostOf(address))
	if err != nil {
		return false
	}
	return slices.ContainsFunc(addrs, func(ip netip.Addr) bool { return tailnet.Contains(ip.Unmap()) })
}

func hostOf(address string) string {
	if u, err := url.Parse(address); err == nil {
		return u.Hostname()
	}
	return address
}

func clock(unixNano int64) string {
	return time.Unix(0, unixNano).UTC().Format("2006-01-02 15:04 UTC")
}
