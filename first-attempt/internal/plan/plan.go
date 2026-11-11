// Package plan works out what a repository's pipeline should run by reading
// the repository: what language it is, how it is linted and tested, and how
// it becomes something that can be released.
//
// It follows rules, not guesses. Every step says which file it came from,
// and what the rules can't tell is listed as unknown instead of being
// filled in. A language is one detector; a new language is a new detector.
package plan

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Step is one thing the pipeline runs before a build may be released.
type Step struct {
	Name     string            `json:"name"`              // what it checks: "lint", "test"
	Image    string            `json:"image"`             // the container its commands run in
	Commands []string          `json:"commands"`          // run in order; the first failure fails the step
	Why      string            `json:"why"`               // the file that makes RAS run it, and what it says
	Beside   []Backing         `json:"beside,omitempty"`  // what runs next to it, such as a database
	Env      map[string]string `json:"env,omitempty"`     // settings it runs with
	Skips    []string          `json:"skips,omitempty"`   // settings its tests skip without, as found in the code
	Blocked  string            `json:"blocked,omitempty"` // why it can't be trusted as it stands; the pipeline fails with this
}

// Backing is something a step needs running beside it, such as a database.
type Backing struct {
	Name  string            `json:"name"`  // the name the step reaches it by
	Image string            `json:"image"` // what to run
	Env   map[string]string `json:"env,omitempty"`
}

// Needs is what a repository says about itself that the rules can't see. It
// is the file .ras.json at the root, written once and reviewed like code.
type Needs struct {
	Test struct {
		Beside []Backing         `json:"beside"`
		Env    map[string]string `json:"env"`
	} `json:"test"`
	Run json.RawMessage `json:"run"`
}

// needsFile is where a repository says what the rules can't see.
const needsFile = ".ras.json"

// Build is how the repository becomes something a target can run.
type Build struct {
	Kind       string `json:"kind"`            // "image"
	Dockerfile string `json:"dockerfile"`      // its path in the repository
	Port       int    `json:"port,omitempty"`  // the port the Dockerfile says the service listens on; 0 when it says none
	Parts      []Part `json:"parts,omitempty"` // other images built with it, such as a migration
	Why        string `json:"why"`
}

// Part is another image built from the same commit as the service: a job
// that runs beside it. It is released with the service, never by itself.
type Part struct {
	Name       string `json:"name"` // "migrate" for Dockerfile.migrate
	Dockerfile string `json:"dockerfile"`
	Why        string `json:"why"`
}

// Plan is what RAS understood of a repository.
type Plan struct {
	Languages []string `json:"languages"`         // what the code is written in, as found
	Steps     []Step   `json:"steps"`             // the checks, in the order they run
	Build     *Build   `json:"build,omitempty"`   // nil when RAS can't tell how to build it
	Unknown   []string `json:"unknown,omitempty"` // what the rules couldn't tell, in words
	// Run is how the repository says the service runs, in its target's own
	// words, when .ras.json says. It is for what no file shows: where its
	// settings live on a host, or a port the world reaches it by.
	Run json.RawMessage `json:"run,omitempty"`
}

// detector recognises one language. It returns the language's name and its
// checks, or "" when the repository isn't written in it.
type detector func(repo fs.FS) (language string, steps []Step, unknown []string)

// The languages RAS understands. Order is the order their steps run in.
var detectors = []detector{python, node, golang, java, dotnet}

