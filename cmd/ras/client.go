package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/Jenish-1235/ras/drivers/cloudflare"
	"github.com/Jenish-1235/ras/drivers/hosts"
	"github.com/Jenish-1235/ras/internal/config"
	"github.com/Jenish-1235/ras/internal/engine"
	"github.com/Jenish-1235/ras/internal/ledger"
	"github.com/Jenish-1235/ras/internal/manifest"
	"github.com/Jenish-1235/ras/internal/server"
)

// client is the command line talking to a running RAS over its API. It
// decides nothing: it sends what was typed and prints what came back.
type client struct {
	config.Client
	out io.Writer
}

func (c client) run(ctx context.Context, args []string) error {
	switch {
	case args[0] == "status":
		return c.status(ctx)
	case args[0] == "check":
		return c.check(ctx)
	case args[0] == "rehearse":
		return c.rehearse(ctx, args[1:])
	case args[0] == "adopt":
		return c.adopt(ctx, args[1:])
	case args[0] == "release" && (len(args) == 1 || strings.HasPrefix(args[1], "-")):
		return c.release(ctx, args[1:])
	case args[0] == "retire":
		return c.retire(ctx, args[1:])
	case args[0] == "host" && len(args) > 1 && args[1] == "add":
		return c.addHost(ctx, args[2:])
	case args[0] == "drill":
		return c.drill(ctx, args[1:])
	case len(args) >= 2 && args[0] == "version" && args[1] == "push":
		return c.push(ctx, args[2:])
	case len(args) >= 2 && args[0] == "release" && args[1] == "start":
		return c.start(ctx, args[2:])
	case len(args) >= 3 && args[0] == "release":
		return c.act(ctx, args[1], args[2], args[3:])
	}
	return fmt.Errorf("that isn't a full command; run `ras help`")
}

// check prints what RAS still needs around it. It fails when something
// must be put right, so a script can stop there.
func (c client) check(ctx context.Context) error {
	var answer struct{ Checks []server.Check }
	if err := c.call(ctx, http.MethodGet, "/api/checks", nil, &answer); err != nil {
		return err
	}
	broken := 0
	for _, check := range answer.Checks {
		fmt.Fprintf(c.out, "%-8s %s: %s\n", check.State, check.Name, check.Said)
		if check.Fix != "" {
			fmt.Fprintf(c.out, "%-8s %s\n", "", check.Fix)
		}
		if check.State == toFix {
			broken++
		}
	}
	if broken > 0 {
		return fmt.Errorf("%s to put right", count(broken, "thing"))
	}
	return nil
}

func (c client) status(ctx context.Context) error {
	var view engine.View
	if err := c.call(ctx, http.MethodGet, "/api/state", nil, &view); err != nil {
		return err
	}
	fmt.Fprintf(c.out, "%s\n\n", view.Headline)
	for _, s := range view.Services {
		fmt.Fprintf(c.out, "%-10s", s.Name)
		for i, st := range s.Path {
			running := s.Live[i]
			if running == "" {
				running = "-"
			}
			fmt.Fprintf(c.out, "  %s %-8s", st.Name, running)
		}
		switch {
		case s.Proof == nil:
			fmt.Fprint(c.out, "  path untested")
		case s.Proof.Caught:
			fmt.Fprint(c.out, "  path proven")
		default:
			fmt.Fprint(c.out, "  path FAILED its drill")
		}
		fmt.Fprintln(c.out)
	}
	for _, r := range view.Releases {
		if r.Status == engine.Progressing || r.Status == engine.Paused || r.Status == engine.RollingBack {
			fmt.Fprintf(c.out, "\n%s  %s %s\n  %s\n", r.ID, r.Service, r.Version.Tag, r.Explanation.Sentence)
		}
	}
	return nil
}

