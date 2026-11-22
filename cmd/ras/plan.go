package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Jenish-1235/ras/forges/gitlab"
	"github.com/Jenish-1235/ras/internal/config"
	"github.com/Jenish-1235/ras/internal/engine"
	"github.com/Jenish-1235/ras/internal/manifest"
	"github.com/Jenish-1235/ras/internal/plan"
)

// runPlan is `ras plan`: say what a repository's services are. A service is
// what its ras.yaml says. For a service that has none, RAS reads the code
// and shows the manifest it would write, with -write writes it, and never
// acts on it: a pipeline follows only what the repository holds.
func runPlan(ctx context.Context, args []string, out io.Writer) error {
	flags := flag.NewFlagSet("plan", flag.ContinueOnError)
	dir := flags.String("dir", ".", "the repository to read")
	forge := flags.String("pipeline", "", "write the pipeline for this forge instead: gitlab")
	write := flags.Bool("write", false, "write a ras.yaml for each service that has none")
	name := flags.String("service", "", "what to call a repository that is one service when drafting; its folder's name when left out")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if _, err := os.Stat(*dir); err != nil {
		return fmt.Errorf("read the repository: %w", err)
	}
	repo := os.DirFS(*dir)
	found, err := manifest.Find(repo)
	if err != nil {
		return err
	}
	switch *forge {
	case "":
	case "gitlab":
		return pipeline(ctx, *dir, found, out)
	default:
		return fmt.Errorf("RAS can't write a pipeline for %q yet; it knows gitlab", *forge)
	}

	if *name == "" {
		if full, err := filepath.Abs(*dir); err == nil {
			*name = strings.ToLower(filepath.Base(full))
		}
	}
	drafts, read := plan.Drafts(repo, *name)
	if *write {
		return writeDrafts(out, *dir, drafts)
	}
	describe(out, found)
	return propose(out, drafts, read)
}

// pipeline writes the pipeline the repository's manifests describe, for
// the services that are due.
//
// On a run that may release, a service RAS takes from this project is due
// when its files changed since the commit RAS last took a build of it
// from, and always when RAS never took one. So a service whose last
// pipeline failed is built again by the next push, whatever that push
// changed, and a pipeline run again for a commit RAS already has does
// nothing. Every other service, and every service on a run that may not
// release, is due when this push or merge request changed it.
func pipeline(ctx context.Context, dir string, found []manifest.Located, out io.Writer) error {
	if len(found) == 0 {
		return fmt.Errorf("this repository has no %s, so RAS doesn't know what its services are. Run `ras plan -write` in a checkout, review what it wrote, and merge it", manifest.File)
	}
	settings, err := config.ClientFromEnv()
	if err != nil {
		return err
	}
	// Only a run that may release asks RAS, and only that run is believed
	// by RAS: a merge request's run asks it for nothing.
	run := gitlab.Run{RAS: strings.TrimSuffix(settings.URL, "/"), Release: settings.MayRelease}
	built := map[string]string{}
	if settings.MayRelease {
		var view engine.View
		if err := (client{settings, out}).call(ctx, http.MethodGet, "/api/state", nil, &view); err != nil {
			return err
		}
		run.Takes = view.Me.Services
		for _, s := range view.Services {
			built[s.Name] = s.Commit
		}
	}
	var due []manifest.Located
	for _, s := range found {
		since := settings.Before
		if slices.Contains(run.Takes, s.Service) {
			since = built[s.Service]
		}
		if s.TouchedBy(changed(ctx, dir, since, settings.Commit)) {
			due = append(due, s)
		}
	}
	written, err := gitlab.Render(due, run)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "%s\n", written)
	return err
}

var commit = regexp.MustCompile(`^[0-9a-f]{7,64}$`)

// changed lists the files that differ between two commits of the repository
// in dir. It returns nil when that can't be told: a first push, where there
// is no commit before, a clone too shallow to hold it, or no git to ask.
func changed(ctx context.Context, dir, before, after string) []string {
	if !commit.MatchString(before) || !commit.MatchString(after) || strings.Trim(before, "0") == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	out, err := exec.CommandContext(ctx, "git", "-C", dir, "diff", "--name-only", before, after).Output()
	if err != nil {
		return nil
	}
	files := []string{}
	for _, file := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if file != "" {
			files = append(files, file)
		}
	}
	return files
}

