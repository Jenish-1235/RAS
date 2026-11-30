package agent

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Jenish-1235/ras/drivers/hosts"
)

// jobLimit is how long a job may run before it is stopped and counts as failed.
const jobLimit = 15 * time.Minute

// jobLabel marks a job's container; keepJobs is how long one is kept after
// it starts: a run ends within jobLimit, and is then kept for an hour.
const (
	jobLabel = "ras.job"
	keepJobs = "75m"
)

// secretsDir is where a host keeps secrets: one file each, under its
// owner's name. They never pass through RAS. It is a folder of its own:
// the agent's token sits one level up, and no name may ever reach it.
const secretsDir = "/etc/ras/secrets"

// The labels a container carries so that a restarted agent can tell which
// version it was started from, and in which way.
const (
	versionLabel  = "ras.version"
	revisionLabel = "ras.revision"
	slotLabel     = "ras.slot" // which of the service's two slots on the machine it runs in
)

// Everything handed to docker is checked against these first, so a value
// can never be read as an option.
var (
	serviceName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)
	publish     = regexp.MustCompile(`^([0-9]{1,3}(\.[0-9]{1,3}){3}:)?[0-9]{1,5}:[0-9]{1,5}(/(tcp|udp))?$`)
	volume      = regexp.MustCompile(`^/[^:\s]*:/[^:\s]*(:ro)?$`)
	network     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)
	envName     = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	// A secret's owner and its key are folder and file names, so neither
	// may be "..", hold a slash or start with a dot.
	secretName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	folder     = regexp.MustCompile(`^/[^:\s]+$`)
)

// Docker runs containers with the docker command on this host. A service's
// container is named ras-<service>, and it comes back by itself after a
// reboot.
type Docker struct {
	Secrets string // where secrets are kept; secretsDir when left out
}

// Running returns the version the service's container was started from,
// and the way it was started.
func (Docker) Running(ctx context.Context, service string) (version, revision string, err error) {
	name, err := containerName(service)
	if err != nil {
		return "", "", err
	}
	out, err := docker(ctx, 30*time.Second, "inspect", "--format",
		`{{.State.Running}} {{index .Config.Labels "`+versionLabel+`"}} {{index .Config.Labels "`+revisionLabel+`"}}`, name)
	if err != nil {
		if absent(err) {
			return "", "", nil
		}
		return "", "", err
	}
	state := strings.Fields(out)
	switch {
	case len(state) < 2 || state[0] != "true":
		return "", "", nil
	case len(state) == 2:
		return state[1], "", nil // started before containers carried the way they run
	}
	return state[1], state[2], nil
}

// Up reports whether the service's container is running and has stayed up
// since it was started. One that Docker keeps restarting is not up, even
// in the moments it runs.
func (Docker) Up(ctx context.Context, service string) (bool, int, error) {
	name, err := containerName(service)
	if err != nil {
		return false, 0, err
	}
	out, err := docker(ctx, 30*time.Second, "inspect", "--format", `{{.State.Running}} {{.RestartCount}}`, name)
	if err != nil {
		if absent(err) {
			return false, 0, nil
		}
		return false, 0, err
	}
	running, count, _ := strings.Cut(out, " ")
	restarts, err := strconv.Atoi(count)
	return running == "true", restarts, err
}

// Docker can say what a container printed: the agent reports why one
// didn't come up in its own words.
var _ Teller = Docker{}

// Said returns the end of what the service's container printed, the run
// before a restart included, with its secrets' values hidden.
func (d Docker) Said(ctx context.Context, service string, how hosts.Container) (string, error) {
	name, err := containerName(service)
	if err != nil {
		return "", err
	}
	output, err := docker(ctx, 10*time.Second, "logs", "--tail", "50", name)
	return hidden(output, d.values(how)), err
}

// values returns the secrets how names that this machine keeps, by key.
// One it doesn't have is left out: it is never made here.
func (d Docker) values(how hosts.Container) map[string]string {
	dir := cmp.Or(d.Secrets, secretsDir)
	values := map[string]string{}
	for _, s := range how.Secrets {
		if !secretName.MatchString(how.Owner) || !secretName.MatchString(s.Key) {
			continue
		}
		if value, err := kept(filepath.Join(dir, how.Owner, s.Key), false); err == nil {
			values[s.Key] = value
		}
	}
	return values
}

// Pull fetches an image. The registry login is the host's own.
func (Docker) Pull(ctx context.Context, image string) error {
	if !hosts.IsImage(image) {
		return fmt.Errorf("%q is not an image pinned by its digest", image)
	}
	// An image can be gigabytes on a slow link.
	_, err := docker(ctx, 30*time.Minute, "pull", "--quiet", image)
	return err
}

