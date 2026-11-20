package main

import (
	"context"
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

	"github.com/Jenish-1235/ras/forges/gitlab"
	"github.com/Jenish-1235/ras/internal/config"
	"github.com/Jenish-1235/ras/internal/engine"
	"github.com/Jenish-1235/ras/internal/manifest"
	"github.com/Jenish-1235/ras/internal/plan"
)

// proposed is the branch RAS puts drafted manifests on.
const proposed = "ras/describe-services"

// runAttach is `ras attach`: put a repository under RAS in one step. It
// tells RAS which services the checkout's manifests describe and makes the
// project's pipeline RAS's. How each service runs is not said here: every
// build brings that with it, from the manifest of its own commit.
//
// A repository that describes no service yet gets a merge request with a
// drafted manifest for each, and nothing else is changed: its pipeline
// stays its own until its people have reviewed and merged what RAS wrote.
func runAttach(ctx context.Context, args []string, out io.Writer) error {
	flags := flag.NewFlagSet("attach", flag.ContinueOnError)
	dir := flags.String("dir", ".", "a checkout of the repository")
	only := flags.String("stages", "", "the stages of the platform's path these services go through, separated by commas, when not all of them")
	reason := flags.String("reason", "", "why, when an agent attaches under a grant")
	draft := flags.Bool("draft", false, "open a merge request with a manifest for each service that has none, in a repository that already describes some")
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
	repo := os.DirFS(*dir)
	found, err := manifest.Find(repo)
	if err != nil {
		return err
	}
	forge, err := trusted(ctx, client{settings, out})
	if err != nil {
		return err
	}
	projectPath, err := remote(ctx, *dir, forge)
	if err != nil {
		return err
	}
	projects := gitlab.Projects{URL: forge, Token: token}
	project, err := projects.Find(ctx, projectPath)
	if err != nil {
		return err
	}

	// Only what RAS can build is worth proposing: a draft with no
	// Dockerfile behind it describes nothing.
	all, read := plan.Drafts(repo, path.Base(project.Path))
	drafts := slices.DeleteFunc(all, func(d plan.Draft) bool {
		return d.Manifest.Build.Dockerfile == "" && d.Manifest.Image == ""
	})
	switch {
	case len(found) == 0 && len(drafts) == 0:
		return fmt.Errorf("RAS found no service in %s: no %s and no Dockerfile", project.Path, manifest.File)
	case len(found) == 0 || (*draft && len(drafts) > 0):
		if err := request(ctx, out, projects, project, drafts, read); err != nil {
			return err
		}
	case len(drafts) > 0:
		fmt.Fprintf(out, "%s without a %s, so not attached: %s. `ras attach -draft` opens a merge request with one for each.\n\n", count(len(drafts), "folder"), manifest.File, strings.Join(drafted(drafts), ", "))
	}
	if len(found) == 0 {
		fmt.Fprintf(out, "\nNothing is attached yet and the project's pipeline is untouched. Merge it, pull, and run `ras attach` again.\n")
		return nil
	}

	origin := &engine.Origin{ID: project.ID, Path: project.Path}
	var stagesOf []string
	if *only != "" {
		stagesOf = strings.Split(*only, ",")
	}
	services := make([]engine.Service, len(found))
	for i, s := range found {
		services[i] = engine.Service{Name: s.Service, Origin: origin, Stages: stagesOf}
	}
	var reply struct{ Services []engine.Service }
	in := map[string]any{"services": services, "reason": *reason}
	if err := (client{settings, out}).call(ctx, http.MethodPost, "/api/attachments", in, &reply); err != nil {
		return err
	}
	fmt.Fprintf(out, "Attached %s to RAS: %s, released along %s.\n\n", project.Path, count(len(services), "service"), strings.Join(stages(reply.Services), ", "))
	for _, s := range reply.Services {
		fmt.Fprintf(out, "  %-26s reached on port %d of each machine\n", s.Name, s.Port)
	}

	address := strings.TrimSuffix(settings.URL, "/") + "/forge/gitlab/pipeline.yml"
	if err := projects.UsePipeline(ctx, project, address); err != nil {
		return fmt.Errorf("RAS has the services, but the project still runs its old pipeline: %w. In the project's CI/CD settings, set the CI/CD configuration file to %s", err, address)
	}
	if project.PipelinesOff {
		fmt.Fprintf(out, "\nThe project's CI/CD was switched off, so RAS switched it on, for the project's members only.")
	}
	fmt.Fprintf(out, "\nThe project's pipeline is now RAS's. The next push to its default branch is checked, built and released.\n")
	return nil
}

