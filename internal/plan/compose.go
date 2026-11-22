package plan

import (
	"cmp"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/Jenish-1235/ras/internal/manifest"
)

// composeName is what a Compose file is called: compose.yaml or
// docker-compose.yml, with a word in the middle or not (compose.prod.yaml).
// An override is merged into the file beside it by Compose, and is not a
// file of its own.
var composeFile = regexp.MustCompile(`^(docker-)?compose(\.([A-Za-z0-9_-]+))?\.ya?ml$`)

// findCompose returns the Compose file that says best how the repository
// runs, and every other one it has. It looks through the whole
// repository, past what isn't its own code, and keeps only files with
// services. It prefers, in order: one named or kept for production, one
// with a plain name, one for a developer's machine, and last one for
// tests, CI or an example; the nearer the root, the better.
func findCompose(repo fs.FS) (string, []string) {
	var found []string
	_ = fs.WalkDir(repo, ".", func(name string, entry fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return nil // what can't be read counts as absent
		case entry.IsDir():
			if base := entry.Name(); name != "." && (strings.HasPrefix(base, ".") || slices.Contains(notCode, base) || strings.Count(name, "/") >= maxDepth+3) {
				return fs.SkipDir
			}
		case composeFile.MatchString(entry.Name()) && !strings.Contains(entry.Name(), "override"):
			var file compose
			if yaml.Unmarshal([]byte(read(repo, name)), &file) == nil && len(file.Services) > 0 {
				found = append(found, name)
			}
		}
		return nil
	})
	if len(found) == 0 {
		return "", nil
	}
	slices.SortStableFunc(found, func(a, b string) int {
		return cmp.Or(cmp.Compare(rank(a), rank(b)), cmp.Compare(strings.Count(a, "/"), strings.Count(b, "/")), cmp.Compare(a, b))
	})
	return found[0], found[1:]
}

// rank orders Compose files by how surely they say how the service runs:
// 0 for production, 1 for a plain one, 2 for one that runs it on a
// developer's machine, 3 for tests, CI or an example.
func rank(file string) int {
	words := strings.Split(strings.ToLower(file), "/")
	middle := composeFile.FindStringSubmatch(words[len(words)-1])[3]
	return standing(append(words[:len(words)-1], middle), middle)
}

// standing ranks a file by the words of its path and the word in the
// middle of its name, as rank does.
func standing(words []string, middle string) int {
	named := func(of ...string) bool {
		return slices.ContainsFunc(words, func(w string) bool { return slices.Contains(of, w) })
	}
	switch {
	case named("prod", "production"):
		return 0
	case named("test", "tests", "ci", "e2e", "example", "examples"):
		return 3
	case middle == "" && !named("dev", "development", "local"):
		return 1
	}
	return 2
}

// apart is the folder that holds the manifests of the services with no
// folder of their own: one that is only an image, or one built from a
// folder that other services are built from too.
const apart = "ras"

// compose is the part of a Compose file RAS reads: what each service is
// made from and how it is run. Everything else in the file is ignored.
type compose struct {
	Services map[string]composeService `yaml:"services"`
}

type composeService struct {
	Build       *composeBuild  `yaml:"build"`
	Image       string         `yaml:"image"`
	Command     words          `yaml:"command"`
	Entrypoint  words          `yaml:"entrypoint"`
	Ports       []composePort  `yaml:"ports"`
	Expose      []string       `yaml:"expose"`
	Environment pairs          `yaml:"environment"`
	EnvFile     yaml.Node      `yaml:"env_file"`
	DependsOn   depends        `yaml:"depends_on"`
	Restart     string         `yaml:"restart"`
	Volumes     []composeMount `yaml:"volumes"`
	Healthcheck struct {
		Test words `yaml:"test"`
	} `yaml:"healthcheck"`
	Profiles []string `yaml:"profiles"`
}

// composeBuild is written as the folder to build, or as a map that also
// names the Dockerfile, from that folder.
type composeBuild struct {
	Context    string `yaml:"context"`
	Dockerfile string `yaml:"dockerfile"`
	Target     string `yaml:"target"`
}

func (b *composeBuild) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.ScalarNode {
		b.Context = node.Value
		return nil
	}
	type fields composeBuild
	return node.Decode((*fields)(b))
}

// file is the build's Dockerfile, from the repository's root.
func (b composeBuild) file() string { return path.Join(b.Context, b.Dockerfile) }

// home is the folder a built service's manifest goes in: the folder it is
// built from, or the one its Dockerfile is in when other services are
// built from that folder too. A service that shares both has no folder of
// its own. shares counts the services built from each folder and file.
func (b composeBuild) home(shares map[string]int) (dir string, own bool) {
	switch beside := path.Dir(b.file()); {
	case shares[b.Context] == 1:
		return b.Context, true
	case shares[b.file()] == 1 && beside != b.Context && shares[dockerfilesIn+beside] == 1:
		return beside, true
	}
	return "", false
}

// dockerfilesIn is how shares counts the services whose Dockerfile is in
// a folder: two whose Dockerfiles sit side by side can't both keep their
// manifest there.
const dockerfilesIn = "dockerfiles in "

// words is a command, written as a list or as one line for a shell.
type words struct {
	list []string
	line string
}

