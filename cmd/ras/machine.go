package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/Jenish-1235/ras/internal/config"
	"github.com/Jenish-1235/ras/internal/engine"
)

// setup is a machine being set up: where its files go and how its services
// are started. Tests point it at a folder of their own.
type setup struct {
	root      string // "/" on a real machine
	program   string // the ras program its services run: this one
	name      string // the machine's own name
	systemctl func(ctx context.Context, args ...string) error
	tailscale func(ctx context.Context, args ...string) ([]byte, error)
	aptGet    func(ctx context.Context, args ...string) error // nil where there is no apt
	listening func(port int) bool                             // whether something already listens on port
	web       *http.Client                                    // for asking GitLab and RAS's own address whether they answer
	lookup    func(ctx context.Context, network, host string) ([]netip.Addr, error)
	patience  time.Duration // how long to wait for RAS to answer at its address
}

// thisMachine is the machine the command runs on. Setting it up writes to
// /etc and starts services, so it takes root.
func thisMachine() (setup, error) {
	if os.Geteuid() != 0 {
		return setup{}, errors.New("this sets the machine up, so run it as root")
	}
	program, err := os.Executable()
	if err != nil {
		return setup{}, fmt.Errorf("find the ras program: %w", err)
	}
	name, err := os.Hostname()
	if err != nil {
		name = "this machine"
	}
	return setup{root: "/", program: program, name: name, systemctl: func(ctx context.Context, args ...string) error {
		ctx, cancel := context.WithTimeout(ctx, time.Minute)
		defer cancel()
		if out, err := exec.CommandContext(ctx, "systemctl", args...).CombinedOutput(); err != nil {
			return fmt.Errorf("systemctl %s: %w: %s", args[0], err, strings.TrimSpace(string(out)))
		}
		return nil
	}, tailscale: func(ctx context.Context, args ...string) ([]byte, error) {
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, "tailscale", args...).Output()
		var failed *exec.ExitError
		if errors.As(err, &failed) {
			return nil, fmt.Errorf("%w: %s", err, strings.TrimSpace(string(failed.Stderr)))
		}
		return out, err
	}, web: &http.Client{Timeout: checkTimeout}, lookup: net.DefaultResolver.LookupNetIP, patience: time.Minute,
		aptGet: aptGet(), listening: func(port int) bool {
			l, err := net.Listen("tcp", fmt.Sprintf(":%d", port))
			if err != nil {
				return true
			}
			_ = l.Close() // only asked whether the port was free
			return false
		}}, nil
}

// aptGet runs apt-get, or is nil on a machine without it.
func aptGet() func(ctx context.Context, args ...string) error {
	if _, err := exec.LookPath("apt-get"); err != nil {
		return nil
	}
	return func(ctx context.Context, args ...string) error {
		ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, "apt-get", args...)
		// A fixed environment: only internal/config reads this process's, and
		// nothing of the caller's should reach a package install run as root.
		cmd.Env = []string{"PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin", "DEBIAN_FRONTEND=noninteractive"}
		if out, err := cmd.CombinedOutput(); err != nil {
			lines := strings.Split(strings.TrimSpace(string(out)), "\n")
			return fmt.Errorf("apt-get %s: %w: %s", strings.Join(args, " "), err, lines[len(lines)-1])
		}
		return nil
	}
}

