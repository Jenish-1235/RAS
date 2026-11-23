// Package manifest reads the file in which a service says what it is:
// ras.yaml, in the service's folder. RAS follows that file and guesses
// nothing, so what a pipeline does never depends on where a file happens
// to sit.
//
// A manifest names no machine, host path or container flag. Each kind of
// target turns it into its own terms.
package manifest

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

// File is the manifest's name. A folder that holds one is a service.
const File = "ras.yaml"

const (
	// maxSize bounds a manifest: it is a page, not a program.
	maxSize = 64 << 10
	// maxDepth is how far below the root a service's folder may be.
	maxDepth = 6
)

// Manifest is one service as its repository describes it.
type Manifest struct {
	Service string `yaml:"service"` // what RAS calls it
	// A service is built here, or is an image someone else made: one of
	// Build and Image.
	Build Build  `yaml:"build,omitempty"` // how it becomes an image
	Image string `yaml:"image,omitempty"` // or the image it is, such as redis:7.4-alpine
	// Command is what the image is started with, when not its own command.
	Command []string         `yaml:"command,omitempty"`
	Checks  map[string]Check `yaml:"checks,omitempty"`  // what must pass before it is built, by name: "lint", "test"
	Listens Listens          `yaml:"listens,omitempty"` // where it answers once it runs; left out by one that answers on no port, such as a worker
	Jobs    map[string]Job   `yaml:"jobs,omitempty"`    // what is run to its end for a release, by name: "migrate"
	// Settings is the environment the service runs with, by name.
	Settings map[string]Setting `yaml:"settings,omitempty"`
	// Needs names the services that must be live on a stage before this
	// one starts there. A service whose address it takes under settings is
	// needed already and isn't named again.
	Needs []string `yaml:"needs,omitempty"`
	// Alias is another name the services of this repository reach it by,
	// beside its own: the name their code already uses, such as db.
	Alias string `yaml:"alias,omitempty"`
	// Release says when a build of the service is released: as soon as it
	// is handed over, when left out, or only once someone asks for it.
	Release string `yaml:"release,omitempty"`
	// Data is a folder inside the container that outlives every version:
	// no release, rollback or retirement removes what it holds. It is kept
	// on the machine, so a service with data runs on one machine of a stage.
	Data string `yaml:"data,omitempty"`
	// Trial is a load test of every new version, run by RAS on the stages
	// it names once they have moved all their traffic.
	Trial *Trial `yaml:"trial,omitempty"`
}

// Trial is the load test RAS drives at a new version: so many requests a
// second at one path, for so long. The release goes back when too many
// fail, or when it answers slower than the version before by more than
// Slower percent at the 95th percentile.
type Trial struct {
	Path   string   `yaml:"path,omitempty"`   // what to ask; the health path when left out
	Rate   int      `yaml:"rate,omitempty"`   // requests a second; 20 when left out
	For    string   `yaml:"for,omitempty"`    // how long, such as 30s; 20s when left out
	On     []string `yaml:"on"`               // the stages that run it
	Slower *int     `yaml:"slower,omitempty"` // percent; 50 when left out, and 0 means not at all
	Errors *float64 `yaml:"errors,omitempty"` // percent of requests that may fail; 1 when left out, and 0 means none
}

// Seconds is how long the load test runs, or 0 when For can't be read.
func (t Trial) Seconds() int {
	if t.For == "" {
		return 20
	}
	length, err := time.ParseDuration(t.For)
	if err != nil || length%time.Second != 0 {
		return 0
	}
	return int(length / time.Second)
}

// Build is the image a service is made into. Both paths are relative to
// the manifest's folder and may point anywhere in the repository.
type Build struct {
	Dockerfile string `yaml:"dockerfile"`
	Context    string `yaml:"context,omitempty"` // the folder the build may read; the manifest's own when left out
}

// Check is one thing a pipeline runs before the service is built. It runs
// in the manifest's folder.
type Check struct {
	Image  string            `yaml:"image"`            // the container it runs in
	Run    []string          `yaml:"run"`              // its commands, in order
	Beside []Beside          `yaml:"beside,omitempty"` // what runs next to it, such as a database for the tests
	Env    map[string]string `yaml:"env,omitempty"`    // settings it runs with
}

// Beside is a container a check needs next to it. The check reaches it by Name.
type Beside struct {
	Name  string            `yaml:"name"`
	Image string            `yaml:"image"`
	Env   map[string]string `yaml:"env,omitempty"`
}