func (w *words) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.ScalarNode {
		w.line = node.Value
		return nil
	}
	return node.Decode(&w.list)
}

func (w words) String() string { return strings.TrimSpace(w.line + " " + strings.Join(w.list, " ")) }

// composePort is a port a service publishes, as written: "8080:80", or a
// map with the container's port as its target.
type composePort string

func (p *composePort) UnmarshalYAML(node *yaml.Node) error {
	var long struct {
		Target    string `yaml:"target"`
		Published string `yaml:"published"`
	}
	if node.Kind == yaml.MappingNode {
		err := node.Decode(&long)
		*p = composePort(long.Target)
		if long.Published != "" {
			*p = composePort(long.Published + ":" + long.Target)
		}
		return err
	}
	*p = composePort(node.Value)
	return nil
}

// pairs is a service's environment, written as a map or as a list of
// NAME=value. A name with no value is taken from where Compose runs.
type pairs map[string]string

func (p *pairs) UnmarshalYAML(node *yaml.Node) error {
	*p = pairs{}
	if node.Kind == yaml.SequenceNode {
		var list []string
		err := node.Decode(&list)
		for _, entry := range list {
			name, value, given := strings.Cut(entry, "=")
			if !given {
				value = "${" + name + "}"
			}
			(*p)[name] = value
		}
		return err
	}
	var given map[string]*string
	err := node.Decode(&given)
	for name, value := range given {
		if value == nil {
			value = new("${" + name + "}")
		}
		(*p)[name] = *value
	}
	return err
}

// depends is what a service depends on, written as a list or as a map,
// and which of those it waits to have run to their end.
type depends struct {
	names     []string
	completed []string // condition: service_completed_successfully
}

func (d *depends) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.SequenceNode {
		return node.Decode(&d.names)
	}
	var how map[string]struct {
		Condition string `yaml:"condition"`
	}
	err := node.Decode(&how)
	d.names = slices.Sorted(maps.Keys(how))
	for _, name := range d.names {
		if how[name].Condition == "service_completed_successfully" {
			d.completed = append(d.completed, name)
		}
	}
	return err
}

// composeMount is something mounted into a service's container: a volume
// Compose keeps, a folder of the machine it runs on, or scratch space.
type composeMount struct {
	source, target, kind string
	readOnly             bool // mounted read-only: files it reads, never data it keeps
}

func (m *composeMount) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.MappingNode {
		var long struct {
			Type     string `yaml:"type"`
			Source   string `yaml:"source"`
			Target   string `yaml:"target"`
			ReadOnly bool   `yaml:"read_only"`
		}
		err := node.Decode(&long)
		m.source, m.target, m.kind, m.readOnly = long.Source, long.Target, long.Type, long.ReadOnly
		return err
	}
	if parts := strings.Split(node.Value, ":"); len(parts) > 1 {
		m.source, m.target = parts[0], parts[1]
		m.readOnly = len(parts) > 2 && slices.Contains(strings.Split(parts[2], ","), "ro")
	} else {
		m.target = parts[0] // a volume with no name
	}
	return nil
}

// kept reports whether the mount is a volume Compose keeps, not a folder
// of the machine: such a volume is the service's data.
func (m composeMount) kept() bool { return !strings.ContainsAny(m.source, "./~$") }

// scratch reports whether the mount is space that ends with its container:
// in memory, or a volume with no name.
func (m composeMount) scratch() bool { return m.kind == "tmpfs" || m.source == "" }

var (
	// variable is a value Compose fills in from where it runs: ${NAME},
	// ${NAME:-default}, ${NAME-default}, ${NAME:?message}.
	// A default may hold another variable, so the innermost is matched first.
	variable = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)(?:(:?[-?])([^${}]*))?\}`)
	// composeName is what Compose lets a service be called. It refuses a
	// file with any other, so RAS drafts nothing from one: a name such as
	// "../x" would otherwise put a draft outside the repository.
	composeName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)
	// named finds every variable a value names, those inside another's
	// default as well.
	named = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)`)
	// reference is what is between ${ and its }: a name, and what to do
	// when it isn't set.
	reference = regexp.MustCompile(`(?s)^([A-Za-z_][A-Za-z0-9_]*)(?:(:?[-?])(.*))?$`)
	// lone is how a value that is nothing but one variable starts.
	lone = regexp.MustCompile(`^\$\{([A-Za-z_][A-Za-z0-9_]*)`)
	// looksSecret is how a setting that holds a secret is usually named.
	looksSecret = regexp.MustCompile(`(?i)SECRET|PASSWORD|PASSWD|TOKEN|PRIVATE|CREDENTIAL|API_?KEY|_KEY$`)
	// probed is the address a health check asks inside the container.
	probed = regexp.MustCompile(`https?://(?:localhost|127\.0\.0\.1|0\.0\.0\.0)(?::([0-9]+))?(/[A-Za-z0-9._~/-]*)?`)
	// shell marks a command line that only a shell can run.
	shell = regexp.MustCompile("[\"'`$|&;<>(){}*?\\\\]")
	// unnamed is what a name may not hold.
	unnamed = regexp.MustCompile(`[^a-z0-9]+`)
)

