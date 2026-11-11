package agent

import (
	"context"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Jenish-1235/ras/drivers/hosts"
)

// jobLimit is how long a job may run before it is stopped and counts as failed.
const jobLimit = 15 * time.Minute

// settingsDir is where a host keeps each service's settings and secrets, as
// <service>.env. A person puts them there. They never pass through RAS. It
// is a folder of its own: the agent's token sits one level up, and no
// service's name may ever reach it.
const settingsDir = "/etc/ras/services"

// versionLabel is the label a container carries so that a restarted agent
// can tell which version it was started from.
const versionLabel = "ras.version"

// Everything handed to docker is checked against these first, so a value
// can never be read as an option.
var (
	serviceName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)
	publish     = regexp.MustCompile(`^([0-9]{1,3}(\.[0-9]{1,3}){3}:)?[0-9]{1,5}:[0-9]{1,5}(/(tcp|udp))?$`)
	volume      = regexp.MustCompile(`^/[^:\s]*:/[^:\s]*(:ro)?$`)
	network     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)
	envName     = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	folder      = regexp.MustCompile(`^/[^:\s]+$`)
)

// Docker runs containers with the docker command on this host. A service's
// container is named ras-<service>, and it comes back by itself after a
// reboot.
type Docker struct {
	Settings string // where each service's settings file is kept; settingsDir when left out
}