func (c client) push(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("version push", flag.ContinueOnError)
	var v engine.Version
	flags.StringVar(&v.Service, "service", "", "service the build belongs to")
	flags.StringVar(&v.Tag, "tag", "", "version tag, such as 1.4.0")
	flags.StringVar(&v.Ref, "ref", "", "the target's own ID for this version")
	flags.StringVar(&v.Commit, "commit", "", "commit it was built from")
	flags.StringVar(&v.Digest, "digest", "", "SHA-256 of the artifact")
	flags.BoolVar(&v.Drill, "drill", false, "a deliberately broken build, to prove the path catches it")
	if err := flags.Parse(args); err != nil {
		return err
	}
	var result struct{ Release *engine.Release }
	if err := c.call(ctx, http.MethodPost, "/api/versions", v, &result); err != nil {
		return err
	}
	if result.Release == nil {
		fmt.Fprintf(c.out, "Pushed %s %s. It releases by hand: `ras release start`.\n", v.Service, v.Tag)
		return nil
	}
	fmt.Fprintf(c.out, "Pushed %s %s. Release %s started.\n", v.Service, v.Tag, result.Release.ID)
	return nil
}

// The kinds of build a target takes.
const (
	formatWorker  = "worker"  // a Cloudflare Worker: the bundle, its settings and its static files
	formatArchive = "archive" // a folder, as a .tar.gz
)

// release is the whole release step of a pipeline: pack the build, hand it
// to RAS, and optionally wait to see how the release ends.
func (c client) release(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("release", flag.ContinueOnError)
	service := flags.String("service", "", "service the build belongs to")
	dir := flags.String("dir", ".", "the app's folder (a Worker), the folder to ship (hosts), or with -image the repository that holds the service's ras.yaml")
	image := flags.String("image", "", "for a service that runs as a container: its image, pinned by digest")
	parts := map[string]string{}
	flags.Func("part", "another image built with it, as NAME=IMAGE, such as a migration; may be repeated", func(value string) error {
		name, ref, ok := strings.Cut(value, "=")
		if !ok || name == "" || !hosts.IsImage(ref) {
			return fmt.Errorf("a part is NAME=IMAGE, with the image pinned by its digest")
		}
		parts[name] = ref
		return nil
	})
	tag := flags.String("tag", "", "version tag; the date and the commit when left out")
	commit := flags.String("commit", c.Commit, "commit the build was made from")
	wait := flags.Bool("wait", false, "follow the release and fail if it is rolled back")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *service == "" {
		return fmt.Errorf("say which service: ras release -service NAME")
	}
	if *tag == "" {
		*tag = time.Now().UTC().Format("20060102-150405")
		if len(*commit) >= 8 {
			*tag = time.Now().UTC().Format("20060102") + "-" + (*commit)[:8]
			// A version is never pushed twice, so each run of a job has its
			// own: running the job again for the same commit must work.
			if c.Job != "" {
				*tag += "-" + c.Job
			}
		}
	}

	version := engine.Version{Service: *service, Tag: *tag, Commit: *commit}
	if *image != "" {
		// The registry holds the image; RAS is told exactly which one.
		if !hosts.IsImage(*image) {
			return fmt.Errorf("-image must be pinned by its digest, like registry.example.com/%s@sha256:<64 hex characters>: a tag can point at something else after it was tested", *service)
		}
		version.Ref = *image
		if len(parts) > 0 {
			version.Parts = parts
		}
		if err := asManifestSays(&version, *dir); err != nil {
			return err
		}
	} else {
		if len(parts) > 0 {
			return fmt.Errorf("-part goes with -image: parts are the other images built with a container service")
		}
		sum, err := c.handOver(ctx, *service, *dir)
		if err != nil {
			return err
		}
		version.Artifact = sum
	}
	var result struct{ Release *engine.Release }
	if err := c.call(ctx, http.MethodPost, "/api/versions", version, &result); err != nil {
		return err
	}
	if result.Release == nil {
		fmt.Fprintf(c.out, "%s %s is ready and waits to be asked for: ras release start -service %s -version %s\n", *service, *tag, *service, *tag)
		return nil
	}
	fmt.Fprintf(c.out, "Release %s started: %s %s.\n", result.Release.ID, *service, *tag)
	if !*wait {
		return nil
	}
	return c.follow(ctx, result.Release.ID)
}