// describe prints the services a repository describes: one line each.
func describe(out io.Writer, found []manifest.Located) {
	if len(found) == 0 {
		return
	}
	fmt.Fprintf(out, "This repository describes %s.\n\n", count(len(found), "service"))
	for _, s := range found {
		does := append(slices.Sorted(maps.Keys(s.Checks)), "build")
		if s.Image != "" {
			does[len(does)-1] = "the image " + s.Image
		}
		for _, job := range slices.Sorted(maps.Keys(s.Jobs)) {
			if every := s.Jobs[job].Every; every != "" {
				does = append(does, fmt.Sprintf("%s (every %s)", job, every))
				continue
			}
			does = append(does, fmt.Sprintf("%s (%s traffic)", job, s.Jobs[job].When))
		}
		listens := fmt.Sprintf("listens on %d", s.Listens.Port)
		if s.Listens.Port == 0 {
			listens = "listens on no port"
		}
		fmt.Fprintf(out, "  %-22s %-34s %s; %s\n", s.Service, filepath.Join(s.Dir, manifest.File), strings.Join(does, ", "), listens)
	}
	fmt.Fprintln(out)
}

// propose prints the manifest RAS would write for each service that has
// none: what it read of the repository as a whole, then each file, why
// each part is what it is, and what is left to answer.
func propose(out io.Writer, drafts []plan.Draft, read []string) error {
	if len(drafts) > 0 {
		notes(out, "What RAS read of the repository", read)
	}
	for _, d := range drafts {
		file, err := d.Manifest.Write()
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "%s has no %s. RAS would write %s:\n\n%s\n", d.Manifest.Service, manifest.File, d.File(), indent(string(file)))
		notes(out, "RAS guessed", d.Guessed)
		notes(out, "What RAS couldn't tell", d.Asked())
	}
	if len(drafts) > 0 {
		fmt.Fprintln(out, "Write these with `ras plan -write`, then review and commit them.")
	}
	return nil
}

// writeDrafts writes each draft's manifest into the checkout, making the
// folder it goes in. It never replaces a file that is there, and never
// writes outside the checkout, through a link or otherwise.
func writeDrafts(out io.Writer, dir string, drafts []plan.Draft) error {
	if len(drafts) == 0 {
		fmt.Fprintf(out, "Nothing to write: RAS found no service without a %s.\n", manifest.File)
		return nil
	}
	checkout, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer checkout.Close()
	for _, d := range drafts {
		content, err := d.Manifest.Write()
		if err != nil {
			return err
		}
		if d.Dir != "" {
			if err := checkout.MkdirAll(filepath.FromSlash(d.Dir), 0o755); err != nil {
				return fmt.Errorf("write %s: %w", d.File(), err)
			}
		}
		file, err := checkout.OpenFile(filepath.FromSlash(d.File()), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			return fmt.Errorf("write %s: %w", d.File(), err)
		}
		_, err = file.Write(content)
		if closeErr := file.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			return fmt.Errorf("write %s: %w", d.File(), err)
		}
		fmt.Fprintf(out, "Wrote %s\n", d.File())
		notes(out, "What RAS couldn't tell", d.Asked())
	}
	fmt.Fprintln(out, "Review them like code and commit them. From then on RAS follows these files and guesses nothing.")
	return nil
}

// notes prints a titled list, or nothing when the list is empty.
func notes(out io.Writer, title string, lines []string) {
	if len(lines) == 0 {
		return
	}
	fmt.Fprintf(out, "  %s:\n", title)
	for _, line := range lines {
		fmt.Fprintf(out, "    - %s\n", line)
	}
	fmt.Fprintln(out)
}

// indent sets text in from the margin, so a file reads apart from what is
// said about it.
func indent(text string) string {
	return "    " + strings.ReplaceAll(strings.TrimRight(text, "\n"), "\n", "\n    ") + "\n"
}
