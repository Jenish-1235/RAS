package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/Jenish-1235/ras/first-attempt/drivers/hosts"
	"github.com/Jenish-1235/ras/first-attempt/forges/gitlab"
	"github.com/Jenish-1235/ras/first-attempt/internal/config"
	"github.com/Jenish-1235/ras/first-attempt/internal/engine"
	"github.com/Jenish-1235/ras/first-attempt/internal/plan"
)

// migration is the one job RAS knows where to put without being told:
// before a new version takes traffic.
const migration = "migrate"

// runAttach is `ras attach`: put a repository under RAS in one step. It
// reads the checkout for its services, tells RAS about them, and makes the
// project's pipeline RAS's. Nothing is written to the repository.
func runAttach(ctx context.Context, args []string, out io.Writer) error {
	flags := flag.NewFlagSet("attach", flag.ContinueOnError)
	dir := flags.String("dir", ".", "a checkout of the repository")
	name := flags.String("service", "", "what to call a repository that is one service; the project's own name when left out")
	skip := flags.String("skip", "", "services of the repository to leave out, separated by commas")
	if err := flags.Parse(args); err != nil {
		return err
	}
	settings, err := config.ClientFromEnv()
	if err != nil {
		return err
	}
	token, err := config.ForgeTokenFromEnv()
	if err != nil {
		return err
	}
	forge, projectPath, err := remote(ctx, *dir)
	if err != nil {
		return err
	}
	projects := gitlab.Projects{URL: forge, Token: token}
	project, err := projects.Find(ctx, projectPath)
	if err != nil {
		return err
	}

	found := plan.Services(os.DirFS(*dir))
	if len(found) == 1 && found[0].Name == "" {
		if found[0].Name = *name; *name == "" {
			found[0].Name = path.Base(project.Path)
		}
	}
	origin := &engine.Origin{ID: project.ID, Path: project.Path}
	var services []engine.Service
	var notes, left []string
	clash := clashes(found)
	for _, s := range found {
		service, note, err := described(s, origin)
		switch {
		case slices.Contains(strings.Split(*skip, ","), s.Name):
			left = append(left, fmt.Sprintf("  %-26s you said to skip it", s.Name))
		case err != nil:
			left = append(left, fmt.Sprintf("  %-26s %v", s.Name, err))
		case clash[s.Name] != "":
			left = append(left, fmt.Sprintf("  %-26s %s", s.Name, clash[s.Name]))
		default:
			services, notes = append(services, service), append(notes, note)
		}
	}
	if len(services) == 0 {
		return fmt.Errorf("nothing in %s can be attached:\n%s", project.Path, strings.Join(left, "\n"))
	}

	var reply struct{ Services []engine.Service }
	in := map[string][]engine.Service{"services": services}
	if err := (client{settings, out}).call(ctx, http.MethodPost, "/api/attachments", in, &reply); err != nil {
		return err
	}
	fmt.Fprintf(out, "Attached %s to RAS: %s, released along %s.\n\n", project.Path, count(len(services), "service"), strings.Join(stages(reply.Services), ", "))
	for i, s := range services {
		fmt.Fprintf(out, "  %-26s %s\n", s.Name, notes[i])
	}
	if len(left) > 0 {
		fmt.Fprintf(out, "\nLeft out:\n%s\n", strings.Join(left, "\n"))
	}

	pipeline := strings.TrimSuffix(settings.URL, "/") + "/forge/gitlab/pipeline.yml"
	if err := projects.UsePipeline(ctx, project.ID, pipeline); err != nil {
		return fmt.Errorf("RAS has the services, but the project still runs its old pipeline: %w. In the project's CI/CD settings, set the CI/CD configuration file to %s", err, pipeline)
	}
	fmt.Fprintf(out, "\nThe project's pipeline is now RAS's. The next push to its default branch is checked, built and released.\n")
	return nil
}

// described turns one service of a repository into what RAS is told about
// it, and a line that says the same to a person. It returns an error for a
// service RAS could not release, which says what is missing.
//
// How it runs is written for hosts, the one kind of target that has to be
// told. A target that needs no telling ignores it.
func described(s plan.Service, origin *engine.Origin) (engine.Service, string, error) {
	build := s.Plan.Build
	if build == nil {
		return engine.Service{}, "", errors.New("RAS found no Dockerfile, so it can't build it")
	}
	service := engine.Service{Name: s.Name, Origin: origin, Run: s.Plan.Run}
	note := "runs as its " + path.Join(s.Dir, ".ras.json") + " says"
	if len(service.Run) == 0 {
		if build.Port == 0 {
			return engine.Service{}, "", fmt.Errorf("its Dockerfile exposes no port, so RAS can't tell how to check that it runs; say how in %s, such as %s", path.Join(s.Dir, ".ras.json"), example)
		}
		run, err := json.Marshal(hosts.Run{
			Container: &hosts.Container{Publish: []string{fmt.Sprintf("%d:%d", build.Port, build.Port)}},
			Health:    fmt.Sprintf("tcp://127.0.0.1:%d", build.Port),
		})
		if err != nil {
			return engine.Service{}, "", err
		}
		service.Run, note = run, fmt.Sprintf("listens on %d", build.Port)
	}
	if slices.ContainsFunc(build.Parts, func(p plan.Part) bool { return p.Name == migration }) {
		service.Before = []string{migration}
		note += ", and runs its " + migration + " job before each stage's traffic"
	}
	return service, note, nil
}

// example is what a repository writes to say how a service runs on a host.
const example = `{"run": {"container": {"publish": ["8080:8080"]}, "health": "http://127.0.0.1:8080/healthz"}}`

// clashes finds the services RAS would publish on the same port of a host,
// which has each port once. It returns, by service, what to say about it. A
// service that says how it runs has chosen its own port and is left alone.
func clashes(found []plan.Service) map[string]string {
	byPort := map[int][]string{}
	for _, s := range found {
		if s.Plan.Build != nil && s.Plan.Build.Port != 0 && len(s.Plan.Run) == 0 {
			byPort[s.Plan.Build.Port] = append(byPort[s.Plan.Build.Port], s.Name)
		}
	}
	said := map[string]string{}
	for port, names := range byPort {
		for _, name := range names {
			if len(names) > 1 {
				said[name] = fmt.Sprintf("%s all listen on %d and a host has that port once; say where this one is published in its .ras.json, such as %s",
					strings.Join(names, ", "), port, example)
			}
		}
	}
	return said
}

// remote returns the GitLab a checkout's origin is on and the project's
// path there.
func remote(ctx context.Context, dir string) (forge, project string, err error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	address, err := exec.CommandContext(ctx, "git", "-C", dir, "remote", "get-url", "origin").Output()
	if err != nil {
		return "", "", fmt.Errorf("%s isn't a checkout with a remote called origin, so RAS can't tell which project it is", dir)
	}
	forge, project, ok := gitlab.Remote(string(address))
	if !ok {
		return "", "", fmt.Errorf("the origin of %s isn't the address of a project on a GitLab", dir)
	}
	return forge, project, nil
}

// stages names the stages the first of the services goes through. Services
// attached together take the same path unless one says otherwise.
func stages(services []engine.Service) []string {
	if len(services) == 0 {
		return nil
	}
	names := make([]string, len(services[0].Path))
	for i, stage := range services[0].Path {
		names[i] = stage.Name
	}
	return names
}

// count writes a number of things: "1 service", "3 services".
func count(n int, thing string) string {
	if n == 1 {
		return "1 " + thing
	}
	return fmt.Sprintf("%d %ss", n, thing)
}