// asManifestSays adds to a version what its service's manifest, as of this
// commit, says about running it: where it listens, what it is started
// with, the data it keeps, its settings, and which of its parts are jobs:
// when each runs and on which stages. So a changed port is
// released, and rolled back, with the code that changed it. A service with
// no manifest under dir is handed over as it is.
func asManifestSays(v *engine.Version, dir string) error {
	found, err := manifest.Find(os.DirFS(dir))
	if err != nil {
		return err
	}
	for _, s := range found {
		if s.Service != v.Service {
			continue
		}
		v.Listens = &engine.Listens{Port: s.Listens.Port, Health: s.Listens.Health, Expect: s.Listens.Expect, Public: s.Listens.Public, Internal: s.Listens.Internal, Host: s.Listens.Host}
		v.Command, v.Data, v.OnRequest = s.Command, s.Data, s.Release == manifest.OnRequest
		v.Needs, v.Alias = s.Needs, s.Alias
		for _, name := range slices.Sorted(maps.Keys(s.Settings)) {
			setting := s.Settings[name]
			v.Settings = append(v.Settings, engine.Setting{Name: name, Value: setting.Value, From: setting.From, As: setting.As, Secret: setting.Secret, Generate: setting.Generate})
		}
		if t := s.Trial; t != nil {
			v.Trial = &engine.Trial{Path: cmp.Or(t.Path, s.Listens.Health, "/"), Rate: cmp.Or(t.Rate, 20), Seconds: t.Seconds(), On: t.On, Slower: t.Slower, Errors: t.Errors}
		}
		for _, name := range slices.Sorted(maps.Keys(s.Jobs)) {
			job := s.Jobs[name]
			v.Jobs = append(v.Jobs, engine.Job{Name: name, Command: job.Command, After: job.When == manifest.After, On: job.On, Every: int(job.Interval() / time.Second)})
			// A job that runs the service's own image takes that image.
			if len(job.Command) > 0 {
				if v.Parts == nil {
					v.Parts = map[string]string{}
				}
				v.Parts[name] = v.Ref
			}
		}
	}
	return nil
}

// handOver packs the build in dir the way the service's target takes it,
// hands it to RAS and returns its SHA-256.
func (c client) handOver(ctx context.Context, service, dir string) (string, error) {
	var kind struct{ Format string }
	if err := c.call(ctx, http.MethodGet, "/api/services/"+url.PathEscape(service)+"/format", nil, &kind); err != nil {
		return "", err
	}
	var build bytes.Buffer
	pack := hosts.Pack
	if kind.Format == formatWorker {
		pack = cloudflare.Pack
	}
	if err := pack(dir, &build); err != nil {
		return "", err
	}
	var stored struct {
		SHA256 string
		Size   int64
	}
	if err := c.send(ctx, "/api/artifacts?service="+url.QueryEscape(service), &build, &stored); err != nil {
		return "", err
	}
	fmt.Fprintf(c.out, "Handed RAS a %d KB build of %s (%s).\n", stored.Size>>10, service, stored.SHA256[:12])
	return stored.SHA256, nil
}