// Read works out the plan for the repository at repo's root.
func Read(repo fs.FS) Plan {
	var p Plan
	found := map[string][]Step{}
	for _, detect := range detectors {
		language, steps, unknown := detect(repo)
		if language == "" {
			continue
		}
		p.Languages = append(p.Languages, language)
		found[language] = steps
		p.Unknown = append(p.Unknown, unknown...)
	}
	var needs Needs
	if raw := read(repo, needsFile); raw != "" {
		if err := json.Unmarshal([]byte(raw), &needs); err != nil {
			p.Unknown = append(p.Unknown, needsFile+" isn't valid JSON, so RAS ignores what it says: "+err.Error())
		}
	}
	p.Run = needs.Run
	for _, language := range p.Languages {
		for _, step := range found[language] {
			if step.Name == "test" {
				step = answer(step, needs)
			}
			// One language needs no prefix; two would both have a "test".
			if len(p.Languages) > 1 {
				step.Name = strings.ToLower(language) + " " + step.Name
			}
			p.Steps = append(p.Steps, step)
		}
	}
	if len(p.Languages) == 0 {
		p.Unknown = append(p.Unknown, "RAS doesn't recognise the language of this repository, so it runs no checks. It knows Python, Node, Go, Java and .NET.")
	}

	if dockerfile := first(repo, dockerfiles...); dockerfile != "" {
		p.Build = &Build{Kind: "image", Dockerfile: dockerfile, Port: exposed(read(repo, dockerfile)),
			Why: dockerfile + " is the service's Dockerfile, so the build is the image it describes"}
		// A Dockerfile.<name> beside it is a job that belongs to the service,
		// such as a migration. It is built as the part <name> and released
		// with the service: leaving it out would ship half a release.
		others, _ := fs.Glob(repo, path.Join(path.Dir(dockerfile), "Dockerfile.*"))
		for _, other := range others {
			name := strings.TrimPrefix(path.Base(other), "Dockerfile.")
			switch {
			case name == "dockerignore" || slices.Contains(variants, name):
				// Another way to build the same service, not a job of its own.
			case partName.MatchString(name):
				p.Build.Parts = append(p.Build.Parts, Part{Name: name, Dockerfile: other,
					Why: other + " is beside the service's Dockerfile, so it is built as the part \"" + name + "\" and released with the service"})
			default:
				p.Unknown = append(p.Unknown, other+" looks like a second image, and RAS can't make a part's name from \""+name+"\". Use lower-case letters, digits and dashes.")
			}
		}
	} else {
		p.Unknown = append(p.Unknown, "RAS found no Dockerfile here or in deploy, docker, build or src, so it can't tell how to build this. Add one and RAS builds and releases its image.")
	}
	return p
}

var expose = regexp.MustCompile(`(?mi)^[ \t]*EXPOSE[ \t]+([0-9]{1,5})\b`)

// exposed returns the port a Dockerfile says its image listens on: the
// first one of its last EXPOSE, which is the one of the image that ships.
func exposed(dockerfile string) int {
	all := expose.FindAllStringSubmatch(dockerfile, -1)
	if len(all) == 0 {
		return 0
	}
	port, _ := strconv.Atoi(all[len(all)-1][1])
	return port
}

// variants are the names a second Dockerfile carries when it builds the
// service another way, for a developer's machine. Those are not parts.
var variants = []string{"debug", "dev", "development", "local", "test", "ci"}

var partName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,30}$`)

// Where a service's Dockerfile is looked for, in order.
var dockerfiles = []string{"Dockerfile", "deploy/Dockerfile", "docker/Dockerfile", "build/Dockerfile", "src/Dockerfile"}

// answer gives a test step what the repository says its tests need, and
// blocks it while a setting its tests skip without is still unanswered: a
// test that skips passes, and RAS won't call that tested.
func answer(step Step, needs Needs) Step {
	step.Beside, step.Env = needs.Test.Beside, needs.Test.Env
	var unanswered []string
	for _, name := range step.Skips {
		if _, given := needs.Test.Env[name]; !given {
			unanswered = append(unanswered, name)
		}
	}
	if len(unanswered) > 0 {
		step.Blocked = fmt.Sprintf("The tests read %s and skip without it, and RAS won't call skipped tests passed. Say what the tests need in %s at the root: {\"test\": {\"env\": {%q: \"...\"}, \"beside\": [{\"name\": \"...\", \"image\": \"...\"}]}}",
			strings.Join(unanswered, " and "), needsFile, unanswered[0])
	}
	return step
}

// has reports whether the repository has a file at path.
func has(repo fs.FS, path string) bool {
	info, err := fs.Stat(repo, path)
	return err == nil && !info.IsDir()
}

// read returns a file's text, or "" when it isn't there. A plan is made
// from what can be read; a file that can't be read counts as absent.
func read(repo fs.FS, path string) string {
	raw, err := fs.ReadFile(repo, path)
	if err != nil || len(raw) > 1<<20 {
		return ""
	}
	return string(raw)
}

// first returns the first of paths that the repository has, or "".
func first(repo fs.FS, paths ...string) string {
	for _, path := range paths {
		if has(repo, path) {
			return path
		}
	}
	return ""
}

// glob reports whether any file at the root matches one of the patterns.
func glob(repo fs.FS, patterns ...string) bool {
	for _, pattern := range patterns {
		if matches, err := fs.Glob(repo, pattern); err == nil && len(matches) > 0 {
			return true
		}
	}
	return false
}
