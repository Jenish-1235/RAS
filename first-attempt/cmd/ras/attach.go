package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/Jenish-1235/ras/first-attempt/forges/gitlab"
	"github.com/Jenish-1235/ras/first-attempt/internal/config"
	"github.com/Jenish-1235/ras/first-attempt/internal/engine"
	"github.com/Jenish-1235/ras/first-attempt/internal/manifest"
)

// runAttach is `ras attach`: put a repository under RAS in one step. It
// tells RAS which services the checkout's manifests describe and makes the
// project's pipeline RAS's. How each service runs is not said here: every
// build brings that with it, from the manifest of its own commit. Nothing
// is written to the repository.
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
	services := make([]engine.Service, len(found))
	for i, s := range found {
		services[i] = engine.Service{Name: s.Service, Origin: origin}
	}
	var reply struct{ Services []engine.Service }
	in := map[string][]engine.Service{"services": services}
	if err := (client{settings, out}).call(ctx, http.MethodPost, "/api/attachments", in, &reply); err != nil {
		return err
	}
	fmt.Fprintf(out, "Attached %s to RAS: %s, released along %s.\n\n", project.Path, count(len(services), "service"), strings.Join(stages(reply.Services), ", "))
	for _, s := range reply.Services {
		fmt.Fprintf(out, "  %-26s reached on port %d of each machine\n", s.Name, s.Port)
	}

	address := strings.TrimSuffix(settings.URL, "/") + "/forge/gitlab/pipeline.yml"
	if err := projects.UsePipeline(ctx, project.ID, address); err != nil {
		return fmt.Errorf("RAS has the services, but the project still runs its old pipeline: %w. In the project's CI/CD settings, set the CI/CD configuration file to %s", err, address)
	}
	fmt.Fprintf(out, "\nThe project's pipeline is now RAS's. The next push to its default branch is checked, built and released.\n")
	return nil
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