// Listens is where a service answers. Port is the one inside its
// container: which port of a machine it gets is the platform's business,
// so two services may both say 8080.
type Listens struct {
	Port   int    `yaml:"port"`
	Health string `yaml:"health,omitempty"` // the path that answers over HTTP when the service is healthy; without one, taking a connection is enough
	Expect string `yaml:"expect,omitempty"` // a text that page must show: answering with something else is not healthy
	// Public makes it a way in from outside: it answers on port 80 of each
	// machine, and on a cluster's load balancer.
	Public bool `yaml:"public,omitempty"`
	// Internal makes it reachable by its name only from inside the team's
	// network, never through the stage's public way in.
	Internal bool `yaml:"internal,omitempty"`
	// Host is its name under the domain of each stage that has one, such
	// as vote for vote.staging.example.com; without it, the service's name.
	Host string `yaml:"host,omitempty"`
}

// Setting is one entry of a service's environment. It is one of three
// kinds: a plain value, the address of something else, or a secret.
type Setting struct {
	Value string `yaml:"value,omitempty"` // a plain value, kept here in the repository
	// From names a service, or something the platform provides such as a
	// database: the setting is its address, which the platform knows.
	From string `yaml:"from,omitempty"`
	// As is the whole value when the address or the secret is only a part
	// of it, with {address} or {secret} where it goes: "redis://{address}",
	// "postgres://app:{secret}@db/app".
	As string `yaml:"as,omitempty"`
	// Secret names a value the machine keeps. It never enters the
	// repository or RAS. Two services of one repository that name the same
	// secret get the same value.
	Secret string `yaml:"secret,omitempty"`
	// Generate lets the machine make the secret the first time it is
	// needed. Without it a person must have put the value on the machine,
	// and a release is refused where it is missing.
	Generate bool `yaml:"generate,omitempty"`
}

// UnmarshalYAML lets a plain value be written as itself: LOG_LEVEL: info.
func (s *Setting) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.ScalarNode {
		s.Value = node.Value
		return nil
	}
	if node.Kind != yaml.MappingNode {
		return errors.New("a setting is a value, or one of {from: NAME} and {secret: NAME}")
	}
	// The keys are checked here: a decoder's strictness doesn't reach
	// inside a type that reads itself.
	for i := 0; i < len(node.Content); i += 2 {
		if key := node.Content[i].Value; key != "value" && key != "from" && key != "as" && key != "secret" && key != "generate" {
			return fmt.Errorf("a setting has no %q; it is a value, or one of {from: NAME} and {secret: NAME}", key)
		}
	}
	type fields Setting
	return node.Decode((*fields)(s))
}

// MarshalYAML writes a plain value as itself.
func (s Setting) MarshalYAML() (any, error) {
	if s.From == "" && s.Secret == "" {
		return s.Value, nil
	}
	type fields Setting
	return fields(s), nil
}

// OnRequest is the Release of a service whose builds wait to be asked for.
const OnRequest = "on-request"

// The moments of a stage a job can run at.
const (
	Before = "before" // before the new version takes any traffic: a migration
	After  = "after"  // once it takes all of it: a test of the new version
)

// Job is a program run to its end: at one moment of every stage's release,
// or every so often against the version that is live. It is an image of
// its own, built from Dockerfile, or the service's own image started with
// Command, as a service that migrates with its own binary does.
type Job struct {
	Dockerfile string   `yaml:"dockerfile,omitempty"`
	Command    []string `yaml:"command,omitempty"`
	When       string   `yaml:"when,omitempty"` // before or after
	// Every makes it a job that runs on a schedule and not at a release:
	// "15m", "24h". Runs start on the clock, so one for every 24h starts
	// at midnight UTC.
	Every string `yaml:"every,omitempty"`
	// On names the stages that run the job. Every stage does when left
	// out. A load test belongs on staging and nowhere near production.
	On []string `yaml:"on,omitempty"`
}

// How close together and how far apart a scheduled job's runs may start.
const (
	minEvery = time.Minute
	maxEvery = 30 * 24 * time.Hour
)

// maxPath is the longest health or load-test path, the same as RAS takes
// with a version: a manifest that passes here is never refused there.
const maxPath = 200

// ownJobs are the names of the jobs RAS's pipeline gives a service of its
// own. A check under one of them would take its place.
var ownJobs = []string{"build", "pin", "release"}

// Interval is how far apart a scheduled job's runs start, or 0 for a job
// that runs at a release, or whose Every can't be read.
func (j Job) Interval() time.Duration {
	every, err := time.ParseDuration(j.Every)
	if err != nil {
		return 0
	}
	return every
}