// wellKnown is the port the images most systems keep their data in listen
// on. RAS can't read an image, and nobody should have to look these up.
var wellKnown = map[string]int{
	"postgres": 5432, "mysql": 3306, "mariadb": 3306, "mongo": 27017,
	"redis": 6379, "valkey": 6379, "memcached": 11211,
	"rabbitmq": 5672, "nats": 4222, "elasticsearch": 9200, "opensearch": 9200,
}

// filled returns value with what Compose would fill in, from the .env file
// beside the Compose file and the defaults the value gives, and the names
// it has no value for. What is filled in may itself hold a variable, so it
// is filled until nothing changes, a few times at most.
func filled(value string, env map[string]string) (string, []string) {
	return fill(value, env, 8)
}

// fill is filled, reading each ${...} as Compose does: a default is read
// only when it is needed, so a variable inside one that isn't is never
// missing, and with ":-" a variable set to nothing counts as unset. What
// a value gives may hold variables of its own, read up to depth deep.
func fill(value string, env map[string]string, depth int) (string, []string) {
	var out strings.Builder
	var missing []string
	for {
		start := strings.Index(value, "${")
		end := closing(value, start)
		if start < 0 || end < 0 || depth == 0 {
			out.WriteString(value)
			return out.String(), missing
		}
		out.WriteString(value[:start])
		if m := reference.FindStringSubmatch(value[start+2 : end]); m == nil {
			out.WriteString(value[start : end+1])
		} else {
			given, known := env[m[1]]
			var more []string
			switch op := m[2]; {
			case known && (given != "" || !strings.HasPrefix(op, ":")):
				given, more = fill(given, env, depth-1)
			case strings.HasSuffix(op, "-"):
				given, more = fill(m[3], env, depth-1)
			default:
				given, more = "", []string{m[1]}
			}
			out.WriteString(given)
			missing = append(missing, more...)
		}
		value = value[end+1:]
	}
}

// closing returns where the ${ at start ends, counting those inside it, or
// -1 when it doesn't.
func closing(value string, start int) int {
	if start < 0 {
		return -1
	}
	depth := 0
	for i := start; i < len(value); i++ {
		switch {
		case strings.HasPrefix(value[i:], "${"):
			depth++
			i++
		case value[i] == '}':
			if depth--; depth == 0 {
				return i
			}
		}
	}
	return -1
}

// alone returns the name of the variable a value is nothing but, such as
// "${NAME}" or "${NAME:-default}", or "" when the value is more than that.
func alone(value string) string {
	m := lone.FindStringSubmatch(value)
	if m == nil {
		return ""
	}
	depth := 0
	for i, r := range value {
		switch r {
		case '{':
			depth++
		case '}':
			if depth--; depth == 0 && i != len(value)-1 {
				return ""
			}
		}
	}
	return m[1]
}

// dotenv reads the NAME=value lines of the .env file at the root, which
// Compose reads beside its file.
func dotenv(repo fs.FS, dir string) map[string]string {
	env := map[string]string{}
	for _, line := range strings.Split(read(repo, path.Join(dir, ".env")), "\n") {
		name, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if ok && !strings.HasPrefix(name, "#") {
			env[strings.TrimSpace(name)] = strings.Trim(strings.TrimSpace(value), `"'`)
		}
	}
	return env
}

// composed is a repository's Compose file as RAS read it.
type composed struct {
	file     string
	env      map[string]string         // what the .env file beside it says
	called   map[string]string         // what RAS calls each service the file names
	jobs     map[string][]string       // the services that are jobs of another, by that other
	services map[string]composeService // every service of the file, by its name there
	shares   map[string]int            // how many services are built from each folder and each Dockerfile
	said     []string                  // every value of every service's environment: where one service names another's address
}

// composeDrafts drafts a manifest for every service of the Compose file at
// the repository's root, or returns nil when there is none to read. The
// file already says what the services are, what each is built from or
// which image it is, how it is started, what it needs and what it keeps.
// A service that runs only under a profile is a tool and is left out.
func composeDrafts(repo fs.FS, name string) []Draft {
	chosen, others := findCompose(repo)
	// Compose reads .env, and every path in its file, from the file's folder.
	dir := path.Dir(chosen)
	c := composed{file: chosen, env: dotenv(repo, dir), called: map[string]string{}, shares: map[string]int{}}
	var file compose
	if c.file == "" || yaml.Unmarshal([]byte(read(repo, c.file)), &file) != nil {
		return nil // one that can't be read counts as absent
	}
	for _, s := range file.Services {
		for _, value := range s.Environment {
			value, _ = filled(value, c.env)
			c.said = append(c.said, value)
		}
		if b := s.Build; b != nil && len(s.Profiles) == 0 {
			b.Context, _ = filled(b.Context, c.env)
			b.Dockerfile, _ = filled(b.Dockerfile, c.env)
			b.Context, b.Dockerfile = path.Join(dir, b.Context), path.Clean(b.Dockerfile)
			if b.Dockerfile == "." {
				b.Dockerfile = "Dockerfile"
			}
			c.shares[b.Context]++
			c.shares[b.file()]++
			c.shares[dockerfilesIn+path.Dir(b.file())]++
		}
	}
	// A service built like another that runs once and ends, as a migration
	// does, is a job of that other, not a service of its own.
	c.jobs, c.services = map[string][]string{}, file.Services
	isJob := map[string]bool{}
	for local, s := range file.Services {
		if owner := runsOnceFor(file, local); owner != "" && len(s.Profiles) == 0 && composeName.MatchString(local) {
			c.jobs[owner] = append(c.jobs[owner], local)
			isJob[local] = true
			b := s.Build
			c.shares[b.Context]--
			c.shares[b.file()]--
			c.shares[dockerfilesIn+path.Dir(b.file())]--
		}
	}
	for local, s := range file.Services {
		switch {
		case isJob[local], len(s.Profiles) > 0, !composeName.MatchString(local):
		case s.Build != nil && s.Build.Context == "." && c.shares["."] == 1:
			c.called[local] = name // the one built from the root is what the repository is
		default:
			c.called[local] = serviceName(name, local)
		}
	}
	var drafts []Draft
	for _, local := range slices.Sorted(maps.Keys(c.called)) {
		d := c.draft(repo, local, file.Services[local])
		if len(others) > 0 {
			d.ask(fmt.Sprintf("compose: RAS read %s. %s %s Compose too: say if one of them says better how this runs where it is released.", c.file, strings.Join(others, ", "), map[bool]string{true: "is", false: "are"}[len(others) == 1]))
		}
		drafts = append(drafts, d)
	}
	return askSecrets(oneWayIn(drafts))
}

