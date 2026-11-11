package agent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/Jenish-1235/ras/first-attempt/drivers/hosts"
)

var unitName = regexp.MustCompile(`^[A-Za-z0-9_.@-]+\.service$`)

// Systemd restarts the service's unit. The unit's ExecStart points at
// <dir>/<service>/current, so a restart picks up the release just switched to.
type Systemd struct{}

// Restart runs `systemctl restart` on the unit.
func (Systemd) Restart(ctx context.Context, service string, run hosts.Run, _ string) error {
	if !unitName.MatchString(run.Unit) {
		return fmt.Errorf("%s needs a systemd unit like %s.service, got %q", service, service, run.Unit)
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	if out, err := exec.CommandContext(ctx, "systemctl", "restart", run.Unit).CombinedOutput(); err != nil {
		return fmt.Errorf("systemctl restart %s: %w: %s", run.Unit, err, out)
	}
	return nil
}

// Stop runs `systemctl stop` on the unit.
func (Systemd) Stop(ctx context.Context, service string, run hosts.Run) error {
	if !unitName.MatchString(run.Unit) {
		return fmt.Errorf("%s needs a systemd unit like %s.service, got %q", service, service, run.Unit)
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	if out, err := exec.CommandContext(ctx, "systemctl", "stop", run.Unit).CombinedOutput(); err != nil {
		return fmt.Errorf("systemctl stop %s: %w: %s", run.Unit, err, out)
	}
	return nil
}

// Process runs the service's command itself, as a child of the agent. It is
// for machines without systemd and for trying RAS on a laptop.
type Process struct {
	Port int // passed to the service as PORT

	mu      sync.Mutex
	running map[string]*exec.Cmd
}

// Restart stops the service's process, if any, and starts the command from
// the release at current. The process ends when ctx does.
func (p *Process) Restart(ctx context.Context, service string, run hosts.Run, current string) error {
	if len(run.Command) == 0 || !filepath.IsLocal(run.Command[0]) {
		return fmt.Errorf("%s needs a command inside its release, like [\"./%s\"]", service, service)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.running == nil {
		p.running = map[string]*exec.Cmd{}
	}
	if old := p.running[service]; old != nil {
		// Cancel sends SIGTERM and Wait gives it WaitDelay before killing it.
		// The error only says the process was signalled, which is the point.
		_ = old.Cancel()
		_ = old.Wait()
	}

	release, err := filepath.EvalSymlinks(current)
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, filepath.Join(release, run.Command[0]), run.Command[1:]...)
	cmd.Dir = release
	// Its own small environment, not the agent's: the agent's holds the
	// token that lets it speak for this host, and the service must not.
	cmd.Env = []string{"PATH=/usr/local/bin:/usr/bin:/bin", "PORT=" + strconv.Itoa(p.Port), "RAS_SERVICE=" + service}
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	cmd.Cancel = func() error {
		if err := cmd.Process.Signal(syscall.SIGTERM); err != nil && !errors.Is(err, os.ErrProcessDone) {
			return err
		}
		return nil
	}
	cmd.WaitDelay = 5 * time.Second
	if err := cmd.Start(); err != nil {
		return err
	}
	p.running[service] = cmd
	return nil
}

// Stop ends the service's process, if it has one.
func (p *Process) Stop(_ context.Context, service string, _ hosts.Run) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if old := p.running[service]; old != nil {
		// The errors only say the process was signalled, which is the point.
		_ = old.Cancel()
		_ = old.Wait()
		delete(p.running, service)
	}
	return nil
}