// Replace stops and removes the service's container, then starts one from
// image. The old image stays on the host, so going back needs no download.
func (d Docker) Replace(ctx context.Context, service, image, revision string, how hosts.Container) error {
	name, err := containerName(service)
	if err != nil {
		return err
	}
	// Everything is checked before the running container is touched.
	run, done, err := d.command(ctx, name, service, image, revision, how, d.bound(ctx, how.Publish))
	if err != nil {
		return err
	}
	defer done()
	// Stop gives the service its ten seconds to finish what it is doing.
	// Neither step fails the switch when there was no container to begin with.
	if _, err := docker(ctx, time.Minute, "stop", name); err != nil && !absent(err) {
		return err
	}
	if _, err := docker(ctx, time.Minute, "rm", "--force", name); err != nil && !absent(err) {
		return err
	}
	_, err = docker(ctx, time.Minute, run...)
	return err
}

// command is the docker run that starts image as the container name,
// published as publishes says, with the service's names, settings and
// secrets; labels are more of its labels. Every value is checked here, so
// nothing that could be read as an option reaches docker. done cleans up
// once it has run.
func (d Docker) command(ctx context.Context, name, service, image, revision string, how hosts.Container, publishes []string, labels ...string) (args []string, done func(), err error) {
	if !hosts.IsImage(image) {
		return nil, nil, fmt.Errorf("%q is not an image pinned by its digest", image)
	}
	args = []string{"run", "--detach", "--name", name, "--restart", "unless-stopped", "--label", versionLabel + "=" + image}
	if revision != "" {
		if !secretName.MatchString(revision) {
			return nil, nil, fmt.Errorf("%q can't name the way %s runs", revision, service)
		}
		args = append(args, "--label", revisionLabel+"="+revision)
	}
	for _, label := range labels {
		args = append(args, "--label", label)
	}
	for _, p := range publishes {
		if !publish.MatchString(p) {
			return nil, nil, fmt.Errorf("%s publishes %q, which is not a port mapping like 8080:80", service, p)
		}
		args = append(args, "--publish", p)
	}
	// The way in is the machine's router on port 80; the container never takes it.
	names, err := known(service, how)
	if err != nil {
		return nil, nil, err
	}
	settings, done, err := d.surroundings(ctx, service, how)
	if err != nil {
		return nil, nil, err
	}
	args = append(args, names...)
	// Whatever follows the image is handed to the program inside it, word
	// by word and through no shell, so it can't be read as an option here.
	return append(append(append(args, settings...), image), how.Command...), done, nil
}

// Slot returns the slot the service's container runs in, and whether it
// runs in one: a container started before there were slots doesn't.
func (Docker) Slot(ctx context.Context, service string) (int, bool, error) {
	name, err := containerName(service)
	if err != nil {
		return 0, false, err
	}
	out, err := docker(ctx, 30*time.Second, "inspect", "--format", `{{index .Config.Labels "`+slotLabel+`"}}`, name)
	if err != nil {
		if absent(err) {
			return 0, false, nil
		}
		return 0, false, err
	}
	slot, err := strconv.Atoi(strings.TrimSpace(out))
	return slot, err == nil && (slot == 0 || slot == 1), nil
}

// Gateway returns where the machine's containers reach it: the gateway of
// Docker's default bridge network, which host-gateway names.
func (Docker) Gateway(ctx context.Context) (string, error) {
	out, err := docker(ctx, 30*time.Second, "network", "inspect", "bridge", "--format", "{{range .IPAM.Config}}{{.Gateway}} {{end}}")
	if err != nil {
		return "", err
	}
	for _, field := range strings.Fields(out) {
		if gateway, err := netip.ParseAddr(field); err == nil && gateway.Is4() && !gateway.IsUnspecified() {
			return gateway.String(), nil
		}
	}
	return "", fmt.Errorf("Docker's bridge network names no IPv4 gateway (%q)", strings.TrimSpace(out))
}

// bound publishes each port on the machine's own addresses only: loopback,
// where the agent asks its health, and the gateway, where other
// repositories' containers reach it. Never on every address, which would
// put a store on the internet; without the gateway, on loopback alone. A
// port that already names its address is left as it says.
func (d Docker) bound(ctx context.Context, publishes []string) []string {
	gateway, err := d.Gateway(ctx)
	var out []string
	for _, p := range publishes {
		if strings.Count(p, ":") != 1 {
			out = append(out, p)
			continue
		}
		out = append(out, "127.0.0.1:"+p)
		if err == nil {
			out = append(out, gateway+":"+p)
		}
	}
	return out
}