// askSecrets asks once how each secret is kept, naming every service that
// has the same setting, and an answer changes it in all of them, so the
// services that share a secret still agree. Two settings of one name but
// different values are asked apart.
func askSecrets(drafts []Draft) []Draft {
	type shared struct {
		key     string
		setting manifest.Setting
	}
	var order []shared
	services, said := map[shared][]string{}, map[shared]string{}
	for _, d := range drafts {
		for _, u := range d.secrets {
			s := shared{u.key, d.Manifest.Settings[u.key]}
			if _, seen := said[s]; !seen {
				order = append(order, s)
				said[s] = u.said
			}
			services[s] = append(services[s], d.Manifest.Service)
		}
	}
	for _, s := range order {
		to := func(setting manifest.Setting) func([]Draft) {
			return func(drafts []Draft) {
				for i := range drafts {
					if was, ok := drafts[i].Manifest.Settings[s.key]; ok && was == s.setting && slices.Contains(services[s], drafts[i].Manifest.Service) {
						drafts[i].Manifest.Settings[s.key] = setting
					}
				}
			}
		}
		q := Question{Text: fmt.Sprintf("settings.%s (%s): its name says it is a secret, and %s. Say how it is kept.", s.key, strings.Join(services[s], ", "), said[s]), Choices: []Choice{
			{Answer: "each machine makes its own, and the service runs on one machine per stage", apply: to(manifest.Setting{Secret: secretName(s.key), Generate: true})},
			{Answer: "a person puts the same value on every machine", apply: to(manifest.Setting{Secret: secretName(s.key)})},
		}}
		if s.setting.Value != "" {
			q.Choices = append(q.Choices, Choice{Answer: "keep the value written in the repository", apply: func([]Draft) {}})
		}
		for i := range drafts {
			if slices.Contains(services[s], drafts[i].Manifest.Service) {
				drafts[i].Asks = append(drafts[i].Asks, q)
			}
		}
	}
	return drafts
}

// runsOnceFor returns the service a built Compose service is a job of, or
// "": the built service that waits for it to have run to its end, whatever
// it is built from; or, for one that is never restarted, the one other
// service built from the same Dockerfile and folder. A migration is either.
func runsOnceFor(file compose, local string) string {
	s := file.Services[local]
	if s.Build == nil {
		return ""
	}
	var waiting, same []string
	for other, o := range file.Services {
		switch {
		case other == local || o.Build == nil:
		case slices.Contains(o.DependsOn.completed, local):
			waiting = append(waiting, other)
		case o.Build.file() == s.Build.file() && o.Build.Context == s.Build.Context:
			same = append(same, other)
		}
	}
	slices.Sort(waiting)
	switch {
	case len(waiting) > 0:
		return waiting[0]
	case s.Restart == "no" && len(same) == 1:
		return same[0]
	}
	return ""
}

// command is what a Compose service is started with, as a manifest writes
// it, or nil for the image's own; and what to ask when it can't be read.
func (c composed) command(w words) ([]string, string) {
	switch line := w.line; {
	case len(w.list) > 0:
		// No shell fills a list in, so RAS does, from what the file says.
		// What only .env, or nothing, could give is asked for.
		var out []string
		for _, word := range w.list {
			given, missing := fill(word, nil, 8)
			for _, m := range named.FindAllStringSubmatch(word, -1) {
				if _, set := c.env[m[1]]; set {
					missing = append(missing, m[1])
				}
			}
			if len(missing) > 0 {
				return nil, fmt.Sprintf("%s starts it with %s, which takes %s from where Compose runs. Write the word out.", c.file, word, strings.Join(slices.Compact(slices.Sorted(slices.Values(missing))), ", "))
			}
			out = append(out, given)
		}
		return out, ""
	case line != "" && !shell.MatchString(line):
		return strings.Fields(line), ""
	case line != "":
		return nil, fmt.Sprintf("%s starts it with a line only a shell can run (%s). Write it as a list of words.", c.file, line)
	}
	return nil, ""
}