// follow prints what a release says each time it changes, until it ends.
func (c client) follow(ctx context.Context, id string) error {
	last := ""
	for {
		var view engine.View
		if err := c.call(ctx, http.MethodGet, "/api/state", nil, &view); err != nil {
			return err
		}
		for _, r := range view.Releases {
			if r.ID != id {
				continue
			}
			says := r.Explanation.Brief
			if says == "" {
				says = r.Explanation.Sentence
			}
			if says != last {
				fmt.Fprintf(c.out, "  %s\n", says)
				last = says
			}
			switch r.Status {
			case engine.Completed:
				return nil
			case engine.RolledBack, engine.Superseded:
				if r.Said != "" {
					fmt.Fprintf(c.out, "  It said: %s\n", r.Said)
				}
				return fmt.Errorf("release %s ended %s", id, r.Status)
			case engine.Paused:
				// A pipeline can't resume it, so waiting would only hold a runner.
				return fmt.Errorf("release %s is paused and needs a person: `ras status` says why", id)
			}
			// A release that waits for a person to approve is going as it
			// should; holding the pipeline until then would only turn it red.
			if r.Explanation.Needs == "approval" {
				fmt.Fprintf(c.out, "  It goes on when a person approves. The pipeline's part is done.\n")
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(3 * time.Second):
		}
	}
}

// addHost makes the one-time code a machine joins with and prints the line
// to run on that machine.
func (c client) addHost(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("host add", flag.ContinueOnError)
	target := flags.String("target", "", "the stage's group of machines the new one joins")
	name := flags.String("name", "", "what to call the machine; RAS picks when left out")
	cluster := flags.Bool("cluster", false, "what joins is a Kubernetes cluster, which is one machine to RAS")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *target == "" {
		return fmt.Errorf("say which group of machines it joins: ras host add -target NAME")
	}
	var invite struct {
		Code    string
		Expires time.Time
	}
	in := map[string]string{"target": *target, "name": *name}
	if err := c.call(ctx, http.MethodPost, "/api/hosts", in, &invite); err != nil {
		return err
	}
	if *cluster {
		fmt.Fprintf(c.out, "Run these against the cluster, within %d minutes. The code works once:\n\n", int(time.Until(invite.Expires).Round(time.Minute).Minutes()))
		fmt.Fprintf(c.out, "  kubectl apply -f %s/cluster.yaml\n", strings.TrimSuffix(c.URL, "/"))
		fmt.Fprintf(c.out, "  kubectl -n ras-system create secret generic ras-join --from-literal=code=%s\n\n", invite.Code)
		fmt.Fprintf(c.out, "An agent starts in the cluster, makes its own token there, and calls in as part of %s. RAS holds no credential for the cluster.\n", *target)
		return nil
	}
	fmt.Fprintf(c.out, "Run this on the machine, within %d minutes. It works once:\n\n", int(time.Until(invite.Expires).Round(time.Minute).Minutes()))
	fmt.Fprintf(c.out, "  curl -fsSL %s/join.sh | sudo sh -s -- %s\n\n", strings.TrimSuffix(c.URL, "/"), invite.Code)
	fmt.Fprintf(c.out, "It fetches the ras program from RAS, makes the machine's own token there, and starts its agent as part of %s.\n", *target)
	return nil
}

// retire takes a service down everywhere RAS released it.
func (c client) retire(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("retire", flag.ContinueOnError)
	in := map[string]*string{
		"service": flags.String("service", "", "service to take down"),
		"reason":  flags.String("reason", "", "why, recorded with it"),
	}
	if err := flags.Parse(args); err != nil {
		return err
	}
	if err := c.call(ctx, http.MethodPost, "/api/retirements", in, nil); err != nil {
		return err
	}
	fmt.Fprintf(c.out, "Retired %s. Its targets were told to run nothing; what its jobs changed is left as it is.\n", *in["service"])
	return nil
}

func (c client) drill(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("drill", flag.ContinueOnError)
	in := map[string]*string{
		"service": flags.String("service", "", "service whose path to prove"),
		"reason":  flags.String("reason", "", "why, recorded with the drill"),
	}
	if err := flags.Parse(args); err != nil {
		return err
	}
	var r engine.Release
	if err := c.call(ctx, http.MethodPost, "/api/drills", in, &r); err != nil {
		return err
	}
	fmt.Fprintf(c.out, "Drill %s started: a broken copy of the running build is going to %s.\n", r.ID, r.Stages[0].Name)
	return nil
}

// send uploads a build. Unlike call, the body is the build's bytes and the
// wait is long: a large build on a slow link takes minutes.
func (c client) send(ctx context.Context, path string, build io.Reader, out any) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimSuffix(c.URL, "/")+path, build)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Content-Type", "application/gzip")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("can't reach RAS at %s: %w", c.URL, err)
	}
	defer res.Body.Close()
	return answer(res, out)
}

func (c client) adopt(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("adopt", flag.ContinueOnError)
	var v engine.Version
	flags.StringVar(&v.Service, "service", "", "service that is already running")
	flags.StringVar(&v.Tag, "tag", "", "tag of the version that runs now")
	flags.StringVar(&v.Ref, "ref", "", "the target's own ID for that version")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if err := c.call(ctx, http.MethodPost, "/api/adoptions", v, nil); err != nil {
		return err
	}
	fmt.Fprintf(c.out, "RAS now knows %s runs %s. Nothing was deployed; the next release will be a canary against it.\n", v.Service, v.Tag)
	return nil
}