// write puts a file on the machine, making the folders above it.
func (s setup) write(name string, mode os.FileMode, content string) error {
	path := filepath.Join(s.root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	// Written beside it and moved into place, so the file has the mode
	// given, never the looser one of a file that was there, and is never
	// seen half written.
	file, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name()) // after the move, there is nothing left to remove
	if err := file.Chmod(mode); err != nil {
		_ = file.Close()
		return err
	}
	if _, err := file.WriteString(content); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

// start installs a unit and starts it, or starts it again if it ran.
func (s setup) start(ctx context.Context, unit, content string) error {
	if err := s.write("etc/systemd/system/"+unit, 0o644, content); err != nil {
		return err
	}
	for _, args := range [][]string{{"daemon-reload"}, {"enable", unit}, {"restart", unit}} {
		if err := s.systemctl(ctx, args...); err != nil {
			return err
		}
	}
	return nil
}

// keep installs a unit and makes sure it runs. A unit already installed as
// given is only started if it isn't running, never restarted: the router
// it may be must not drop requests whenever the agent starts.
func (s setup) keep(ctx context.Context, unit, content string) error {
	if was, err := os.ReadFile(filepath.Join(s.root, "etc/systemd/system", unit)); err == nil && string(was) == content {
		return s.systemctl(ctx, "enable", "--now", unit)
	}
	return s.start(ctx, unit, content)
}

// routerUnit runs the machine's router as a user of its own that can bind
// port 80 and do nothing else a root program could.
const routerUnit = `[Unit]
Description=RAS router: sends each request on port 80 to the service its name leads to
# It runs the ras program {sum}: when the program changes, so does this unit, and the router starts again.
After=network-online.target
Wants=network-online.target

[Service]
ExecStart={program} router -routes {routes} -listen :80
DynamicUser=yes
RuntimeDirectory=ras-router
AmbientCapabilities=CAP_NET_BIND_SERVICE
CapabilityBoundingSet=CAP_NET_BIND_SERVICE
NoNewPrivileges=yes
Restart=always
RestartSec=1

[Install]
WantedBy=multi-user.target
`

const agentUnit = `[Unit]
Description=RAS agent: keeps this machine running what RAS orders
After=network-online.target docker.service
Wants=network-online.target

[Service]
EnvironmentFile=/etc/ras/agent.env
ExecStart={program} agent -dir /var/lib/ras -runner systemd
Restart=always
RestartSec=2

[Install]
WantedBy=multi-user.target
`

// runJoin is `ras join URL CODE`, run on a machine by the line `ras host
// add` prints: it makes the machine one RAS releases to. The machine makes
// its own token here and sends RAS only its SHA-256, with the one-time code
// a person made for it.
func runJoin(ctx context.Context, args []string, out io.Writer) error {
	if len(args) != 2 {
		return errors.New("usage: ras join URL CODE, with RAS's address and the code `ras host add` printed")
	}
	machine, err := thisMachine()
	if err != nil {
		return err
	}
	return join(ctx, machine, strings.TrimSuffix(args[0], "/"), args[1], out)
}

func join(ctx context.Context, machine setup, ras, code string, out io.Writer) error {
	token, sum, err := newToken()
	if err != nil {
		return err
	}
	var joined struct{ ID, Target string }
	in := map[string]string{"code": code, "tokenSha256": sum}
	if err := (client{config.Client{URL: ras}, out}).call(ctx, http.MethodPost, "/agent/join", in, &joined); err != nil {
		return err
	}
	// Only now is there something to keep: the token RAS knows this machine by.
	if err := machine.write("etc/ras/agent.env", 0o600, fmt.Sprintf("RAS_URL=%s\nRAS_AGENT_TOKEN=%s\n", ras, token)); err != nil {
		return fmt.Errorf("%s joined %s, but its token couldn't be kept, so it can't call in. Fix this and join again with a new code: %w", joined.ID, joined.Target, err)
	}
	for _, dir := range []string{"etc/ras/secrets", "var/lib/ras"} {
		if err := os.MkdirAll(filepath.Join(machine.root, dir), 0o700); err != nil {
			return err
		}
	}
	if err := machine.start(ctx, "ras-agent.service", strings.ReplaceAll(agentUnit, "{program}", machine.program)); err != nil {
		return err
	}
	fmt.Fprintf(out, "This machine is %s, one of %s. Its agent is running and calls in to %s.\n\n", joined.ID, joined.Target, ras)
	fmt.Fprintf(out, "Two things stay yours on this machine:\n")
	fmt.Fprintf(out, "  - It needs Docker, and a `docker login` to the registry your images are in.\n")
	fmt.Fprintf(out, "  - Secrets live in /etc/ras/secrets on this machine and never pass through RAS. It makes the ones a service lets it make; put any other there yourself.\n")
	return nil
}

const serverUnit = `[Unit]
Description=RAS: releases what the pipelines build
After=network-online.target
Wants=network-online.target

[Service]
ExecStart={program} serve -config /etc/ras/ras.json
DynamicUser=yes
StateDirectory=ras-server
Restart=always
RestartSec=2
# A stopping RAS lets an upload under way finish.
TimeoutStopSec=12min

[Install]
WantedBy=multi-user.target
`

// stageName is what a stage, and the group of machines behind it, may be called.
var stageName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,30}$`)

// runInit is `ras init`, run once on the machine that will be the RAS
// server: it writes the settings, makes the first person's token and starts
// the service. Machines and repositories are added afterwards, to the
// running RAS, with `ras host add` and `ras attach`.
func runInit(ctx context.Context, args []string, out io.Writer) error {
	flags := flag.NewFlagSet("init", flag.ContinueOnError)
	address := flags.String("url", "", "the address people, pipelines and machines will reach RAS at, such as https://ras.example.com")
	gitlab := flags.String("gitlab", "", "the address of your GitLab, so its pipelines can prove who they are")
	stages := flags.String("stages", "staging,production", "the stages every service goes through, in order; each is a group of machines")
	name := flags.String("name", "admin", "what to call you: the first person who may use this RAS")
	tokenFile := flags.String("token-file", "", "write your token to this new file, readable only by root, instead of showing it; for when an agent sets RAS up and the token must not reach its transcript")
	if err := flags.Parse(args); err != nil {
		return err
	}
	machine, err := thisMachine()
	if err != nil {
		return err
	}
	// With no address and a person at the terminal, init asks; with flags,
	// it asks nothing, for scripts and agents.
	if in, person := terminal(); *address == "" && person {
		a, err := machine.interview(ctx, in, out)
		if err != nil {
			return err
		}
		return initServer(ctx, machine, a, *tokenFile, out)
	}
	return initServer(ctx, machine, answers{address: *address, gitlab: *gitlab, stages: strings.Split(*stages, ","), name: *name}, *tokenFile, out)
}

// setUpBefore refuses a machine RAS was set up on before.
func (s setup) setUpBefore() error {
	if _, err := os.Stat(filepath.Join(s.root, "etc/ras/ras.json")); err == nil {
		return errors.New("this machine already has /etc/ras/ras.json, so RAS was set up here before; nothing was changed. `ras check` shows what it still needs")
	}
	return nil
}

func initServer(ctx context.Context, machine setup, a answers, tokenFile string, out io.Writer) error {
	address, gitlab, stages, name := strings.TrimSuffix(a.address, "/"), strings.TrimSuffix(a.gitlab, "/"), a.stages, a.name
	// Machines pipe RAS's join script into a shell as root, and RAS trusts
	// the ID tokens GitLab's keys sign: neither may travel where it can be
	// changed on the way.
	if err := config.Secure(address); err != nil {
		return fmt.Errorf("say where RAS will be reached, such as ras init -url https://ras.example.com: %w", err)
	}
	if gitlab != "" {
		if err := config.Secure(gitlab); err != nil {
			return fmt.Errorf("-gitlab is your GitLab's address, such as https://gitlab.example.com: %w", err)
		}
	}
	if err := machine.setUpBefore(); err != nil {
		return err
	}
	if tokenFile != "" {
		if !filepath.IsAbs(tokenFile) {
			return fmt.Errorf("-token-file takes a full path, such as /root/ras-token, not %q", tokenFile)
		}
		// A file that is there may be someone's token: never overwrite it.
		if _, err := os.Lstat(filepath.Join(machine.root, tokenFile)); err == nil {
			return fmt.Errorf("%s is already there; nothing was changed. Name a new file for the token", tokenFile)
		}
	}
	settings := config.File{
		Listen: "127.0.0.1:7300", Ledger: "/var/lib/ras-server/ledger.jsonl",
		PublicURL: address, CLI: "/var/lib/ras-server/cli",
	}
	var path []engine.StageSpec
	for _, stage := range stages {
		if !stageName.MatchString(stage) {
			return fmt.Errorf("%q can't be a stage's name; use lower-case letters, digits and dashes", stage)
		}
		settings.Targets = append(settings.Targets, config.Target{Name: stage, Kind: "hosts"})
		path = append(path, engine.StageSpec{Name: stage, Target: stage})
	}
	raw, err := json.Marshal(path)
	if err != nil {
		return err
	}
	settings.Path = raw
	if gitlab != "" {
		settings.Forge = &config.Forge{Kind: "gitlab", URL: gitlab}
	}
	token, sum, err := newToken()
	if err != nil {
		return err
	}
	settings.Actors = []config.Actor{{ID: name, Name: name, Kind: "person", TokenSHA256: sum}}
	written, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return err
	}
	if err := machine.write("etc/ras/ras.json", 0o644, string(written)+"\n"); err != nil {
		return err
	}
	// The token is handed over only once RAS runs. Until then the settings
	// that hold its hash, and the token's file, are taken away again on a
	// failure, so init can be run again: left there, the settings would
	// lock out the one person who may act.
	if tokenFile != "" {
		err = machine.write(tokenFile, 0o600, token+"\n")
	}
	if err == nil {
		err = machine.offer()
	}
	if err == nil {
		err = machine.start(ctx, "ras.service", strings.ReplaceAll(serverUnit, "{program}", machine.program))
	}
	if err != nil {
		left := []string{"/etc/ras/ras.json"}
		if tokenFile != "" {
			left = append(left, tokenFile)
		}
		for _, file := range left {
			if gone := os.Remove(filepath.Join(machine.root, file)); gone != nil && !errors.Is(gone, os.ErrNotExist) {
				return fmt.Errorf("%w; and %s couldn't be taken away (%v): remove it before running ras init again", err, file, gone)
			}
		}
		return err
	}

	fmt.Fprintf(out, "RAS is running on this machine and listens on 127.0.0.1:7300.\n")
	host := hostOf(address)
	https := fmt.Sprintf("Put it behind TLS at %s. %s", address, withCaddy(host))
	if self := machine.tailnet(ctx); self.name != "" && host == self.name {
		https = machine.serveTailnet(ctx, self, address, out)
	} else if a.caddy {
		https = machine.serveCaddy(ctx, address, out)
	}
	fmt.Fprintln(out)
	held := "the token above"
	if tokenFile != "" {
		held = "the token in " + tokenFile
		fmt.Fprintf(out, "Your token is in %s, readable only by root. RAS keeps only its hash.\n\n", tokenFile)
	} else {
		fmt.Fprintf(out, "Your token, shown this once. RAS keeps only its hash:\n  %s\n\n", token)
	}
	if https == "" {
		fmt.Fprintf(out, "Open %s and paste %s to see RAS.\n\n", address, held)
	}
	steps := []string{
		fmt.Sprintf("On your own machine: export RAS_URL=%s RAS_TOKEN=<%s>", address, held),
		fmt.Sprintf("Add each machine: ras host add -target %s   (it prints one line to run on the machine)", stages[0]),
		"In a checkout of each repository: ras attach",
		"Whenever you want to know what RAS still needs: ras check",
	}
	if https != "" {
		steps = append([]string{https}, steps...)
	}
	fmt.Fprintf(out, "Next:\n")
	for i, step := range steps {
		fmt.Fprintf(out, "  %d. %s\n", i+1, step)
	}
	fmt.Fprintln(out)
	fmt.Fprintf(out, "The settings are in /etc/ras/ras.json. This machine's kind of ras program is offered to machines and pipelines; put the other kind beside it in /var/lib/ras-server/cli if yours differ.\n")
	return nil
}

// offer puts this ras program where RAS serves it from, with its checksum,
// so that machines and pipelines can fetch the same program RAS runs.
func (s setup) offer() error {
	program, err := os.ReadFile(s.program)
	if err != nil {
		return fmt.Errorf("read the ras program: %w", err)
	}
	file := "ras-linux-" + runtime.GOARCH
	sum := sha256.Sum256(program)
	if err := s.write("var/lib/ras-server/cli/"+file, 0o755, string(program)); err != nil {
		return err
	}
	return s.write("var/lib/ras-server/cli/SHA256SUMS", 0o644, hex.EncodeToString(sum[:])+"  "+file+"\n")
}
