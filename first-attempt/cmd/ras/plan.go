package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"

	"github.com/Jenish-1235/ras/first-attempt/forges/gitlab"
	"github.com/Jenish-1235/ras/first-attempt/internal/config"
	"github.com/Jenish-1235/ras/first-attempt/internal/engine"
	"github.com/Jenish-1235/ras/first-attempt/internal/plan"
)

// runPlan is `ras plan`: read a repository and say what its pipeline should
// run and why. With -pipeline it writes that pipeline for a forge instead,
// which is how a project gets a pipeline nobody wrote.
func runPlan(ctx context.Context, args []string, out io.Writer) error {
	flags := flag.NewFlagSet("plan", flag.ContinueOnError)
	dir := flags.String("dir", ".", "the repository to read")
	forge := flags.String("pipeline", "", "write the pipeline for this forge instead of describing it: gitlab")
	service := flags.String("service", "", "the service the build belongs to; RAS is asked when left out")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if _, err := os.Stat(*dir); err != nil {
		return fmt.Errorf("read the repository: %w", err)
	}
	services := plan.Services(os.DirFS(*dir))
	p := services[0].Plan

	switch *forge {
	case "":
		if len(services) > 1 {
			list(out, services)
		} else {
			describe(out, p)
		}
		return nil
	case "gitlab":
		if len(services) > 1 {
			return fmt.Errorf("this repository holds %d services, and RAS writes a pipeline for one service at a time today", len(services))
		}
	default:
		return fmt.Errorf("RAS can't write a pipeline for %q yet; it knows gitlab", *forge)
	}

	settings, err := config.ClientFromEnv()
	if err != nil {
		return err
	}
	// Only a run that may release has to say what it releases, and only that
	// run is believed by RAS: a merge request's run asks RAS for nothing.
	if settings.MayRelease && *service == "" {
		// A pipeline is tied to the services of its project, so RAS knows.
		var view engine.View
		if err := (client{settings, out}).call(ctx, http.MethodGet, "/api/state", nil, &view); err != nil {
			return err
		}
		if len(view.Me.Services) != 1 {
			return fmt.Errorf("say which service this repository builds: ras plan -pipeline gitlab -service NAME")
		}
		*service = view.Me.Services[0]
	}
	pipeline, err := gitlab.Render(p, gitlab.Run{Service: *service, RAS: strings.TrimSuffix(settings.URL, "/"), Release: settings.MayRelease})
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "%s\n", pipeline)
	return err
}

// list prints a repository that holds several services: one line each, and
// how to see the whole plan of one.
func list(out io.Writer, services []plan.Service) {
	fmt.Fprintf(out, "This repository holds %d services.\n\n", len(services))
	for _, s := range services {
		steps := make([]string, 0, len(s.Plan.Steps)+1)
		for _, step := range s.Plan.Steps {
			steps = append(steps, step.Name)
		}
		if s.Plan.Build != nil {
			steps = append(steps, "build")
		}
		does := strings.Join(steps, ", ")
		if does == "" {
			does = "nothing yet"
		}
		gaps := ""
		if n := len(s.Plan.Unknown); n == 1 {
			gaps = "1 thing RAS couldn't tell"
		} else if n > 1 {
			gaps = fmt.Sprintf("%d things RAS couldn't tell", n)
		}
		fmt.Fprintf(out, "  %-26s %-8s %-20s %s\n", s.Name, strings.Join(s.Plan.Languages, "+"), does, gaps)
	}
	fmt.Fprintf(out, "\nFor the whole plan of one, and the file behind each step: ras plan -dir %s\n", services[0].Dir)
}

// describe prints a plan for a person: each step, what it runs and the file
// that made RAS choose it.
func describe(out io.Writer, p plan.Plan) {
	if len(p.Languages) > 0 {
		fmt.Fprintf(out, "This is a %s project.\n", strings.Join(p.Languages, " and "))
	}
	for _, step := range p.Steps {
		fmt.Fprintf(out, "\n  %-6s %s\n", step.Name, step.Commands[len(step.Commands)-1])
		fmt.Fprintf(out, "         in %s, because %s\n", step.Image, step.Why)
		for _, service := range step.Beside {
			fmt.Fprintf(out, "         with %s beside it, as %s, because %s says so\n", service.Image, service.Name, ".ras.json")
		}
		if step.Blocked != "" {
			fmt.Fprintf(out, "         NOT TRUSTED: %s\n", step.Blocked)
		}
	}
	if p.Build != nil {
		fmt.Fprintf(out, "\n  %-6s the image %s describes\n         because %s\n", "build", p.Build.Dockerfile, p.Build.Why)
		for _, part := range p.Build.Parts {
			fmt.Fprintf(out, "\n  %-6s the %s image %s describes\n         because %s\n", "build", part.Name, part.Dockerfile, part.Why)
		}
	}
	if len(p.Unknown) > 0 {
		fmt.Fprint(out, "\nWhat RAS couldn't tell:\n")
		for _, gap := range p.Unknown {
			fmt.Fprintf(out, "  - %s\n", gap)
		}
	}
}