var (
	name = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,29}[a-z0-9])?$`)
	// image is a ready-made image's name: a registry when not the usual
	// one, its path, and a tag or a digest.
	image = regexp.MustCompile(`^([a-z0-9.-]+(:[0-9]+)?/)?[a-z0-9]+([._/-][a-z0-9]+)*(:[A-Za-z0-9][A-Za-z0-9._-]*)?(@sha256:[0-9a-f]{64})?$`)
	// setting is what an entry of the environment may be called.
	setting = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)
)

const (
	maxSettings = 64
	maxValue    = 4096
	maxCommand  = 32
)

// Parse reads one manifest. A key it doesn't know is an error: in a file
// people review, a misspelt key must not pass as nothing.
func Parse(raw []byte) (Manifest, error) {
	var m Manifest
	decoder := yaml.NewDecoder(bytes.NewReader(raw))
	decoder.KnownFields(true)
	if err := decoder.Decode(&m); err != nil {
		return Manifest{}, err
	}
	return m, m.validate()
}

func (m Manifest) validate() error {
	switch {
	case !name.MatchString(m.Service):
		return fmt.Errorf("service: %q isn't a name RAS can use; lower-case letters, digits and dashes, at most 31", m.Service)
	case m.Image == "" && m.Build.Dockerfile == "":
		return errors.New("build.dockerfile: say where the service's Dockerfile is, or name a ready-made image under image")
	case m.Image != "" && (m.Build != Build{} || len(m.Jobs) > 0):
		return errors.New("image: a service is an image someone else made or one built here, not both; build and jobs go with a Dockerfile")
	case m.Image != "" && !image.MatchString(m.Image):
		return fmt.Errorf("image: %q isn't an image's name, such as redis:7.4-alpine", m.Image)
	case len(m.Command) > maxCommand:
		return fmt.Errorf("command: at most %d words", maxCommand)
	case m.Data != "" && (!path.IsAbs(m.Data) || path.Clean(m.Data) != m.Data):
		return errors.New("data: it is a folder inside the container, written in full, such as /data")
	case m.Listens.Port < 0 || m.Listens.Port > 65535:
		return errors.New("listens.port: it is the port the service answers on inside its container; leave listens out for one that answers on none")
	case m.Listens.Port == 0 && m.Listens.Health != "":
		return errors.New("listens.health: a health path is asked on a port, so say which under listens.port")
	case m.Listens.Port == 0 && m.Listens.Public:
		return errors.New("listens.public: the way in from outside leads to a port, so say which under listens.port")
	case m.Listens.Internal && (m.Listens.Public || m.Listens.Port == 0):
		return errors.New("listens.internal: a service is reached from outside (public) or from inside (internal), not both, and on a port")
	case m.Listens.Host != "" && ((!m.Listens.Public && !m.Listens.Internal) || !name.MatchString(m.Listens.Host)):
		return fmt.Errorf("listens.host: %q names a public or internal service under its stage's domain, such as vote; it goes with public: true or internal: true", m.Listens.Host)
	case m.Alias != "" && !name.MatchString(m.Alias):
		return fmt.Errorf("alias: %q isn't a name a service can be reached by, such as db", m.Alias)
	case slices.ContainsFunc(m.Needs, func(needed string) bool { return !name.MatchString(needed) || needed == m.Service }):
		return errors.New("needs: it lists other services, by name")
	case m.Listens.Health != "" && (!strings.HasPrefix(m.Listens.Health, "/") || len(m.Listens.Health) > maxPath || len(m.Listens.Expect) > maxPath):
		return errors.New("listens.health: it is the path the service answers on over HTTP when healthy, such as /healthz")
	case m.Listens.Expect != "" && m.Listens.Health == "":
		return errors.New("listens.expect: a text to expect goes with the health path whose page shows it")
	case m.Release != "" && m.Release != OnRequest:
		return fmt.Errorf("release: leave it out to release every build, or say %s", OnRequest)
	}
	if t := m.Trial; t != nil {
		switch {
		case m.Listens.Port == 0:
			return errors.New("trial: a load test asks the service on its port, so say which under listens.port")
		case t.Path != "" && (!strings.HasPrefix(t.Path, "/") || len(t.Path) > maxPath):
			return errors.New("trial.path: it is the path the load test asks for, such as /healthz")
		case t.Rate < 0 || t.Rate > 500 || t.Seconds() < 5 || t.Seconds() > 300:
			return errors.New("trial: rate is requests a second, at most 500, and for is how long, such as 30s, between 5s and 5m")
		case len(t.On) == 0 || slices.ContainsFunc(t.On, func(stage string) bool { return !name.MatchString(stage) }):
			return errors.New("trial.on: name the stages that run the load test, such as [staging]; load belongs where it can do no harm")
		case t.Slower != nil && (*t.Slower < 0 || *t.Slower > 1000), t.Errors != nil && (*t.Errors < 0 || *t.Errors > 100):
			return errors.New("trial: slower is how many percent slower than the version before it may be, and errors how many percent of requests may fail")
		}
	}
	for check, c := range m.Checks {
		if !name.MatchString(check) || c.Image == "" || len(c.Run) == 0 {
			return fmt.Errorf("checks.%s: a check has a short name, the image it runs in and the commands it runs", check)
		}
		if slices.Contains(ownJobs, check) {
			return fmt.Errorf("checks.%s: the pipeline has a job of that name for the service itself; call the check something else", check)
		}
		for _, b := range c.Beside {
			if !name.MatchString(b.Name) || b.Image == "" {
				return fmt.Errorf("checks.%s.beside: what runs beside a check has a name to reach it by and an image", check)
			}
		}
	}
	if len(m.Settings) > maxSettings {
		return fmt.Errorf("settings: a service has at most %d", maxSettings)
	}
	for key, s := range m.Settings {
		switch {
		case !setting.MatchString(key):
			return fmt.Errorf("settings.%s: a setting is named like an environment variable", key)
		case s.Value != "" && (s.From != "" || s.Secret != ""), s.From != "" && s.Secret != "":
			return fmt.Errorf("settings.%s: it is one thing: a value, {from: NAME} or {secret: NAME}", key)
		case s.Secret == "true" || s.Secret == "false" || (s.Secret != "" && !name.MatchString(s.Secret)):
			return fmt.Errorf("settings.%s.secret: name the secret, such as {secret: api-key}", key)
		case s.From != "" && s.As != "" && strings.Count(s.As, "{address}") != 1:
			return fmt.Errorf("settings.%s.as: it says how the address named by from is written, with {address} once, such as redis://{address}", key)
		case s.Secret != "" && s.As != "" && strings.Count(s.As, "{secret}") != 1:
			return fmt.Errorf("settings.%s.as: it is the whole value the secret is a part of, with {secret} once, such as postgres://app:{secret}@db/app", key)
		case s.As != "" && (s.From == "" && s.Secret == "" || strings.ContainsAny(s.As, "\r\n")):
			return fmt.Errorf("settings.%s.as: it goes with from or secret, on one line", key)
		case s.Generate && s.Secret == "":
			return fmt.Errorf("settings.%s.generate: only a secret can be made by the machine", key)
		case len(s.Value) > maxValue:
			return fmt.Errorf("settings.%s: a value has at most %d characters", key, maxValue)
		case s.From != "" && !name.MatchString(s.From):
			return fmt.Errorf("settings.%s.from: %q isn't the name of a service or of something the platform provides", key, s.From)
		}
	}
	for job, j := range m.Jobs {
		switch {
		case !name.MatchString(job) || (j.Dockerfile == "") == (len(j.Command) == 0):
			return fmt.Errorf("jobs.%s: a job has a short name, and either the Dockerfile of what it runs or the command the service's own image runs it with", job)
		case len(j.Command) > maxCommand:
			return fmt.Errorf("jobs.%s.command: at most %d words", job, maxCommand)
		case j.Every != "" && (j.When != "" || j.Interval() < minEvery || j.Interval() > maxEvery || j.Interval()%time.Second != 0):
			return fmt.Errorf("jobs.%s.every: it is how far apart its runs start, such as 15m or 24h, between a minute and 30 days, and goes without when", job)
		case j.Every == "" && j.When != Before && j.When != After:
			return fmt.Errorf("jobs.%s.when: say whether it runs before or after the stage's traffic moves, or how often it runs under every", job)
		case slices.ContainsFunc(j.On, func(stage string) bool { return !name.MatchString(stage) }):
			return fmt.Errorf("jobs.%s.on: it lists the stages that run the job, by name", job)
		}
	}
	return nil
}

// Write returns the manifest as the file it is read from.
func (m Manifest) Write() ([]byte, error) {
	var out bytes.Buffer
	out.WriteString("# What this service is and what it needs. RAS follows this file and guesses\n# nothing. Change it like code: through review.\n")
	encoder := yaml.NewEncoder(&out)
	encoder.SetIndent(2)
	if err := encoder.Encode(m); err != nil {
		return nil, err
	}
	return out.Bytes(), encoder.Close()
}

// Located is a manifest and the folder of the repository it was found in.
type Located struct {
	Manifest
	Dir string // "." for the repository's root
}

// Dockerfile is the service's Dockerfile, from the repository's root.
func (l Located) Dockerfile() string { return path.Join(l.Dir, l.Build.Dockerfile) }

// Context is the folder the service's build may read, from the repository's root.
func (l Located) Context() string { return path.Join(l.Dir, l.Build.Context) }

// JobDockerfile is the Dockerfile of one of the service's jobs, from the
// repository's root.
func (l Located) JobDockerfile(job string) string { return path.Join(l.Dir, l.Jobs[job].Dockerfile) }

// notCode names folders that hold no service of the repository's own.
var notCode = []string{"node_modules", "vendor", "third_party", "testdata"}

// Find returns every service of a repository: each folder that holds a
// manifest, in order. One manifest that can't be followed fails them all,
// with the file named: half a repository must not be released by accident.
func Find(repo fs.FS) ([]Located, error) {
	var found []Located
	seen := map[string]string{}
	err := fs.WalkDir(repo, ".", func(file string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			hidden := file != "." && strings.HasPrefix(entry.Name(), ".")
			if hidden || slices.Contains(notCode, entry.Name()) || strings.Count(file, "/") >= maxDepth {
				return fs.SkipDir
			}
			return nil
		}
		if entry.Name() != File {
			return nil
		}
		located, err := read(repo, file)
		if err != nil {
			return fmt.Errorf("%s: %w", file, err)
		}
		if other, taken := seen[located.Service]; taken {
			return fmt.Errorf("%s: the service %s is already described in %s", file, located.Service, other)
		}
		seen[located.Service] = file
		found = append(found, located)
		return nil
	})
	return found, err
}

// read parses the manifest at file and checks that what it points at is in
// the repository.
func read(repo fs.FS, file string) (Located, error) {
	opened, err := repo.Open(file)
	if err != nil {
		return Located{}, err
	}
	defer opened.Close()
	// A link to a device or a pipe reports no size and has no end.
	if info, err := opened.Stat(); err != nil {
		return Located{}, err
	} else if !info.Mode().IsRegular() {
		return Located{}, errors.New("it isn't a file")
	}
	raw, err := io.ReadAll(io.LimitReader(opened, maxSize+1))
	if err != nil {
		return Located{}, err
	}
	if len(raw) > maxSize {
		return Located{}, fmt.Errorf("it is larger than %d KB", maxSize>>10)
	}
	m, err := Parse(raw)
	if err != nil {
		return Located{}, err
	}
	located := Located{Manifest: m, Dir: path.Dir(file)}
	if m.Image != "" {
		return located, nil // there is nothing of it in the repository to point at
	}
	if err := inside(repo, "build.dockerfile", located.Dockerfile(), false); err != nil {
		return Located{}, err
	}
	if err := inside(repo, "build.context", located.Context(), true); err != nil {
		return Located{}, err
	}
	for job, j := range m.Jobs {
		if j.Dockerfile == "" {
			continue // it runs the service's own image
		}
		if err := inside(repo, "jobs."+job+".dockerfile", located.JobDockerfile(job), false); err != nil {
			return Located{}, err
		}
	}
	return located, nil
}

// inside checks that a path a manifest names is in the repository and is
// the kind of thing it should be.
func inside(repo fs.FS, key, target string, folder bool) error {
	if !fs.ValidPath(target) {
		return fmt.Errorf("%s: %s is outside the repository", key, target)
	}
	info, err := fs.Stat(repo, target)
	if err != nil || info.IsDir() != folder {
		return fmt.Errorf("%s: the repository has no %s", key, target)
	}
	return nil
}

// TouchedBy reports whether a change to the files named changed the
// service: one of them is in its folder or in the folder its build reads.
// A nil changed means what changed can't be told, and that touches every
// service.
func (l Located) TouchedBy(changed []string) bool {
	return changed == nil || slices.ContainsFunc(changed, func(file string) bool {
		if under(file, l.Dir) || under(file, l.Context()) {
			return true
		}
		// A Dockerfile may be kept anywhere in the repository; a change to
		// it is a change to what is built.
		if l.Build.Dockerfile != "" && file == l.Dockerfile() {
			return true
		}
		for name, job := range l.Jobs {
			if job.Dockerfile != "" && file == l.JobDockerfile(name) {
				return true
			}
		}
		return false
	})
}

// under reports whether file is in dir or below it.
func under(file, dir string) bool {
	return dir == "." || file == dir || strings.HasPrefix(file, dir+"/")
}