// request opens the merge request that gives each drafted service its
// manifest, and says where it is and what in it is still to be decided.
// What RAS read of the repository as a whole comes first: it belongs to
// no one service.
func request(ctx context.Context, out io.Writer, projects gitlab.Projects, project gitlab.Project, drafts []plan.Draft, read []string) error {
	proposal := gitlab.Proposal{Branch: proposed, Title: "Describe each service in a " + manifest.File, Files: map[string]string{}}
	var body strings.Builder
	fmt.Fprintf(&body, "RAS read this repository and drafted a `%s` for each service: what it is built from, what is checked before it is built, and where it listens.\n\n", manifest.File)
	fmt.Fprintf(&body, "From the merge on, RAS follows these files and guesses nothing, so review them like code. Until then nothing about this project changes.\n")
	if len(read) > 0 {
		fmt.Fprintf(&body, "\n### The repository\n")
		list(&body, "What RAS read, and what it left out", read)
	}
	for _, d := range drafts {
		content, err := d.Manifest.Write()
		if err != nil {
			return err
		}
		proposal.Files[d.File()] = string(content)
		fmt.Fprintf(&body, "\n### %s (`%s`)\n", d.Manifest.Service, d.File())
		list(&body, "What RAS guessed, and why", d.Guessed)
		list(&body, "What a person has to decide before merging", d.Asked())
	}
	proposal.Description = body.String()
	address, fresh, err := projects.Propose(ctx, project, proposal)
	if err != nil {
		return err
	}
	if !fresh {
		fmt.Fprintf(out, "A merge request with the manifests RAS drafted is already open:\n  %s\n", address)
		return nil
	}
	fmt.Fprintf(out, "%s in %s had no %s. RAS drafted one for each and opened a merge request:\n  %s\n\n", count(len(drafts), "service"), project.Path, manifest.File, address)
	for _, d := range drafts {
		fmt.Fprintf(out, "  %-26s %s\n", d.Manifest.Service, d.File())
		for _, ask := range d.Asked() {
			fmt.Fprintf(out, "      to decide: %s\n", ask)
		}
	}
	return nil
}

// list writes a titled list in Markdown, or nothing when it is empty.
func list(to io.Writer, title string, lines []string) {
	if len(lines) == 0 {
		return
	}
	fmt.Fprintf(to, "\n%s:\n", title)
	for _, line := range lines {
		fmt.Fprintf(to, "- %s\n", line)
	}
}

// drafted names the services RAS drafted a manifest for.
func drafted(drafts []plan.Draft) []string {
	names := make([]string, len(drafts))
	for i, d := range drafts {
		names[i] = d.Manifest.Service
	}
	return names
}

// trusted asks RAS which GitLab it takes pipelines from. The person's own
// GitLab token is sent there and nowhere else: never to wherever a
// checkout's origin happens to point.
func trusted(ctx context.Context, ras client) (string, error) {
	var forge struct{ URL string }
	if err := ras.call(ctx, http.MethodGet, "/api/forge", nil, &forge); err != nil {
		return "", fmt.Errorf("RAS didn't say which GitLab it takes pipelines from, so your GitLab token was sent nowhere: %w", err)
	}
	if err := config.Secure(forge.URL); err != nil {
		return "", fmt.Errorf("the GitLab RAS takes pipelines from: %w", err)
	}
	return strings.TrimSuffix(forge.URL, "/"), nil
}

// remote returns the path of the checkout's project on forge. Its origin's
// address isn't repeated in an error, since it may hold credentials.
func remote(ctx context.Context, dir, forge string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	address, err := exec.CommandContext(ctx, "git", "-C", dir, "remote", "get-url", "origin").Output()
	if err != nil {
		return "", fmt.Errorf("%s isn't a checkout with a remote called origin, so RAS can't tell which project it is", dir)
	}
	project, ok := gitlab.ProjectOn(forge, string(address))
	if !ok {
		return "", fmt.Errorf("the origin of %s isn't a project on %s, the GitLab RAS takes pipelines from, so your GitLab token was sent nowhere. Point origin at the project there (git remote set-url origin %s/<group>/<project>.git) and run ras attach again", dir, forge, forge)
	}
	return project, nil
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