// StartBeside starts image as <container>.next, in slot, beside whatever
// runs: its port inside published only on the slot's loopback port, so only
// the machine's router reaches it. A .next left over from before is removed.
func (d Docker) StartBeside(ctx context.Context, service, image, revision string, slot int, how hosts.Container) error {
	name, err := containerName(service)
	if err != nil {
		return err
	}
	platform, inner, err := platformPort(how)
	if err != nil {
		return err
	}
	slotted := fmt.Sprintf("127.0.0.1:%d:%d", hosts.SlotPort(platform, slot), inner)
	run, done, err := d.command(ctx, name+".next", service, image, revision, how, []string{slotted}, slotLabel+"="+strconv.Itoa(slot))
	if err != nil {
		return err
	}
	defer done()
	// A switch that stopped the old container but couldn't rename the new
	// one leaves the service running as .next: that is the live one, so
	// it is renamed back, never removed.
	if _, err := docker(ctx, 30*time.Second, "inspect", "--format", "{{.Id}}", name); absent(err) {
		if _, err := docker(ctx, time.Minute, "rename", name+".next", name); err == nil {
			return fmt.Errorf("%s was left running as %s.next by a switch that couldn't finish; it is %s again, so try the switch once more", service, name, name)
		}
	}
	if _, err := docker(ctx, time.Minute, "rm", "--force", name+".next"); err != nil && !absent(err) {
		return err
	}
	_, err = docker(ctx, time.Minute, run...)
	return err
}

// Settle makes <container>.next the service's container, stopping the one
// before it with its ten seconds to finish; with keep false it removes the
// .next and leaves what ran.
func (Docker) Settle(ctx context.Context, service string, keep bool) error {
	name, err := containerName(service)
	if err != nil {
		return err
	}
	if !keep {
		if _, err := docker(ctx, time.Minute, "rm", "--force", name+".next"); err != nil && !absent(err) {
			return err
		}
		return nil
	}
	if _, err := docker(ctx, time.Minute, "stop", name); err != nil && !absent(err) {
		return err
	}
	if _, err := docker(ctx, time.Minute, "rm", "--force", name); err != nil && !absent(err) {
		return err
	}
	_, err = docker(ctx, time.Minute, "rename", name+".next", name)
	return err
}

// platformPort reads a container's first published port: the machine's
// port the platform gave the service, and the port inside.
func platformPort(how hosts.Container) (platform, inner int, err error) {
	if len(how.Publish) == 0 {
		return 0, 0, errors.New("it publishes no port")
	}
	outer, in, _ := strings.Cut(how.Publish[0], ":")
	platform, errOuter := strconv.Atoi(outer)
	inner, errInner := strconv.Atoi(in)
	if errOuter != nil || errInner != nil {
		return 0, 0, fmt.Errorf("%q is not a port mapping like 20000:8080", how.Publish[0])
	}
	return platform, inner, nil
}

// Finish runs the service's job from image to its end. It gets the
// service's settings file, folders and network, and no ports. The container
// is named after the run RAS ordered: the same run ordered again, after the
// agent started again, is waited for and never started twice, and the name
// can't be a service's. It is kept for an hour after it ends, so an agent
// that starts again reads how it ended. A run that passes the time limit is
// stopped; one whose agent is stopping is left to finish, for the agent
// that starts next to wait for.
func (d Docker) Finish(ctx context.Context, id, service, job, image string, how hosts.Container, again bool) error {
	if !plainName.MatchString(service) || !plainName.MatchString(job) {
		return fmt.Errorf("the %q job of %q can't name a container", job, service)
	}
	if !hosts.IsImage(image) {
		return fmt.Errorf("%q is not an image pinned by its digest", image)
	}
	run := sha256.Sum256([]byte(id))
	// RAS gives no name with a dot in it, so this is no service's "ras-<name>".
	name := "ras-job." + service + "." + job + "." + hex.EncodeToString(run[:4])
	if _, err := docker(ctx, 30*time.Second, "inspect", "--format", "{{.State.Status}}", name); err == nil {
		code, err := docker(ctx, jobLimit, "wait", name)
		switch {
		case err != nil:
			return fmt.Errorf("the %s job ran while the agent was away, and how it ended can't be told: %w", job, err)
		case code != "0":
			return fmt.Errorf("the %s job ran while the agent was away and ended with %s", job, code)
		}
		return nil
	} else if !absent(err) {
		return err
	} else if again {
		return fmt.Errorf("the agent started again while the %s job ran, and it is gone, so how it ended can't be told: it may have run, in part or whole", job)
	}
	// Runs kept long enough for an agent that starts again to read are let go.
	if _, err := docker(ctx, time.Minute, "container", "prune", "--force", "--filter", "label="+jobLabel, "--filter", "until="+keepJobs); err != nil {
		return err
	}
	settings, done, err := d.surroundings(ctx, service, how)
	if err != nil {
		return err
	}
	defer done()
	// A job that is the service's own image, run another way, says how.
	_, err = docker(ctx, jobLimit, append(append(append([]string{"run", "--name", name, "--label", jobLabel + "=" + service}, settings...), image), how.Command...)...)
	if err != nil {
		// What the job printed is reported, so its secrets are taken out.
		err = errors.New(hidden(err.Error(), d.values(how)))
	}
	if err != nil && ctx.Err() == nil {
		// Over its time, or docker was cut off: what still runs is stopped,
		// and kept like any run that ended.
		_, _ = docker(context.WithoutCancel(ctx), time.Minute, "stop", name)
	}
	return err
}