// Running returns the version the service's container was started from.
func (Docker) Running(ctx context.Context, service string) (string, error) {
	name, err := containerName(service)
	if err != nil {
		return "", err
	}
	out, err := docker(ctx, 30*time.Second, "inspect", "--format", `{{.State.Running}} {{index .Config.Labels "`+versionLabel+`"}}`, name)
	if err != nil {
		if strings.Contains(err.Error(), "No such") {
			return "", nil
		}
		return "", err
	}
	if state := strings.Fields(out); len(state) == 2 && state[0] == "true" {
		return state[1], nil
	}
	return "", nil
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
func (d Docker) Replace(ctx context.Context, service, image string, how hosts.Container) error {
	name, err := containerName(service)
	if err != nil {
		return err
	}
	if !hosts.IsImage(image) {
		return fmt.Errorf("%q is not an image pinned by its digest", image)
	}
	args := []string{"run", "--detach", "--name", name, "--restart", "unless-stopped", "--label", versionLabel + "=" + image}
	for _, p := range how.Publish {
		if !publish.MatchString(p) {
			return fmt.Errorf("%s publishes %q, which is not a port mapping like 8080:80", service, p)
		}
		args = append(args, "--publish", p)
	}
	settings, err := d.surroundings(ctx, service, how)
	if err != nil {
		return err
	}
	if how.Network != "" {
		// The other services on the network reach it by its name.
		args = append(args, "--network-alias", service)
	}
	// Whatever follows the image is handed to the program inside it, word
	// by word and through no shell, so it can't be read as an option here.
	args = append(append(append(args, settings...), image), how.Command...)

	// Stop gives the service its ten seconds to finish what it is doing.
	// Neither step fails the switch when there was no container to begin with.
	if _, err := docker(ctx, time.Minute, "stop", name); err != nil && !strings.Contains(err.Error(), "No such") {
		return err
	}
	if _, err := docker(ctx, time.Minute, "rm", "--force", name); err != nil && !strings.Contains(err.Error(), "No such") {
		return err
	}
	_, err = docker(ctx, time.Minute, args...)
	return err
}

// Finish runs the service's job from image to its end, in a container that
// is removed afterwards. It gets the service's settings file, folders and
// network, and no ports.
func (d Docker) Finish(ctx context.Context, service, job, image string, how hosts.Container) error {
	name, err := containerName(service + "-" + job)
	if err != nil {
		return err
	}
	if !hosts.IsImage(image) {
		return fmt.Errorf("%q is not an image pinned by its digest", image)
	}
	settings, err := d.surroundings(ctx, service, how)
	if err != nil {
		return err
	}
	// One left over from a run that was cut short would keep its name.
	if _, err := docker(ctx, time.Minute, "rm", "--force", name); err != nil && !strings.Contains(err.Error(), "No such") {
		return err
	}
	_, err = docker(ctx, jobLimit, append(append([]string{"run", "--rm", "--name", name}, settings...), image)...)
	return err
}

// Remove stops and removes the service's container.
func (Docker) Remove(ctx context.Context, service string) error {
	name, err := containerName(service)
	if err != nil {
		return err
	}
	if _, err := docker(ctx, time.Minute, "stop", name); err != nil && !strings.Contains(err.Error(), "No such") {
		return err
	}
	if _, err := docker(ctx, time.Minute, "rm", "--force", name); err != nil && !strings.Contains(err.Error(), "No such") {
		return err
	}
	return nil
}

// surroundings returns the docker options that give a container the
// service's settings file, folders and network. A network that isn't there
// yet is made. A service that names no settings file gets the one the host
// keeps for it, when there is one.
func (d Docker) surroundings(ctx context.Context, service string, how hosts.Container) ([]string, error) {
	var args []string
	dir := d.Settings
	if dir == "" {
		dir = settingsDir
	}
	kept := how.EnvFile
	if kept == "" {
		kept = filepath.Join(dir, service+".env")
	} else if !filepath.IsAbs(kept) {
		return nil, fmt.Errorf("%s reads its settings from %q, which must be a full path on the host", service, kept)
	}
	if absent := missing(kept, how.Secrets); len(absent) > 0 {
		return nil, fmt.Errorf("%s needs %s, and this host's settings file for it, %s, doesn't set it", service, strings.Join(absent, " and "), kept)
	}
	// A service set up by hand must have the file it names. One that runs
	// from its manifest has one only when a person put it there.
	if how.EnvFile != "" || exists(kept) {
		args = append(args, "--env-file", kept)
	}
	for _, name := range slices.Sorted(maps.Keys(how.Env)) {
		if !envName.MatchString(name) {
			return nil, fmt.Errorf("%s has a setting named %q, which can't be an environment variable", service, name)
		}
		args = append(args, "--env", name+"="+how.Env[name])
	}
	if how.Data != "" {
		if !folder.MatchString(how.Data) || !serviceName.MatchString(service) {
			return nil, fmt.Errorf("%s keeps its data in %q, which is not a folder inside its container like /data", service, how.Data)
		}
		// A volume of the service's own. Stopping and removing the container
		// leaves it, so what it holds outlives every version.
		args = append(args, "--volume", "ras-"+service+":"+how.Data)
	}
	if how.Machine != "" {
		if !network.MatchString(how.Machine) {
			return nil, fmt.Errorf("%s reaches its machine as %q, which can't be a host's name", service, how.Machine)
		}
		args = append(args, "--add-host", how.Machine+":host-gateway")
	}
	for _, v := range how.Volumes {
		if !volume.MatchString(v) {
			return nil, fmt.Errorf("%s mounts %q, which is not a folder mapping like /srv/%s:/data", service, v, service)
		}
		args = append(args, "--volume", v)
	}
	if how.Network != "" {
		if !network.MatchString(how.Network) {
			return nil, fmt.Errorf("%s joins the network %q, which is not a Docker network's name", service, how.Network)
		}
		if err := join(ctx, how.Network); err != nil {
			return nil, err
		}
		args = append(args, "--network", how.Network)
	}
	return args, nil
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

// missing returns the names a settings file doesn't set. A file that isn't
// there sets none.
func missing(file string, names []string) []string {
	set := map[string]bool{}
	if raw, err := os.ReadFile(file); err == nil {
		for _, line := range strings.Split(string(raw), "\n") {
			if name, _, ok := strings.Cut(strings.TrimSpace(line), "="); ok && !strings.HasPrefix(name, "#") {
				set[strings.TrimSpace(name)] = true
			}
		}
	}
	var absent []string
	for _, name := range names {
		if !set[name] {
			absent = append(absent, name)
		}
	}
	return absent
}

// exists reports whether a file is there to be read.
func exists(file string) bool {
	info, err := os.Stat(file)
	return err == nil && info.Mode().IsRegular()
}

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
	out, err := exec.CommandContext(ctx, "docker", args...).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("docker %s: %w: %s", args[0], err, strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}