// serviceName is what RAS calls a service of a repository's Compose file.
// A name such as db means something only inside its repository, and RAS's
// names are shared by every repository, so it is put after the
// repository's own.
func serviceName(repository, local string) string {
	local = strings.Trim(unnamed.ReplaceAllString(strings.ToLower(local), "-"), "-")
	if local == repository || strings.HasPrefix(local, repository+"-") {
		return local
	}
	return repository + "-" + local
}

// draft drafts the manifest of one service of the Compose file.
func (c composed) draft(repo fs.FS, local string, s composeService) Draft {
	d := Draft{Dir: path.Join(apart, local), Manifest: manifest.Manifest{Service: c.called[local]}}
	because := func(format string, args ...any) { d.Guessed = append(d.Guessed, fmt.Sprintf(format, args...)) }
	ask := func(format string, args ...any) { d.ask(fmt.Sprintf(format, args...)) }
	if len(d.Manifest.Service) > 31 {
		ask("service: %s is longer than the 31 characters a name may be. Give it a shorter one.", d.Manifest.Service)
	}
	switch {
	case d.Manifest.Service == local:
	case partName.MatchString(local):
		d.Manifest.Alias = local
		because("alias: %s calls it %s, and the repository's other services reach it by that name", c.file, local)
	default:
		ask("alias: %s calls it %s, which RAS can't use as a name. Say what the other services reach it by, in lower-case letters, digits and dashes, and change where they name it.", c.file, local)
	}

	dockerfile := ""
	switch b := s.Build; {
	case b == nil:
		image, missing := filled(s.Image, c.env)
		if d.Manifest.Image = image; image == "" || len(missing) > 0 {
			ask("image: %s doesn't say which image it is in a way RAS can read (%s). Write the image out.", c.file, s.Image)
		}
		because("image: %s runs it from an image someone else made", c.file)
	case !fs.ValidPath(b.file()) || !has(repo, b.file()):
		ask("build: %s builds it from %s, which this repository doesn't hold. RAS builds what the repository holds: say where its Dockerfile is, or name its image.", c.file, b.file())
	default:
		dockerfile = read(repo, b.file())
		because("build: %s builds it from %s", c.file, b.file())
		if dir, own := b.home(c.shares); own {
			d.Dir = dir
			if code, err := fs.Sub(repo, dir); err == nil {
				d.check(checked(code))
			}
		} else {
			because("checks: none, because %s builds other services from %s too; write the checks of that code on one of them", c.file, b.file())
		}
		d.Manifest.Build.Dockerfile = toward(d.Dir, b.file())
		if context := toward(d.Dir, b.Context); context != "." {
			d.Manifest.Build.Context = context
		}
		if b.Target != "" {
			because("build: %s builds the stage %q of the Dockerfile; RAS builds its last stage", c.file, b.Target)
		}
	}

	port, why := c.port(local, s, dockerfile, d.Manifest.Image)
	switch d.Manifest.Listens.Port = port; {
	case port != 0:
		because("listens.port: %s", why)
		store := wellKnown[imageKind(d.Manifest.Image)] != 0
		switch on := c.outside(s); {
		case on == "80":
			d.Manifest.Listens.Public = true
			because("listens.public: %s publishes it on port 80 of the machine, so it is each stage's way in from outside", c.file)
		case on != "" && !store:
			d.offered = on // whether it is the way in is asked once every service is drafted
		}
		if at := probed.FindStringSubmatch(s.Healthcheck.Test.String()); at != nil && (at[1] == "" || at[1] == strconv.Itoa(port)) {
			d.Manifest.Listens.Health = max(at[2], "/")
			because("listens.health: its health check in %s asks %s", c.file, d.Manifest.Listens.Health)
		} else {
			said := fmt.Sprintf("nothing in %s says which page answers when it works, so", c.file)
			if at != nil {
				said = fmt.Sprintf("its health check in %s asks port %s, not the one it listens on, so", c.file, at[1])
			}
			if s.Build != nil || d.offered != "" || d.Manifest.Listens.Public {
				d.Asks = append(d.Asks, healthQuestion(d.Manifest.Service, said), expectQuestion(d.Manifest.Service))
			}
		}
	case s.Build == nil:
		ask("listens.port: nothing in %s says which port it answers on, and RAS can't read its image. Say the port the other services call it on, or leave listens out if nothing calls it.", c.file)
	default:
		because("listens: neither %s nor its Dockerfile names a port, so RAS takes it for a service nothing calls, such as a worker", c.file)
	}

	command, question := c.command(s.Command)
	if question != "" {
		ask("command: %s", question)
	}
	if d.Manifest.Command = command; command != nil {
		because("command: %s starts it this way; take it out if that is only for a developer's machine", c.file)
	}
	for _, once := range slices.Sorted(slices.Values(c.jobs[local])) {
		run := c.file
		job := strings.Trim(unnamed.ReplaceAllString(strings.ToLower(once), "-"), "-")
		built := c.services[once].Build
		if d.Manifest.Jobs == nil {
			d.Manifest.Jobs = map[string]manifest.Job{}
		}
		if mine := s.Build; mine != nil && built.file() != mine.file() {
			// A program of its own: its Dockerfile, built where the service is.
			if built.Context != mine.Context {
				ask("jobs.%s: %s builds it from %s and the service from %s; a job is built from the service's folder. Build both from one.", job, run, built.Context, mine.Context)
			}
			d.Manifest.Jobs[job] = manifest.Job{Dockerfile: toward(d.Dir, built.file()), When: manifest.Before}
			because("jobs.%s: %s runs it once, to its end, before the service starts, so it runs before each stage's traffic moves, with the service's settings", job, run)
		} else {
			words, question := c.command(c.services[once].Command)
			switch {
			case question != "":
				ask("jobs.%s.command: %s", job, question)
				continue
			case words == nil:
				ask("jobs.%s: %s runs it once with the same build and no command of its own, so RAS can't tell how it differs from the service. Say its command.", job, run)
				continue
			}
			d.Manifest.Jobs[job] = manifest.Job{Command: words, When: manifest.Before}
			because("jobs.%s: %s runs the same build once, to its end, before the service starts, so it runs before each stage's traffic moves, with the service's own image and settings", job, run)
		}
		for key := range c.services[once].Environment {
			if _, shared := s.Environment[key]; !shared {
				ask("jobs.%s: %s gives it %s, which the service doesn't have. A job runs with its service's settings: give the service that setting, or say why the job needs its own.", job, run, key)
			}
		}
	}
	if started := s.Entrypoint.String(); started != "" {
		because("%s starts it with its own entrypoint (%s); RAS starts the image's", c.file, started)
	}

	for _, key := range slices.Sorted(maps.Keys(s.Environment)) {
		setting, why, question := c.setting(s.Environment[key])
		switch {
		case question != "":
			ask("settings.%s: %s", key, question)
			continue
		case why != "" && setting.Generate && setting.As == "":
			// Each machine making its own keeps the service on one machine
			// per stage, which is a person's call, not a guess.
			d.secrets = append(d.secrets, unsure{key, fmt.Sprintf("the value %s falls back to is for a developer's machine, so RAS drafted it as one each machine makes for itself, which keeps the service on one machine per stage", c.file)})
		case why != "":
			because("settings.%s: %s", key, why)
		case looksSecret.MatchString(key):
			d.secrets = append(d.secrets, unsure{key, fmt.Sprintf("%s writes its value out, so RAS kept it and the services that share it still agree; make it a secret before this is released anywhere real", c.file)})
		}
		if d.Manifest.Settings == nil {
			d.Manifest.Settings = map[string]manifest.Setting{}
		}
		d.Manifest.Settings[key] = setting
	}
	if s.EnvFile.Kind != 0 {
		ask("settings: %s gives it more settings from a file that isn't read here (env_file). Write them here, the secret ones as secrets.", c.file)
	}

	// What its jobs depend on, it depends on: they run before it, on its stage.
	needed := s.DependsOn.names
	for _, once := range c.jobs[local] {
		needed = append(needed, c.services[once].DependsOn.names...)
	}
	for _, name := range needed {
		if other, released := c.called[name]; released && !slices.Contains(d.Manifest.Needs, other) {
			d.Manifest.Needs = append(d.Manifest.Needs, other)
		}
	}
	slices.Sort(d.Manifest.Needs)

	for _, mount := range s.Volumes {
		switch {
		case mount.scratch():
			because("%s gives it %s as scratch space that ends with its container; a release's container has its own", c.file, mount.target)
		case s.Build != nil && path.Join(path.Dir(c.file), mount.source) == s.Build.Context:
			because("%s mounts its code from %s for a developer's machine; its image already holds it", c.file, mount.source)
		case mount.readOnly:
			ask("%s mounts %s read-only into %s: files the service reads, not data it keeps. A release can't rely on that: build them into the image.", c.file, mount.source, mount.target)
		case !mount.kept() && d.Manifest.Data == "" && !held(repo, path.Join(path.Dir(c.file), mount.source)):
			target := path.Clean(mount.target)
			d.Asks = append(d.Asks, Question{Text: fmt.Sprintf("data: %s mounts %s from the machine into %s, and the repository doesn't hold %s, so the service likely writes there. If it is data it keeps, say data: %s, or every release starts it empty.", c.file, mount.source, mount.target, mount.source, target), Choices: []Choice{
				{Answer: "data it keeps", apply: on(d.Manifest.Service, func(d *Draft) { d.Manifest.Data = cmp.Or(d.Manifest.Data, target) })},
				{Answer: "not data it keeps", apply: func([]Draft) {}},
			}})
		case !mount.kept():
			ask("%s mounts %s from where Compose runs into its container. A release can't rely on that: build what it needs into the image.", c.file, mount.source)
		case d.Manifest.Data == "":
			d.Manifest.Data = path.Clean(mount.target)
			because("data: %s keeps %s in a volume, so it must outlive every release", c.file, mount.target)
		default:
			ask("data: %s keeps %s as well as %s. A service keeps one folder: say which, or keep both under one.", c.file, mount.target, d.Manifest.Data)
		}
	}
	return d
}