func (c client) start(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("release start", flag.ContinueOnError)
	in := map[string]*string{
		"service": flags.String("service", "", "service to release"),
		"version": flags.String("version", "", "version tag to release"),
		"reason":  flags.String("reason", "", "why, recorded with the release"),
	}
	if err := flags.Parse(args); err != nil {
		return err
	}
	var r engine.Release
	if err := c.call(ctx, http.MethodPost, "/api/releases", in, &r); err != nil {
		return err
	}
	fmt.Fprintf(c.out, "Release %s started: %s %s in %d stages.\n", r.ID, r.Service, r.Version.Tag, len(r.Stages))
	return nil
}

func (c client) act(ctx context.Context, action, id string, args []string) error {
	flags := flag.NewFlagSet("release "+action, flag.ContinueOnError)
	reason := flags.String("reason", "", "why, recorded with the release")
	if err := flags.Parse(args); err != nil {
		return err
	}
	path := fmt.Sprintf("/api/releases/%s/%s", id, action)
	if err := c.call(ctx, http.MethodPost, path, map[string]string{"reason": *reason}, nil); err != nil {
		return err
	}
	fmt.Fprintf(c.out, "Done: %s %s.\n", action, id)
	return nil
}

func (c client) rehearse(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("rehearse", flag.ContinueOnError)
	service := flags.String("service", "", "service to rehearse")
	version := flags.String("version", "", "version tag; the newest when empty")
	if err := flags.Parse(args); err != nil {
		return err
	}
	var r engine.Rehearsal
	if err := c.call(ctx, http.MethodPost, "/api/rehearsals", map[string]string{"service": *service, "version": *version}, &r); err != nil {
		return err
	}
	fmt.Fprintf(c.out, "Rehearsal of %s %s. Nothing was touched.\n\nIf it's healthy\n  %s\n\nIf it's broken\n  %s\n", r.Service, r.Version, r.Healthy.Answer, r.Broken.Answer)
	return nil
}

// pull is `ras ledger pull FILE`: take a copy of a running RAS's whole
// ledger. The copy is checked before it replaces the file: every event
// must follow the one before it. A RAS started with the copy as its
// ledger knows everything the first one knew, so this is the backup.
func (c client) pull(ctx context.Context, file string) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(c.URL, "/")+"/api/ledger", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("can't reach RAS at %s: %w", c.URL, err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return answer(res, nil)
	}
	part := file + ".part"
	copyTo, err := os.OpenFile(part, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	kept := false
	defer func() {
		if !kept {
			_ = os.Remove(part) // a copy that didn't replace the file is no backup
		}
	}()
	_, err = io.Copy(copyTo, res.Body)
	if closeErr := copyTo.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return fmt.Errorf("the copy was cut short: %w", err)
	}
	count, head, err := ledger.Check(part)
	if err != nil {
		return fmt.Errorf("the copy doesn't check out, so %s was left as it was: %w", file, err)
	}
	if err := ledger.Continues(file, part); err != nil {
		return fmt.Errorf("%w, so %s was left as it was", err, file)
	}
	if err := os.Rename(part, file); err != nil {
		return err
	}
	kept = true
	fmt.Fprintf(c.out, "Copied %d events to %s. Each one follows the one before it.\nLast event: %s\nTo restore, start RAS with this file as its ledger.\n", count, file, head)
	return nil
}

// call sends one request and decodes the answer into out. An API error
// comes back as its own sentence.
func (c client) call(ctx context.Context, method, path string, in, out any) error {
	// Handing over a version waits while RAS uploads it to its targets.
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()

	var body io.Reader
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimSuffix(c.URL, "/")+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("can't reach RAS at %s: %w", c.URL, err)
	}
	defer res.Body.Close()

	return answer(res, out)
}

// answer decodes a reply from RAS into out. A refusal comes back as its own
// sentence.
func answer(res *http.Response, out any) error {
	raw, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if err != nil {
		return err
	}
	if res.StatusCode >= 300 {
		var failure struct{ Error struct{ Message string } }
		if json.Unmarshal(raw, &failure) == nil && failure.Error.Message != "" {
			return fmt.Errorf("%s", failure.Error.Message)
		}
		if res.StatusCode == http.StatusNotFound && res.Request != nil {
			return fmt.Errorf("RAS doesn't know %s: it is older than this ras program, so update it", res.Request.URL.Path)
		}
		return fmt.Errorf("RAS answered %s", res.Status)
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(raw, out)
}
