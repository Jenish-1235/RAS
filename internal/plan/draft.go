package plan

import (
	"cmp"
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

	offered  string   // a port it is published on to anyone, other than 80: it may be the way in
	secrets  []unsure // settings named like secrets whose keeping is a person's call
	unwanted bool     // a person said it is no service RAS releases
}

// Wanted reports whether the draft is still proposed: a person may have
// said a folder RAS found is no service of theirs.
func (d Draft) Wanted() bool { return !d.unwanted }

// unsure is a setting named like a secret, and what RAS made of it.
type unsure struct{ key, said string }

// A Question is something RAS couldn't tell from the repository. Text is
// the sentence `ras plan` and the merge request show. Choices, when it has
// any, are the answers a person may give there and then, each with what it
// changes in the drafts; a question without them is answered by editing
// the manifest.
type Question struct {
	Text    string
	Choices []Choice

	set func(drafts []Draft, given string) error // for a question answered with a value, such as a path
}

// TakesValue reports whether the question is answered with a value a
// person types, such as a path, rather than one of its choices.
func (q Question) TakesValue() bool { return q.set != nil }

// Give writes a value a person typed into the drafts it concerns, or says
// why it can't be the answer.
func (q Question) Give(drafts []Draft, given string) error { return q.set(drafts, given) }

// on is what an answer does to one service's draft, found by name.
func on(service string, change func(d *Draft)) func([]Draft) {
	return func(drafts []Draft) {
		for i := range drafts {
			if drafts[i].Manifest.Service == service {
				change(&drafts[i])
			}
		}
	}
}

// healthQuestion asks for the page that answers when a service works.
// Without one RAS can only check that its port is open.
func healthQuestion(service, said string) Question {
	return Question{
		Text: "listens.health: " + said + " RAS only checks that the port of " + service + " is open, which an app that is broken or waiting to be set up also passes. Give the path of a page that answers when it works, such as /health.",
		set: func(drafts []Draft, given string) error {
			if !strings.HasPrefix(given, "/") || strings.ContainsAny(given, " \t\n") || len(given) > 200 {
				return fmt.Errorf("%q isn't a path; it starts with / and has no spaces, such as /health", given)
			}
			on(service, func(d *Draft) { d.Manifest.Listens.Health = given })(drafts)
			return nil
		},
	}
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
	if drafts != nil {
		drafts, notes = beside(repo, name, drafts)
	} else {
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

// expectQuestion asks for a text the health page shows only when the
// service works: an app waiting to be set up answers every page.
func expectQuestion(service string) Question {
	return Question{
		Text: "listens.expect: an app can answer its health page while it is broken or waiting to be set up. Give a text that page of " + service + " shows only when it works, or leave it.",
		set: func(drafts []Draft, given string) error {
			if strings.ContainsAny(given, "\n\r") || len(given) > 200 {
				return fmt.Errorf("%q isn't a text a page shows on one line", given)
			}
			for _, d := range drafts {
				if d.Manifest.Service == service && d.Manifest.Listens.Health == "" {
					return fmt.Errorf("give %s's health page first; the text is what that page shows", service)
				}
			}
			on(service, func(d *Draft) { d.Manifest.Listens.Expect = given })(drafts)
			return nil
		},
	}
}

// oneWayIn keeps the way in from outside to one service: a stage has one.
// One service the repository makes the way in on port 80 is drafted as it.
// Anything else is a person's call, so none is drafted as it and each asks:
// one service published on another port asks whether it is the way in, and
// several ask which one is.
func oneWayIn(drafts []Draft) []Draft {
	var candidates []string
	public := false
	for _, d := range drafts {
		if d.Manifest.Listens.Public || d.offered != "" {
			candidates = append(candidates, d.Manifest.Service)
			public = public || d.Manifest.Listens.Public
		}
	}
	var q Question
	switch {
	case len(candidates) == 0 || len(candidates) == 1 && public:
		return drafts
	case len(candidates) == 1:
		var port string
		for _, d := range drafts {
			port = max(port, d.offered)
		}
		q = Question{Text: fmt.Sprintf("listens.public: %s is published on port %s of the machine. If it is what people open from outside, say public: true: it becomes each stage's way in, on port 80 of each machine.", candidates[0], port), Choices: []Choice{
			{Answer: "yes, people open it", apply: on(candidates[0], func(d *Draft) { d.Manifest.Listens.Public = true })},
			{Answer: "no, only other services call it", apply: func([]Draft) {}},
		}}
	default:
		q = Question{Text: fmt.Sprintf("listens.public: %s are each reached from outside, and a stage has one way in. Say public: true on the one people open.", strings.Join(candidates, ", "))}
		for _, name := range candidates {
			q.Choices = append(q.Choices, Choice{Answer: name, apply: on(name, func(d *Draft) { d.Manifest.Listens.Public = true })})
		}
		q.Choices = append(q.Choices, Choice{Answer: "none of them", apply: func([]Draft) {}})
	}
	for i := range drafts {
		if d := &drafts[i]; d.Manifest.Listens.Public || d.offered != "" {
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
	switch d.Manifest.Listens.Port = build.Port; {
	case len(build.Ports) > 1:
		// EXPOSE 22 3000 is SSH and the web: which one the platform's port
		// leads to is a person's call, never the first one by chance.
		d.Manifest.Listens.Port = 0
		q := Question{Text: fmt.Sprintf("listens.port: %s exposes %s. Say which one the service answers on, the one other services and the way in reach.", build.Dockerfile, strings.Trim(fmt.Sprint(build.Ports), "[]"))}
		for _, port := range build.Ports {
			q.Choices = append(q.Choices, Choice{Answer: fmt.Sprint(port), apply: on(s.Name, func(d *Draft) { d.Manifest.Listens.Port = port })})
		}
		d.Asks = append(d.Asks, q)
		d.Asks = append(d.Asks, healthQuestion(s.Name, "nothing in the repository says which page answers when it works, so"), expectQuestion(s.Name))
	case build.Port == 0:
		d.ask(fmt.Sprintf("listens.port: %s exposes no port. Say which port the service answers on inside its container, or leave listens out if nothing calls it.", build.Dockerfile))
	default:
		d.Guessed = append(d.Guessed, fmt.Sprintf("listens.port: %s exposes %d", build.Dockerfile, build.Port))
		d.Asks = append(d.Asks, healthQuestion(s.Name, "nothing in the repository says which page answers when it works, so"), expectQuestion(s.Name))
	}
	if len(build.Volumes) > 0 {
		kept := build.Volumes[0]
		d.Asks = append(d.Asks, Question{Text: fmt.Sprintf("data: %s declares %s a VOLUME, so the image keeps something there. If it is data the service keeps, say data: %s, or every release starts it empty.", build.Dockerfile, strings.Join(build.Volumes, ", "), kept), Choices: []Choice{
			{Answer: "data it keeps", apply: on(s.Name, func(d *Draft) { d.Manifest.Data = cmp.Or(d.Manifest.Data, kept) })},
			{Answer: "not data it keeps", apply: func([]Draft) {}},
		}})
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
