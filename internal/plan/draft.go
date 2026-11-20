package plan

import (
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"

	"github.com/Jenish-1235/ras/internal/manifest"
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
	Asks     []Question        // what a person has to answer before it can be followed
}

// A Question is something RAS couldn't tell from the repository. Text is
// the sentence `ras plan` and the merge request show. Choices, when it has
// any, are the answers a person may give there and then, each with what it
// changes in the drafts; a question without them is answered by editing
// the manifest.
type Question struct {
	Text    string
	Choices []Choice
}

// A Choice is one answer to a Question.
type Choice struct {
	Answer string
	apply  func(drafts []Draft)
}

// Apply writes the answer into the drafts it concerns, found by service
// name, so it holds however the drafts were filtered or ordered since.
func (c Choice) Apply(drafts []Draft) { c.apply(drafts) }

// ask adds a question that is answered by editing the manifest.
func (d *Draft) ask(text string) { d.Asks = append(d.Asks, Question{Text: text}) }

// Asked is every question as its sentence.
func (d Draft) Asked() []string {
	texts := make([]string, len(d.Asks))
	for i, q := range d.Asks {
		texts[i] = q.Text
	}
	return texts
}

// File is where the draft's manifest goes, from the repository's root.
func (d Draft) File() string { return path.Join(d.Dir, manifest.File) }

// Drafts reads a repository and drafts a manifest for each service it
// finds that has none yet. A Compose file at the root says what the
// services are; without one, every folder with a Dockerfile is a service.
// name is the repository's: what a repository that is one service is
// called, and what the names in its Compose file are put after.
//
// notes say what RAS read of the repository as a whole and what it left
// out, which belongs to no one service.
func Drafts(repo fs.FS, name string) (drafts []Draft, notes []string) {
	drafts = composeDrafts(repo, name)
	if drafts == nil {
		for _, s := range Services(repo) {
			if s.Name == "" {
				s.Name = name
			}
			drafts = append(drafts, draft(s))
		}
		drafts, notes = kubernetesDrafts(repo, name, drafts)
	}
	return slices.DeleteFunc(drafts, func(d Draft) bool { return has(repo, d.File()) }), notes
}

// oneWayIn keeps the way in from outside to one service: a stage has one.
// When the repository makes several of its services one, which it is is a
// person's call, so none is drafted as it and each asks.
func oneWayIn(drafts []Draft) []Draft {
	var public []string
	for _, d := range drafts {
		if d.Manifest.Listens.Public {
			public = append(public, d.Manifest.Service)
		}
	}
	if len(public) < 2 {
		return drafts
	}
	q := Question{Text: fmt.Sprintf("listens.public: %s are each reached from outside, and a stage has one way in. Say public: true on the one people open.", strings.Join(public, ", "))}
	for _, name := range public {
		q.Choices = append(q.Choices, Choice{Answer: name, apply: func(drafts []Draft) {
			for i := range drafts {
				if drafts[i].Manifest.Service == name {
					drafts[i].Manifest.Listens.Public = true
				}
			}
		}})
	}
	q.Choices = append(q.Choices, Choice{Answer: "none of them", apply: func([]Draft) {}})
	for i := range drafts {
		if d := &drafts[i]; d.Manifest.Listens.Public {
			d.Manifest.Listens.Public = false
			d.Guessed = without(d.Guessed, "listens.public")
			d.Asks = append(d.Asks, q)
		}
	}
	return drafts
}

// check adds the checks RAS read from a service's code to its draft, and
// what it couldn't tell about them.
func (d *Draft) check(p Plan) {
	for _, unknown := range p.Unknown {
		d.ask(unknown)
	}
	for _, step := range p.Steps {
		// ".NET test" is a name only once it is letters, digits and dashes.
		name := strings.Trim(unnamed.ReplaceAllString(strings.ToLower(step.Name), "-"), "-")
		if d.Manifest.Checks == nil {
			d.Manifest.Checks = map[string]manifest.Check{}
		}
		d.Manifest.Checks[name] = manifest.Check{Image: step.Image, Run: step.Commands}
		d.Guessed = append(d.Guessed, fmt.Sprintf("checks.%s: %s", name, step.Why))
		// A test that skips passes, and nobody should call that tested.
		if len(step.Skips) > 0 {
			d.ask(fmt.Sprintf("checks.%s: its tests read %s and skip without it, and a test that skips passes. Give it under env, and what the tests need next to them under beside.", name, strings.Join(step.Skips, " and ")))
		}
	}
}

// draft turns what RAS read of one service into a manifest, and keeps
// apart what it guessed from what it has to ask.
func draft(s Service) Draft {
	d := Draft{Dir: s.Dir, Manifest: manifest.Manifest{Service: s.Name}}
	d.check(s.Plan)
	build := s.Plan.Build
	if build == nil {
		d.ask("listens.port: say which port the service answers on inside its container.")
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
		d.ask(fmt.Sprintf("listens.port: %s exposes no port. Say which port the service answers on inside its container, or leave listens out if nothing calls it.", build.Dockerfile))
	} else {
		d.Guessed = append(d.Guessed, fmt.Sprintf("listens.port: %s exposes %d", build.Dockerfile, build.Port))
	}
	for _, part := range build.Parts {
		job := manifest.Job{Dockerfile: part.Dockerfile}
		if part.Name == migration {
			job.When = manifest.Before
			d.Guessed = append(d.Guessed, fmt.Sprintf("jobs.%s: %s; a migration runs before the new version takes traffic", part.Name, part.Why))
		} else {
			d.ask(fmt.Sprintf("jobs.%s.when: say whether %s runs before or after a stage's traffic moves, or take the job out.", part.Name, part.Dockerfile))
		}
		if d.Manifest.Jobs == nil {
			d.Manifest.Jobs = map[string]manifest.Job{}
		}
		d.Manifest.Jobs[part.Name] = job
	}
	return d
}
