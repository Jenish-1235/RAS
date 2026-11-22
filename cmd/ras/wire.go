package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/Jenish-1235/ras/chats/slack"
	"github.com/Jenish-1235/ras/drivers/cloudflare"
	"github.com/Jenish-1235/ras/drivers/hosts"
	"github.com/Jenish-1235/ras/drivers/hosts/agent"
	"github.com/Jenish-1235/ras/drivers/simulator"
	"github.com/Jenish-1235/ras/forges/gitlab"
	"github.com/Jenish-1235/ras/internal/artifact"
	"github.com/Jenish-1235/ras/internal/config"
	"github.com/Jenish-1235/ras/internal/engine"
	"github.com/Jenish-1235/ras/internal/ledger"
	"github.com/Jenish-1235/ras/internal/mcp"
	"github.com/Jenish-1235/ras/internal/policy"
	"github.com/Jenish-1235/ras/internal/server"
	"github.com/Jenish-1235/ras/internal/ui"
	"github.com/Jenish-1235/ras/pkg/driver"
)

// sumOf is the SHA-256 of a file, or "" when it can't be read.
func sumOf(path string) string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// ranges reads a target's edge: each an address or a range of them.
func ranges(written []string) ([]string, error) {
	var out []string
	for _, w := range written {
		if prefix, err := netip.ParsePrefix(w); err == nil {
			out = append(out, prefix.Masked().String())
			continue
		}
		address, err := netip.ParseAddr(w)
		if err != nil {
			return nil, fmt.Errorf("%q is neither", w)
		}
		out = append(out, netip.PrefixFrom(address, address.BitLen()).String())
	}
	return out, nil
}

// domainName is a target's domain: two or more lower-case DNS labels.
var domainName = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

const (
	// tickEvery is how often releases are moved forward.
	tickEvery = time.Second
	// observeEvery is how often every service is measured against its promise.
	// Each reading is two calls to the target's metrics, which are rate limited.
	observeEvery = 2 * time.Minute
)