// Remove stops and removes the service's container.
func (Docker) Remove(ctx context.Context, service string) error {
	name, err := containerName(service)
	if err != nil {
		return err
	}
	if _, err := docker(ctx, time.Minute, "stop", name); err != nil && !absent(err) {
		return err
	}
	if _, err := docker(ctx, time.Minute, "rm", "--force", name); err != nil && !absent(err) {
		return err
	}
	return nil
}

// known returns the docker options that name a service's container on its
// network: its own name, and any other name the services beside it already
// use for it. A job's container gets none of them: a job must never be
// sent what is meant for the service.
func known(service string, how hosts.Container) ([]string, error) {
	if how.Network == "" {
		return nil, nil
	}
	var args []string
	for _, alias := range append([]string{service}, how.Aliases...) {
		if !network.MatchString(alias) {
			return nil, fmt.Errorf("%s is known as %q, which can't be a name on a network", service, alias)
		}
		args = append(args, "--network-alias", alias)
	}
	return args, nil
}

// surroundings returns the docker options that give a container the
// service's settings, secrets, folders and network. A network that isn't
// there yet is made. done removes what was written for docker to read,
// once the container has been started.
func (d Docker) surroundings(ctx context.Context, service string, how hosts.Container) (args []string, done func(), err error) {
	done = func() {}
	if how.EnvFile != "" {
		if !filepath.IsAbs(how.EnvFile) {
			return nil, done, fmt.Errorf("%s reads its settings from %q, which must be a full path on the host", service, how.EnvFile)
		}
		args = append(args, "--env-file", how.EnvFile)
	}
	if len(how.Secrets) > 0 {
		file, err := d.secrets(service, how)
		if err != nil {
			return nil, done, err
		}
		// Docker reads the file when it starts the container. Nothing
		// needs it afterwards, so it isn't left lying around.
		done = func() { _ = os.Remove(file) }
		args = append(args, "--env-file", file)
	}
	for _, name := range slices.Sorted(maps.Keys(how.Env)) {
		if !envName.MatchString(name) {
			return nil, done, fmt.Errorf("%s has a setting named %q, which can't be an environment variable", service, name)
		}
		args = append(args, "--env", name+"="+how.Env[name])
	}
	if how.Data != "" {
		if !folder.MatchString(how.Data) || !serviceName.MatchString(service) {
			return nil, done, fmt.Errorf("%s keeps its data in %q, which is not a folder inside its container like /data", service, how.Data)
		}
		// A volume of the service's own. Stopping and removing the container
		// leaves it, so what it holds outlives every version.
		args = append(args, "--volume", "ras-"+service+":"+how.Data)
	}
	if how.Machine != "" {
		if !network.MatchString(how.Machine) {
			return nil, done, fmt.Errorf("%s reaches its machine as %q, which can't be a host's name", service, how.Machine)
		}
		args = append(args, "--add-host", how.Machine+":host-gateway")
	}
	for _, v := range how.Volumes {
		if !volume.MatchString(v) {
			return nil, done, fmt.Errorf("%s mounts %q, which is not a folder mapping like /srv/%s:/data", service, v, service)
		}
		args = append(args, "--volume", v)
	}
	if how.Network != "" {
		if !network.MatchString(how.Network) {
			return nil, done, fmt.Errorf("%s joins the network %q, which is not a Docker network's name", service, how.Network)
		}
		if err := join(ctx, how.Network); err != nil {
			return nil, done, err
		}
		args = append(args, "--network", how.Network)
	}
	return args, done, nil
}

