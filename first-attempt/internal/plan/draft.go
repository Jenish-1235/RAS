package plan

import (
	"fmt"
	"io/fs"
	"path"
	"strings"

	"github.com/Jenish-1235/ras/first-attempt/internal/manifest"
)

// migration is the one job RAS knows where to put without being told:
// before a new version takes traffic.
const migration = "migrate"

// Draft is the manifest RAS would write for a service that has none. It is
// a first draft for people to review, never something RAS acts on: what RAS
// follows is the manifest the repository holds.
type Draft struct {
	Dir      string            // the service's folder, where the manifest goes
	Manifest manifest.Manifest // what RAS made of the code
	Guessed  []string          // why each part of it is what it is
	Asks     []string          // what a person has to answer before it can be followed
}

// File is where the draft's manifest goes, from the repository's root.
func (d Draft) File() string { return path.Join(d.Dir, manifest.File) }

// Drafts reads a repository and drafts a manifest for each service it
// finds that has none yet. name is what a repository that is one service
// is called.
func Drafts(repo fs.FS, name string) []Draft {
	var drafts []Draft
	for _, s := range Services(repo) {
		if has(repo, path.Join(s.Dir, manifest.File)) {
			continue
		}
		if s.Name == "" {
			s.Name = name
		}
		drafts = append(drafts, draft(s))
	}
	return drafts
}

// draft turns what RAS read of one service into a manifest, and keeps
// apart what it guessed from what it has to ask.
func draft(s Service) Draft {
	d := Draft{Dir: s.Dir, Manifest: manifest.Manifest{Service: s.Name}, Asks: s.Plan.Unknown}
	for _, step := range s.Plan.Steps {
		name := strings.ReplaceAll(step.Name, " ", "-")
		check := manifest.Check{Image: step.Image, Run: step.Commands, Env: step.Env}
		for _, b := range step.Beside {
			check.Beside = append(check.Beside, manifest.Beside{Name: b.Name, Image: b.Image, Env: b.Env})
		}
		if d.Manifest.Checks == nil {
			d.Manifest.Checks = map[string]manifest.Check{}
		}
		d.Manifest.Checks[name] = check
		d.Guessed = append(d.Guessed, fmt.Sprintf("checks.%s: %s", name, step.Why))
		if step.Blocked != "" {
			d.Asks = append(d.Asks, fmt.Sprintf("checks.%s: its tests read %s and skip without it, and a test that skips passes. Give it under env, and what the tests need next to them under beside.", name, strings.Join(step.Skips, " and ")))
		}
	}
	build := s.Plan.Build
	if build == nil {
		d.Asks = append(d.Asks, "listens.port: say which port the service answers on inside its container.")
		return d
	}
	d.Manifest.Build.Dockerfile = build.Dockerfile
	d.Guessed = append(d.Guessed, "build: "+build.Why)
	// A Dockerfile kept in src sits beside the code it copies. One kept in
	// deploy, docker or build copies from the folder above it.
	if folder := path.Dir(build.Dockerfile); folder == "src" {
		d.Manifest.Build.Context = folder
		d.Guessed = append(d.Guessed, fmt.Sprintf("build.context: %s sits beside the code, so the build reads %s; change it if the Dockerfile copies from above", build.Dockerfile, folder))
	}
	if d.Manifest.Listens.Port = build.Port; build.Port == 0 {
		d.Asks = append(d.Asks, fmt.Sprintf("listens.port: %s exposes no port. Say which port the service answers on inside its container.", build.Dockerfile))
	} else {
		d.Guessed = append(d.Guessed, fmt.Sprintf("listens.port: %s exposes %d", build.Dockerfile, build.Port))
	}
	for _, part := range build.Parts {
		job := manifest.Job{Dockerfile: part.Dockerfile}
		if part.Name == migration {
			job.When = manifest.Before
			d.Guessed = append(d.Guessed, fmt.Sprintf("jobs.%s: %s; a migration runs before the new version takes traffic", part.Name, part.Why))
		} else {
			d.Asks = append(d.Asks, fmt.Sprintf("jobs.%s.when: say whether %s runs before or after a stage's traffic moves, or take the job out.", part.Name, part.Dockerfile))
		}
		if d.Manifest.Jobs == nil {
			d.Manifest.Jobs = map[string]manifest.Job{}
		}
		d.Manifest.Jobs[part.Name] = job
	}
	return d
}