// serveFile wires RAS from a settings file and runs it until ctx ends.
// This is the one place that knows which concrete type fills which port.
func serveFile(ctx context.Context, settings config.File, out io.Writer) error {
	drivers, meters := map[string]driver.Driver{}, map[string]driver.Meter{}
	kinds, formats := map[string]string{}, map[string]string{}
	fleets, provides, domains, edged := map[string]*hosts.Fleet{}, map[string]map[string]string{}, map[string]string{}, map[string]bool{}
	for _, t := range settings.Targets {
		kinds[t.Name], provides[t.Name], domains[t.Name], edged[t.Name] = t.Kind, t.Provides, t.Domain, len(t.Edge) > 0
		if t.Domain != "" && (t.Kind != "hosts" || !domainName.MatchString(t.Domain)) {
			return fmt.Errorf("target %s: a domain, such as staging.example.com, names a hosts target's public services; %q can't be one", t.Name, t.Domain)
		}
		edge, err := ranges(t.Edge)
		if err != nil || (len(edge) > 0 && t.Kind != "hosts") {
			return fmt.Errorf("target %s: its edge is where a hosts target's public way in comes from, as addresses or ranges such as 100.80.1.5 or 10.0.0.0/24: %v", t.Name, err)
		}
		switch t.Kind {
		case "simulator":
			sim := simulator.New(t.RequestsPerSecond)
			drivers[t.Name], meters[t.Name] = sim, sim
		case "cloudflare-workers":
			if t.AccountID == "" || t.Token == "" {
				return fmt.Errorf("target %s: a Cloudflare target needs accountId, and tokenEnv naming the variable that holds its API token", t.Name)
			}
			cf := cloudflare.New(t.AccountID, t.Token)
			drivers[t.Name], meters[t.Name], formats[t.Name] = cf, cf, formatWorker
		case "hosts":
			// A target can start with none: services are attached to it later.
			var runs map[string]hosts.Run
			if len(t.Services) > 0 {
				if err := json.Unmarshal(t.Services, &runs); err != nil {
					return fmt.Errorf("target %s: its services say how each one runs on a host: %w", t.Name, err)
				}
			}
			fleet := hosts.New(runs, settings.PublicURL, time.Now)
			fleet.Edge = edge
			drivers[t.Name], meters[t.Name], fleets[t.Name], formats[t.Name] = fleet, fleet, fleet, formatArchive
		default:
			return fmt.Errorf("target %s: unknown kind %q; use simulator, cloudflare-workers or hosts", t.Name, t.Kind)
		}
	}
	var services []engine.Service
	if len(settings.Services) > 0 {
		if err := json.Unmarshal(settings.Services, &services); err != nil {
			return fmt.Errorf("services in the settings file: %w", err)
		}
	}
	var path []engine.StageSpec
	if len(settings.Path) > 0 {
		if err := json.Unmarshal(settings.Path, &path); err != nil {
			return fmt.Errorf("path in the settings file: %w", err)
		}
	}
	var actors []policy.Actor
	tokens, machines := map[string]policy.Actor{}, []engine.Machine{}
	for _, a := range settings.Actors {
		switch policy.Kind(a.Kind) {
		case policy.Person, policy.Agent, policy.CI:
		case "host":
			machines = append(machines, engine.Machine{ID: a.ID, Target: a.Target, TokenSHA256: a.TokenSHA256})
			continue
		default:
			return fmt.Errorf("actor %s: unknown kind %q; use person, agent, ci or host", a.ID, a.Kind)
		}
		actor := policy.Actor{ID: a.ID, Name: a.Name, Kind: policy.Kind(a.Kind)}
		actors = append(actors, actor)
		tokens[a.TokenSHA256] = actor
	}

	logger := slog.New(slog.NewTextHandler(out, nil))
	identity, fixed, err := forge(settings)
	if err != nil {
		return err
	}
	if settings.Forge != nil {
		for _, project := range settings.Forge.Projects {
			actors = append(actors, fixed[project.ID])
		}
	}

	log, err := ledger.Open(settings.Ledger)
	if err != nil {
		return err
	}
	defer log.Close()
	builds, err := artifact.Open(settings.Builds)
	if err != nil {
		return err
	}
	e, err := engine.New(engine.Config{
		Services: services, Path: path, Provides: provides, Domains: domains, Edged: edged, Machines: machines, Actors: actors, Ledger: log, Builds: builds,
		Drivers: drivers, Meters: meters, Kinds: kinds, Formats: formats,
	})
	if err != nil {
		return err
	}
	srv := server.New(e, builds, tokens, time.Now, logger)
	if settings.Forge != nil {
		srv.Forge = strings.TrimSuffix(settings.Forge.URL, "/")
	}
	look := &surroundings{
		public: strings.TrimSuffix(settings.PublicURL, "/"), gitlab: srv.Forge, stages: path, kinds: kinds,
		view:   func(actor policy.Actor) (engine.View, error) { return e.Snapshot(actor, time.Now(), nil) },
		web:    &http.Client{Timeout: checkTimeout},
		lookup: net.DefaultResolver.LookupNetIP,
	}
	srv.Checks = look.check
	if identity != nil {
		srv.Pipelines = func(ctx context.Context, token string) (policy.Actor, string, bool) {
			pipeline, err := identity.Verify(ctx, token)
			if err != nil {
				logger.Warn("a token that is not an actor's was refused", "err", err)
				return policy.Actor{}, "", false
			}
			look.proved.Store(time.Now().UnixNano())
			return attached(pipeline, func(projectID string) (policy.Actor, bool) {
				if actor, named := fixed[projectID]; named {
					return actor, true
				}
				called, services := e.BuiltFrom(projectID)
				return pipelineOf(projectID, called, services), len(services) > 0
			})
		}
	}
	mux := srv.Routes()
	screen := ui.Handler()
	mux.Handle("GET /{$}", screen)
	mux.Handle("GET /ui/", screen)
	mux.Handle("POST /mcp", mcp.New(e, srv.Actor, time.Now))
	mux.Handle("POST /agent/sync", hosts.Handler(fleets, identify(e)))
	mux.Handle("GET /artifacts/{sha256}", hosts.Builds(builds.Open, identify(e)))
	if settings.Forge != nil {
		// The one pipeline every attached project shares. It holds nothing
		// secret, and GitLab fetches it without a token.
		entry := gitlab.Entry(strings.TrimSuffix(settings.PublicURL, "/"))
		mux.HandleFunc("GET /forge/gitlab/pipeline.yml", func(w http.ResponseWriter, _ *http.Request) {
			look.fetched.Store(time.Now().UnixNano())
			w.Header().Set("Content-Type", "application/yaml")
			// GitLab has gone if this fails; it asks again for the next pipeline.
			_, _ = w.Write(entry)
		})
	}
	srv.Codes = newToken
	if settings.CLI != "" && settings.PublicURL != "" {
		// What a machine runs to join. It holds nothing secret: the code
		// that lets one machine in is given to it by a person.
		script := hosts.JoinScript(settings.PublicURL)
		// What a cluster is given to join. It holds nothing secret either.
		manifest := hosts.ClusterManifest(settings.PublicURL)
		mux.HandleFunc("GET /cluster.yaml", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/yaml")
			// The reader has gone if this fails; it asks again.
			_, _ = w.Write(manifest)
		})
		mux.HandleFunc("GET /join.sh", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/x-shellscript")
			// The machine has gone if this fails; it asks again.
			_, _ = w.Write(script)
		})
	}
	if settings.CLI != "" {
		// The ras binary itself, for pipelines and hosts to fetch. It is the
		// same program anyone can build, so it needs no token.
		mux.Handle("GET /cli/", http.StripPrefix("/cli/", http.FileServer(http.Dir(settings.CLI))))
	}
	if mended := log.Mended(); mended != "" {
		fmt.Fprintf(out, "The ledger %s was put right: %s.\n", settings.Ledger, mended)
	}
	fmt.Fprintf(out, "RAS is listening on http://%s with %d events in %s.\n", settings.Listen, len(log.Events()), settings.Ledger)
	var told func(context.Context)
	if chat := settings.Chat; chat != nil {
		told = func(ctx context.Context) {
			tell(ctx, e, slack.Webhook{URL: chat.Webhook}, settings.PublicURL, logger)
		}
	}
	return serve(ctx, settings.Listen, e, mux, told)
}

