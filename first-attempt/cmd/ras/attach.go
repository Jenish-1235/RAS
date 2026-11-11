package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/Jenish-1235/ras/first-attempt/drivers/hosts"
	"github.com/Jenish-1235/ras/first-attempt/forges/gitlab"
	"github.com/Jenish-1235/ras/first-attempt/internal/config"
	"github.com/Jenish-1235/ras/first-attempt/internal/engine"
	"github.com/Jenish-1235/ras/first-attempt/internal/manifest"
)

// runAttach is `ras attach`: put a repository under RAS in one step. It
// reads the manifests the checkout holds, tells RAS about each service, and
// makes the project's pipeline RAS's. Nothing is written to the repository.
func runAttach(ctx context.Context, args []string, out io.Writer) error {
	flags := flag.NewFlagSet("attach", flag.ContinueOnError)
	dir := flags.String("dir", ".", "a checkout of the repository")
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
	found, err := manifest.Find(os.DirFS(*dir))
	if err != nil {
		return err
	}
	if len(found) == 0 {
		return fmt.Errorf("this checkout has no %s, so RAS doesn't know what its services are. Run `ras plan -write` to draft one for each service, review and commit them, then attach", manifest.File)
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

	origin := &engine.Origin{ID: project.ID, Path: project.Path}
	var services []engine.Service
	var notes, left []string
	clash := clashes(found)
	for _, s := range found {
		service, note, err := described(s, origin)
		switch {
		case err != nil:
			left = append(left, fmt.Sprintf("  %-26s %v", s.Service, err))
		case clash[s.Service] != "":
			left = append(left, fmt.Sprintf("  %-26s %s", s.Service, clash[s.Service]))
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

	address := strings.TrimSuffix(settings.URL, "/") + "/forge/gitlab/pipeline.yml"
	if err := projects.UsePipeline(ctx, project.ID, address); err != nil {
		return fmt.Errorf("RAS has the services, but the project still runs its old pipeline: %w. In the project's CI/CD settings, set the CI/CD configuration file to %s", err, address)
	}
	fmt.Fprintf(out, "\nThe project's pipeline is now RAS's. The next push to its default branch is checked, built and released.\n")
	return nil
}

// described turns one service's manifest into what RAS is told about it,
// and a line that says the same to a person.
//
// How it runs is written for hosts, the one kind of target that has to be
// told, with its own port published on the machine. A target that needs no
// telling ignores it.
func described(s manifest.Located, origin *engine.Origin) (engine.Service, string, error) {
	port := s.Listens.Port
	health := fmt.Sprintf("tcp://127.0.0.1:%d", port)
	if s.Listens.Health != "" {
		health = fmt.Sprintf("http://127.0.0.1:%d%s", port, s.Listens.Health)
	}
	run, err := json.Marshal(hosts.Run{Container: &hosts.Container{Publish: []string{fmt.Sprintf("%d:%d", port, port)}}, Health: health})
	if err != nil {
		return engine.Service{}, "", err
	}
	service := engine.Service{Name: s.Service, Origin: origin, Run: run}
	note := fmt.Sprintf("listens on %d", port)
	for _, job := range sortedNames(s.Jobs) {
		if s.Jobs[job].When != manifest.Before {
			return engine.Service{}, "", fmt.Errorf("its %s job runs after a stage's traffic, which RAS can't place yet", job)
		}
		service.Before = append(service.Before, job)
		note += fmt.Sprintf(", runs %s before each stage's traffic", job)
	}
	return service, note, nil
}

// clashes finds the services that listen on the same port, which RAS would
// publish on the same port of a machine. It returns, by service, what to
// say about it.
func clashes(found []manifest.Located) map[string]string {
	byPort := map[int][]string{}
	for _, s := range found {
		byPort[s.Listens.Port] = append(byPort[s.Listens.Port], s.Service)
	}
	said := map[string]string{}
	for port, names := range byPort {
		for _, name := range names {
			if len(names) > 1 {
				said[name] = fmt.Sprintf("%s all listen on %d, and RAS can't yet give each its own port on a machine", strings.Join(names, ", "), port)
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