// toward returns the path to target as written from dir. Both are from
// the repository's root.
func toward(dir, target string) string {
	switch {
	case dir == target:
		return "."
	case dir == ".":
		return target
	case strings.HasPrefix(target, dir+"/"):
		return strings.TrimPrefix(target, dir+"/")
	}
	return path.Join(strings.Repeat("../", strings.Count(dir, "/")+1), target)
}

// port is the port a service answers on inside its container and how RAS
// knows, or 0 when nothing says. The Compose file comes first: the port it
// publishes, the one it exposes to the services beside it, then the one
// those services call it on. Then its Dockerfile, and last what its image
// is known to listen on.
func (c composed) port(local string, s composeService, dockerfile, image string) (int, string) {
	for _, published := range s.Ports {
		written, _ := filled(string(published), c.env)
		inside := strings.SplitN(written[strings.LastIndex(written, ":")+1:], "/", 2)[0]
		if port, err := strconv.Atoi(inside); err == nil && port > 0 {
			return port, fmt.Sprintf("%s publishes its port %d", c.file, port)
		}
	}
	for _, exposed := range s.Expose {
		written, _ := filled(exposed, c.env)
		if port, err := strconv.Atoi(written); err == nil && port > 0 {
			return port, fmt.Sprintf("%s exposes its port %d", c.file, port)
		}
	}
	address := regexp.MustCompile(`(?:^|[^A-Za-z0-9_.-])` + regexp.QuoteMeta(local) + `:([0-9]{1,5})\b`)
	for _, value := range c.said {
		if at := address.FindStringSubmatch(value); at != nil {
			port, _ := strconv.Atoi(at[1])
			return port, fmt.Sprintf("the other services in %s call it at %s:%d", c.file, local, port)
		}
	}
	if port := exposed(dockerfile); port != 0 {
		return port, fmt.Sprintf("its Dockerfile exposes %d", port)
	}
	kind := imageKind(image)
	if port := wellKnown[kind]; port != 0 {
		return port, fmt.Sprintf("the %s image listens on %d", kind, port)
	}
	return 0, ""
}