// forge returns what tells a pipeline of the settings' forge from anyone
// else, and the actors the projects named in the settings act as, by
// project ID. Without a forge both are nil.
func forge(settings config.File) (*gitlab.Identity, map[string]policy.Actor, error) {
	f := settings.Forge
	if f == nil {
		return nil, nil, nil
	}
	if f.Kind != "gitlab" || f.URL == "" {
		return nil, nil, fmt.Errorf("forge: unknown kind %q or no url; use kind gitlab and the address of your GitLab", f.Kind)
	}
	if settings.PublicURL == "" {
		return nil, nil, errors.New("forge: set publicUrl, the address pipelines know RAS by; their ID tokens are issued for it")
	}
	fixed := map[string]policy.Actor{}
	for _, project := range f.Projects {
		if project.ID == "" || len(project.Services) == 0 {
			return nil, nil, fmt.Errorf("forge: project %q needs its id on the forge and the services its pipelines may release", project.Path)
		}
		fixed[project.ID] = pipelineOf(project.ID, project.Path, project.Services)
	}
	return gitlab.NewIdentity(f.URL, settings.PublicURL, time.Now), fixed, nil
}

// pipelineOf is the actor a project's pipelines act as: tied to the
// services built from that project.
func pipelineOf(id, path string, services []string) policy.Actor {
	return policy.Actor{ID: "gitlab:project-" + id, Name: path + " pipeline", Kind: policy.CI, Services: services}
}