// join makes the Docker network when the host doesn't have it yet.
func join(ctx context.Context, name string) error {
	if _, err := docker(ctx, 30*time.Second, "network", "inspect", "--format", "{{.Name}}", name); err == nil {
		return nil
	}
	// Two containers starting at once may both find it missing: the one
	// that loses is told it exists, which is all it wanted.
	if _, err := docker(ctx, 30*time.Second, "network", "create", name); err != nil && !strings.Contains(err.Error(), "already exists") {
		return err
	}
	return nil
}

// secrets writes the container's secrets to a file only root can read, for
// docker to take them from, and returns the file. A secret this host
// doesn't hold is made when the order allows it, and refused otherwise.
func (d Docker) secrets(service string, how hosts.Container) (string, error) {
	dir := d.Secrets
	if dir == "" {
		dir = secretsDir
	}
	if !secretName.MatchString(how.Owner) {
		return "", fmt.Errorf("%s has secrets and no owner RAS can keep them under", service)
	}
	var lines strings.Builder
	for _, s := range how.Secrets {
		if !envName.MatchString(s.Name) || !secretName.MatchString(s.Key) || strings.ContainsAny(s.Form, "\r\n") {
			return "", fmt.Errorf("%s has a secret named %q for %q, which can't be kept", service, s.Key, s.Name)
		}
		value, err := kept(filepath.Join(dir, how.Owner, s.Key), s.Generate)
		if err != nil {
			return "", fmt.Errorf("%s needs the secret %s: %w", service, s.Key, err)
		}
		fmt.Fprintf(&lines, "%s=%s\n", s.Name, s.Written(value))
	}
	starting := filepath.Join(dir, ".starting")
	if err := os.MkdirAll(starting, 0o700); err != nil {
		return "", err
	}
	// CreateTemp makes it readable by its owner alone.
	file, err := os.CreateTemp(starting, service+"-*.env")
	if err != nil {
		return "", err
	}
	_, err = file.WriteString(lines.String())
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(file.Name())
		return "", err
	}
	return file.Name(), nil
}

// kept returns the secret in file. One that isn't there is made, as 32
// random bytes, when make allows it: so a secret is born on the machine
// that uses it and is never anywhere else.
func kept(file string, generate bool) (string, error) {
	for range 2 {
		raw, err := os.ReadFile(file)
		if err == nil {
			value := strings.TrimRight(string(raw), "\r\n")
			if value == "" || strings.ContainsAny(value, "\r\n") {
				return "", fmt.Errorf("%s must hold one line, and it is empty or holds several", file)
			}
			return value, nil
		}
		switch {
		case !errors.Is(err, fs.ErrNotExist):
			return "", err
		case !generate:
			return "", fmt.Errorf("this host doesn't hold it, and it isn't one the host may make; put its value in %s", file)
		}
		random := make([]byte, 32)
		if _, err := rand.Read(random); err != nil {
			return "", err
		}
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			return "", err
		}
		// Two services that name the same secret may start at once. The
		// one that loses reads what the other made.
		made, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		_, err = made.WriteString(hex.EncodeToString(random) + "\n")
		if closeErr := made.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			return "", err
		}
	}
	return "", fmt.Errorf("%s couldn't be read back after it was made", file)
}

// absent reports whether docker said there is no such container. Docker
// writes it "No such" or, from version 29, "no such".
// absent reports whether docker said there was no such container; never
// for no error, so it is safe to ask either way.
func absent(err error) bool {
	return err != nil && strings.Contains(strings.ToLower(err.Error()), "no such")
}

// plainName is a name RAS gives a service or a job: lower-case letters,
// digits and dashes.
var plainName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

func containerName(service string) (string, error) {
	if !serviceName.MatchString(service) {
		return "", fmt.Errorf("%q can't be a container's name", service)
	}
	return "ras-" + service, nil
}

// docker runs the docker command and returns what it printed. An error
// carries what docker said, which is the only useful part.
func docker(ctx context.Context, limit time.Duration, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	// A job can print for its whole run; only its end is ever read.
	out := &tail{max: 64 << 10}
	command := exec.CommandContext(ctx, "docker", args...)
	command.Stdout, command.Stderr = out, out
	if err := command.Run(); err != nil {
		return "", fmt.Errorf("docker %s: %w: %s", args[0], err, strings.TrimSpace(string(out.kept)))
	}
	return strings.TrimSpace(string(out.kept)), nil
}

// tail keeps the last max bytes written to it.
type tail struct {
	kept []byte
	max  int
}

func (t *tail) Write(p []byte) (int, error) {
	t.kept = append(t.kept, p...)
	if over := len(t.kept) - t.max; over > 0 {
		t.kept = append(t.kept[:0], t.kept[over:]...)
	}
	return len(p), nil
}