// held reports whether the repository holds a file or a folder at name.
func held(repo fs.FS, name string) bool {
	_, err := fs.Stat(repo, name)
	return err == nil
}

// imageKind is an image's name without its registry, tag or digest:
// "postgres" for docker.io/library/postgres:16.
func imageKind(image string) string {
	return path.Base(strings.SplitN(strings.SplitN(image, "@", 2)[0], ":", 2)[0])
}

// outside returns the machine's port the service is published on to
// anyone: "80" when it is one of them, or "" when there is none. A port
// published only on the machine's own address is for the developer, not
// the world. Port 443 doesn't count: what answers there speaks TLS, and
// the way in RAS opens is plain HTTP on port 80.
func (c composed) outside(s composeService) string {
	on := ""
	for _, published := range s.Ports {
		written, _ := filled(string(published), c.env)
		parts := strings.Split(strings.SplitN(written, "/", 2)[0], ":")
		if len(parts) < 2 || len(parts) == 3 && (parts[0] == "127.0.0.1" || parts[0] == "localhost") {
			continue
		}
		switch port := parts[len(parts)-2]; port {
		case "80":
			return "80"
		case "443":
		default:
			on = cmp.Or(on, port)
		}
	}
	return on
}

// setting turns one value of a service's environment into a setting. It
// says why when the setting became a secret, and asks when a person has
// to give the value. A value the .env file gives is never written into the
// draft: the file is usually kept out of the repository because it holds a
// developer's own passwords, and the draft is committed.
func (c composed) setting(value string) (setting manifest.Setting, why, question string) {
	resolved, missing := filled(value, c.env)
	name := alone(value)
	var local []string
	for _, m := range named.FindAllStringSubmatch(value, -1) {
		if _, set := c.env[m[1]]; set && !slices.Contains(local, m[1]) {
			local = append(local, m[1])
		}
	}
	// A secret may be only a part of the value, as a password is of a
	// database's address. The machine that keeps it writes it in.
	if inside := variable.FindAllStringSubmatch(value, -1); name == "" && len(inside) == 1 && looksSecret.MatchString(inside[0][1]) {
		if as := strings.Replace(value, inside[0][0], "{secret}", 1); !strings.Contains(as, "${") {
			return manifest.Setting{Secret: secretName(inside[0][1]), Generate: len(missing) == 0, As: as}, "the secret " + inside[0][1] + " is a part of its value, so the machine that keeps it writes it in", ""
		}
	}
	// A value that is nothing but one variable is taken from where Compose
	// runs. One named like a secret is a secret there too.
	switch {
	case looksSecret.MatchString(name) && len(missing) > 0:
		return manifest.Setting{Secret: secretName(name)}, "Compose takes it from where it runs and its name says it is a secret, so a person puts it on the machine", ""
	case looksSecret.MatchString(name):
		return manifest.Setting{Secret: secretName(name), Generate: true}, "its name says it is a secret, and the value Compose falls back to is for a developer's machine, so each machine makes its own", ""
	case len(local) > 0:
		return manifest.Setting{}, "", fmt.Sprintf("%s takes %s from the .env file, which RAS doesn't copy into a file that is committed. Give the value here, or name it as a secret.", c.file, strings.Join(local, ", "))
	case len(missing) > 0:
		return manifest.Setting{}, "", fmt.Sprintf("%s takes %s from where Compose runs and gives no value. Give the value, or name it as a secret.", c.file, strings.Join(missing, ", "))
	}
	return manifest.Setting{Value: resolved}, "", ""
}