// attached returns the actor a pipeline acts as, or why it may not act. A
// project is found by its ID alone: the path in a token is whatever the
// project is called today, and another project may be called that tomorrow.
func attached(pipeline gitlab.Pipeline, find func(projectID string) (policy.Actor, bool)) (actor policy.Actor, refusal string, ok bool) {
	actor, known := find(pipeline.ProjectID)
	switch {
	case !known:
		return policy.Actor{}, fmt.Sprintf("RAS isn't attached to %s (project %s). Run `ras attach` in a checkout of it.", pipeline.Project, pipeline.ProjectID), false
	case !pipeline.Protected:
		return policy.Actor{}, fmt.Sprintf("RAS takes builds only from a protected branch or tag, and %s of %s isn't one.", pipeline.Ref, pipeline.Project), false
	}
	return actor, "", true
}

// identify tells which machine a request comes from, by the hash of its
// token: one the settings name, or one that joined while RAS ran.
func identify(e *engine.Engine) func(*http.Request) (string, string, bool) {
	return func(r *http.Request) (string, string, bool) {
		token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		sum := sha256.Sum256([]byte(token))
		m, ok := e.Machine(hex.EncodeToString(sum[:]))
		return m.ID, m.Target, ok
	}
}

// runAgent is `ras agent`: the program on each host of a hosts target.
func runAgent(ctx context.Context, args []string, out io.Writer) error {
	flags := flag.NewFlagSet("agent", flag.ContinueOnError)
	dir := flags.String("dir", "/var/lib/ras", "where releases are kept")
	how := flags.String("runner", "systemd", "systemd restarts the service's unit; process runs its command directly")
	port := flags.Int("port", 8080, "replaces {port} in health URLs, and is PORT for the process runner")
	cluster := flags.Bool("cluster", false, "run inside a Kubernetes cluster and release to it: the cluster is one machine to RAS")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *cluster {
		return runClusterAgent(ctx, *dir, out)
	}
	host, err := config.HostFromEnv()
	if err != nil {
		return err
	}
	var runner agent.Runner
	switch *how {
	case "systemd":
		runner = agent.Systemd{}
	case "process":
		runner = &agent.Process{Port: *port}
	default:
		return fmt.Errorf("unknown runner %q; use systemd or process", *how)
	}
	logger := slog.New(slog.NewTextHandler(out, nil))
	logger.Info("agent started", "ras", host.URL, "dir", *dir, "runner", *how)
	a := agent.New(host.URL, host.Token, *dir, *port, runner, logger)
	a.Containers = agent.Docker{}
	// The router owns port 80 and outlives the agent's restarts, so it is
	// a unit of its own, put in place here: a machine that joined before
	// there was a router gets one when its agent next starts.
	if machine, err := thisMachine(); err != nil {
		logger.Warn("no router on this machine, so no service is the way in here", "err", err)
	} else if err := machine.keep(ctx, "ras-router.service", strings.NewReplacer("{program}", machine.program, "{routes}", hosts.RoutesFile, "{sum}", sumOf(machine.program)).Replace(routerUnit)); err != nil {
		logger.Warn("the router couldn't be started; the way in waits for it", "err", err)
	} else {
		a.Routes, a.Traffic = hosts.RoutesFile, hosts.TrafficFile
	}
	return a.Run(ctx)
}

