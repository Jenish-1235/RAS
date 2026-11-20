// Package plan works out what a repository's pipeline should run by reading
// the repository: what language it is, how it is linted and tested, and how
// it becomes something that can be released.
//
// It follows rules, not guesses. Every step says which file it came from,
// and what the rules can't tell is listed as unknown instead of being
// filled in. A language is one detector; a new language is a new detector.
package plan

import (
	"io"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Step is one check RAS would have a pipeline run before a build.
type Step struct {
	Name     string   // what it checks: "lint", "test"
	Image    string   // the container its commands run in
	Commands []string // run in order; the first failure fails the step
	Why      string   // the file that makes RAS choose it, and what it says
	Skips    []string // settings its tests skip without, as found in the code
}

// Build is how the repository becomes something a target can run: the
// image its Dockerfile describes.
type Build struct {
	Dockerfile string   // its path in the repository
	Port       int      // the port the Dockerfile says the service listens on; 0 when it says none
	Ports      []int    // every port its last EXPOSE names: more than one is a person's call
	Volumes    []string // the folders it declares a VOLUME: the image keeps something there
	Parts      []Part   // other images built with it, such as a migration
	Why        string
}

// Part is another image built from the same commit as the service: a job
// that runs beside it. It is released with the service, never by itself.
type Part struct {
	Name       string // "migrate" for Dockerfile.migrate
	Dockerfile string
	Why        string
}

// Plan is what RAS understood of a repository.
type Plan struct {
	Languages []string // what the code is written in, as found
	Steps     []Step   // the checks, in the order they run
	Build     *Build   // nil when RAS can't tell how to build it
	Unknown   []string // what the rules couldn't tell, in words
}

// detector recognises one language. It returns the language's name and its
// checks, or "" when the repository isn't written in it.
type detector func(repo fs.FS) (language string, steps []Step, unknown []string)

// The languages RAS understands. Order is the order their steps run in.
var detectors = []detector{python, node, golang, java, dotnet}

// checked reads the languages of the code at repo's root and the checks
// each one's own files ask for.
func checked(repo fs.FS) Plan {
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
	for _, language := range p.Languages {
		for _, step := range found[language] {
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
	return p
}

// Read works out the plan for the repository at repo's root.
func Read(repo fs.FS) Plan {
	p := checked(repo)
	if dockerfile := first(repo, dockerfiles...); dockerfile != "" {
		p.builtFrom(repo, dockerfile)
	} else {
		p.Unknown = append(p.Unknown, "RAS found no Dockerfile here or in deploy, docker, build or src, so it can't tell how to build this. Add one and RAS builds and releases its image.")
	}
	return p
}

// builtFrom makes dockerfile the plan's build, with the parts beside it.
func (p *Plan) builtFrom(repo fs.FS, dockerfile string) {
	text := read(repo, dockerfile)
	ports := exposedAll(text)
	p.Build = &Build{Dockerfile: dockerfile, Port: exposed(text), Ports: ports, Volumes: volumes(text),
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
}

var expose = regexp.MustCompile(`(?mi)^[ \t]*EXPOSE[ \t]+([0-9]{1,5})\b`)

// exposedAll returns every port the last EXPOSE of a Dockerfile names,
// which is the image that ships: EXPOSE 22 3000 is [22 3000].
func exposedAll(dockerfile string) []int {
	lines := exposeLine.FindAllStringSubmatch(dockerfile, -1)
	if len(lines) == 0 {
		return nil
	}
	var ports []int
	for _, word := range strings.Fields(lines[len(lines)-1][1]) {
		if port, err := strconv.Atoi(strings.SplitN(word, "/", 2)[0]); err == nil && port > 0 && port < 65536 {
			ports = append(ports, port)
		}
	}
	return ports
}

var (
	exposeLine = regexp.MustCompile(`(?mi)^[ \t]*EXPOSE[ \t]+([^\n]+)$`)
	volumeLine = regexp.MustCompile(`(?mi)^[ \t]*VOLUME[ \t]+([^\n]+)$`)
)

// volumes returns the folders a Dockerfile declares a VOLUME, in either
// form: VOLUME /data or VOLUME ["/data", "/logs"].
func volumes(dockerfile string) []string {
	var found []string
	for _, line := range volumeLine.FindAllStringSubmatch(dockerfile, -1) {
		for _, word := range strings.FieldsFunc(line[1], func(r rune) bool { return strings.ContainsRune(" \t[],\"'", r) }) {
			if strings.HasPrefix(word, "/") && !slices.Contains(found, path.Clean(word)) {
				found = append(found, path.Clean(word))
			}
		}
	}
	return found
}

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

// has reports whether the repository has a file at path.
func has(repo fs.FS, name string) bool {
	info, err := fs.Stat(repo, name)
	if err != nil || info.IsDir() {
		return false
	}
	// A disk that ignores case finds docker/Dockerfile for docker/dockerfile,
	// and the runner that builds it won't: the name must be the real one.
	entries, err := fs.ReadDir(repo, path.Dir(name))
	return err == nil && slices.ContainsFunc(entries, func(e fs.DirEntry) bool { return e.Name() == path.Base(name) })
}

// read returns a file's text, or "" when it isn't there. A plan is made
// from what can be read; a file that can't be read counts as absent.
func read(repo fs.FS, path string) string {
	file, err := repo.Open(path)
	if err != nil {
		return ""
	}
	defer file.Close()
	// A link to a device or a pipe has no end; only a file is read, and
	// only so much of it.
	if info, err := file.Stat(); err != nil || !info.Mode().IsRegular() {
		return ""
	}
	raw, err := io.ReadAll(io.LimitReader(file, maxRead+1))
	if err != nil || len(raw) > maxRead {
		return ""
	}
	return string(raw)
}

// maxRead is the most of any one file of a repository drafting reads.
const maxRead = 1 << 20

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