// secretName is what the secret behind a variable is called: DB_PASSWORD
// is db-password.
func secretName(variable string) string {
	return strings.Trim(unnamed.ReplaceAllString(strings.ToLower(variable), "-"), "-")
}

// beside reads the Dockerfiles and code a Compose file says nothing of,
// since a Compose file is often only what a developer runs, not what is
// released. A published image named like the repository may be what the
// repository's own Dockerfile builds: which one is released is asked, as
// releasing the image means a push changes nothing that runs. A Dockerfile
// no Compose service builds is drafted and asked whether it is a service.
// Code that no Compose service builds and no Dockerfile builds is said, in
// notes, never dropped without a word.
func beside(repo fs.FS, name string, drafts []Draft) ([]Draft, []string) {
	built := map[string]bool{}
	for _, d := range drafts {
		if d.Manifest.Build.Dockerfile != "" {
			built[path.Join(d.Dir, d.Manifest.Build.Dockerfile)] = true
		}
	}
	// own reports whether a published image is named like this repository
	// or the service that runs it.
	own := func(d Draft) bool {
		kind := imageKind(d.Manifest.Image)
		return d.Manifest.Image != "" && wellKnown[kind] == 0 && (kind == name || d.Manifest.Service == kind || strings.HasSuffix(d.Manifest.Service, "-"+kind))
	}
	var notes []string
	matched := map[string]bool{}
	for _, s := range Services(repo) {
		if s.Plan.Build == nil {
			if len(s.Plan.Languages) > 0 {
				notes = append(notes, fmt.Sprintf("%s code in %s: no Compose service builds it and RAS found no Dockerfile for it, so RAS can't build or release it. Add a Dockerfile, then run ras attach -draft.", strings.Join(s.Plan.Languages, " and "), s.Dir))
			}
			continue
		}
		dockerfile := path.Join(s.Dir, s.Plan.Build.Dockerfile)
		if built[dockerfile] {
			continue
		}
		// Only the repository's own build, at its root or kept in deploy,
		// docker, build or src, may be what its published image is; a
		// Dockerfile in another folder builds something else.
		if i := slices.IndexFunc(drafts, func(d Draft) bool { return own(d) && !matched[d.Manifest.Service] }); i >= 0 && s.Dir == "." {
			d := &drafts[i]
			matched[d.Manifest.Service] = true
			d.Guessed = without(d.Guessed, "image")
			d.Asks = append(d.Asks, Question{Text: fmt.Sprintf("build: Compose runs %s, a published image, and this repository has %s, which may build it. RAS releases what it builds: from %s every push is checked and released; from the image a push changes nothing that runs until someone publishes a new one.", d.Manifest.Image, dockerfile, dockerfile), Choices: []Choice{
				{Answer: "build it from " + dockerfile, apply: on(d.Manifest.Service, func(d *Draft) {
					d.Manifest.Image = ""
					d.Manifest.Build.Dockerfile = toward(d.Dir, dockerfile)
					if context := toward(d.Dir, s.Dir); context != "." {
						d.Manifest.Build.Context = context
					}
					// The code's checks run where its code is: a check job
					// starts in the manifest's folder, which may hold none.
					had := maps.Clone(d.Manifest.Checks)
					d.check(s.Plan)
					if code := toward(d.Dir, s.Dir); code != "." {
						for name, c := range d.Manifest.Checks {
							if _, before := had[name]; !before {
								c.Run = append([]string{"cd " + code}, c.Run...)
								d.Manifest.Checks[name] = c
							}
						}
					}
				})},
				{Answer: "release the published image", apply: func([]Draft) {}},
			}})
			continue
		}
		service := s
		service.Name = cmp.Or(serviceName(name, s.Name), name)
		if s.Name == "" {
			service.Name = name
		}
		if slices.ContainsFunc(drafts, func(d Draft) bool { return d.Manifest.Service == service.Name }) {
			continue
		}
		d := draft(service)
		d.Asks = append(d.Asks, Question{Text: fmt.Sprintf("service: no Compose service builds %s, but it has %s. Is it a service RAS releases?", s.Dir, dockerfile), Choices: []Choice{
			{Answer: "yes, release it", apply: func([]Draft) {}},
			{Answer: "no, leave it out", apply: on(service.Name, func(d *Draft) { d.unwanted = true })},
		}})
		drafts = append(drafts, d)
	}
	for i := range drafts {
		if d := &drafts[i]; own(*d) && !matched[d.Manifest.Service] {
			d.Guessed = without(d.Guessed, "image")
			d.ask(fmt.Sprintf("image: Compose runs %s, which is named like this repository, but RAS found no Dockerfile that builds it. RAS releases that published image, so a push to this repository changes nothing that runs. Say where its Dockerfile is to release this code instead.", d.Manifest.Image))
		}
	}
	return drafts, notes
}