// runClusterAgent is `ras agent -cluster`: the agent as a pod of the
// cluster it releases to. The first time, it joins RAS with the one-time
// code a person gave it, making its own token and keeping it in a Secret
// beside itself; RAS only ever sees the token's hash. From then on it is
// the same machine to RAS, whichever pod it is.
func runClusterAgent(ctx context.Context, dir string, out io.Writer) error {
	where, err := config.ClusterFromEnv()
	if err != nil {
		return err
	}
	k := &agent.Kubernetes{API: where.API}
	token, err := k.Token(ctx)
	if err != nil {
		return err
	}
	logger := slog.New(slog.NewTextHandler(out, nil))
	if token == "" {
		if where.JoinCode == "" {
			return errors.New("this cluster has not joined RAS yet: make the one-time code with `ras host add -target NAME` and give it to the agent as the Secret ras-join, under code")
		}
		fresh, sum, err := newToken()
		if err != nil {
			return err
		}
		var joined struct{ ID, Target string }
		in := map[string]string{"code": where.JoinCode, "tokenSha256": sum}
		if err := (client{config.Client{URL: where.RAS}, out}).call(ctx, http.MethodPost, "/agent/join", in, &joined); err != nil {
			return err
		}
		if err := k.Keep(ctx, fresh); err != nil {
			return fmt.Errorf("%s joined %s, but its token couldn't be kept in the cluster, so the next pod couldn't call in. Fix this and join again with a new code: %w", joined.ID, joined.Target, err)
		}
		token = fresh
		logger.Info("joined", "as", joined.ID, "target", joined.Target)
	}
	logger.Info("agent started", "ras", where.RAS, "cluster", where.API)
	a := agent.New(where.RAS, token, dir, 0, agent.Systemd{}, logger)
	a.Containers = k
	return a.Run(ctx)
}

// drainTime is how long a stopping RAS waits for the requests under way:
// as long as the longest, a build's upload. The systemd unit gives it the
// same before it is killed.
const drainTime = 11 * time.Minute

// serve runs the HTTP server and the engine's clock until ctx ends, then
// stops both. told, when given, runs beside them: it keeps a chat told.
func serve(ctx context.Context, listen string, e *engine.Engine, handler http.Handler, told func(context.Context)) error {
	srv := &http.Server{
		Addr: listen, Handler: handler,
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second,
		// Long enough to answer a build that is uploaded to its targets first.
		WriteTimeout: 5 * time.Minute, IdleTimeout: 60 * time.Second,
	}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	var working sync.WaitGroup
	working.Go(func() {
		ticker := time.NewTicker(tickEvery)
		defer ticker.Stop()
		// After a start, targets are told the split the ledger says they
		// should serve. Hosts may not have called in yet and a platform may
		// be down, so it is tried every ten seconds until it has worked once.
		reasserted := false
		for n := 0; ; n++ {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				// A tick can include uploading a build to a target that has
				// never run the service, which takes far longer than a split.
				tick, cancel := context.WithTimeout(ctx, 5*time.Minute)
				if !reasserted && n%10 == 0 {
					reasserted = e.Reassert(tick) == nil
				}
				e.Tick(tick, now)
				cancel()
			}
		}
	})
	working.Go(func() {
		// Its own loop: reading a slow target's metrics must never hold up a release.
		// At once, so a release started right after a restart is planned
		// knowing how the service is doing.
		timer := time.NewTimer(0)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-timer.C:
				watch, cancel := context.WithTimeout(ctx, time.Minute)
				e.Observe(watch, now)
				cancel()
				timer.Reset(observeEvery)
			}
		}
	})

	if told != nil {
		working.Go(func() { told(ctx) })
	}

	failed := make(chan error, 1)
	go func() { failed <- srv.ListenAndServe() }()
	select {
	case err := <-failed:
		stop()
		working.Wait()
		return err
	case <-ctx.Done():
	}
	// A request under way is let finish: a build arriving, or one being
	// uploaded to its targets, takes minutes, and cut off it is lost.
	shutdown, cancel := context.WithTimeout(context.WithoutCancel(ctx), drainTime)
	defer cancel()
	err := srv.Shutdown(shutdown)
	working.Wait()
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
