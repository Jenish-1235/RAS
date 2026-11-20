package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/Jenish-1235/ras/internal/config"
	"github.com/Jenish-1235/ras/internal/server"
)

// errNotSetUp is a person stopping before init's last question.
var errNotSetUp = errors.New("you stopped before the last question, so nothing on this machine was changed")

// personName is what the first person may be called: an actor's ID.
var personName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// answers is what init needs to set RAS up.
type answers struct {
	address, gitlab, name string
	stages                []string
	caddy                 bool // install Caddy to give RAS HTTPS at its address
}

// interview finds out what it can about this machine and asks a person
// at the terminal only what is left. Nothing on the machine changes here,
// so stopping partway leaves it as it was.
func (s setup) interview(ctx context.Context, in io.Reader, out io.Writer) (answers, error) {
	var a answers
	if err := s.setUpBefore(); err != nil {
		return a, err
	}
	lines := bufio.NewScanner(in)
	ask := func(question, fallback string, valid func(string) error) (string, error) {
		for {
			fmt.Fprint(out, question)
			if !lines.Scan() {
				return "", errors.Join(lines.Err(), errNotSetUp)
			}
			given := strings.TrimSpace(lines.Text())
			if given == "" {
				given = fallback
			}
			if err := valid(given); err != nil {
				fmt.Fprintf(out, "%v.\n", err)
				continue
			}
			return given, nil
		}
	}
	yesOrNo := func(given string) error {
		if !strings.Contains("yYnN", given) || len(given) != 1 {
			return errors.New("answer y or n")
		}
		return nil
	}

	fmt.Fprintf(out, "RAS will run on this machine, %s (Linux, %s).\n\n", s.name, runtime.GOARCH)
	self := s.tailnet(ctx)
	if self.name != "" {
		fmt.Fprintf(out, "It is on your tailnet as %s.\n", self.name)
		use, err := ask(fmt.Sprintf("RAS can stay private there, at https://%s. Use that? [Y/n] ", self.name), "y", yesOrNo)
		if err != nil {
			return a, err
		}
		if strings.EqualFold(use, "y") {
			a.address = "https://" + self.name
		}
		if a.address != "" && !self.certs {
			fmt.Fprint(out, "Your tailnet gives out no HTTPS certificates yet. Turn them on in Tailscale's admin console, on the DNS page, then press Enter. ")
			if !lines.Scan() {
				return a, errors.Join(lines.Err(), errNotSetUp)
			}
		}
	}
	if a.address == "" {
		var err error
		if a.address, err = ask("Which address will RAS have? Its name must point at this machine, such as https://ras.example.com: ", "", config.Secure); err != nil {
			return a, err
		}
		host := hostOf(a.address)
		if addrs, err := s.lookup(ctx, "ip", host); err != nil || len(addrs) == 0 {
			fmt.Fprintf(out, "  %s doesn't resolve yet. Point it at this machine, with 80 and 443 open, or no certificate can be had for it.\n", host)
		}
		_, err = os.Stat(filepath.Join(s.root, "etc/caddy/Caddyfile"))
		switch {
		case err == nil || s.listening(80) || s.listening(443):
			fmt.Fprintln(out, "  This machine already runs a web server, so RAS leaves it alone. At the end you'll get what to add to it.")
		case s.aptGet == nil:
			fmt.Fprintln(out, "  RAS can install Caddy only with apt, which this machine hasn't. At the end you'll get what to set up.")
		default:
			install, err := ask(fmt.Sprintf("Install Caddy to get RAS a certificate for %s? [Y/n] ", host), "y", yesOrNo)
			if err != nil {
				return a, err
			}
			a.caddy = strings.EqualFold(install, "y")
		}
	}

	gitlab, err := ask("\nWhere is your GitLab? Such as https://gitlab.example.com, or Enter if RAS takes no pipelines: ", "", func(given string) error {
		if given == "" {
			return nil
		}
		return config.Secure(given)
	})
	if err != nil {
		return a, err
	}
	a.gitlab = strings.TrimSuffix(gitlab, "/")
	if a.gitlab != "" {
		look := &surroundings{gitlab: a.gitlab, web: s.web, lookup: s.lookup}
		near := look.onTailnet(ctx, a.gitlab)
		c := look.keys(ctx, near)
		fmt.Fprintf(out, "  %s\n", c.Said)
		if near && hostOf(a.address) == self.name {
			fmt.Fprintf(out, "  GitLab is on your tailnet too. It refuses to fetch from tailnet addresses until you allow RAS: Admin, Settings, Network, Outbound requests, add %s and %s to the allowlist. `ras check` says when GitLab has reached RAS.\n", self.name, self.ip)
		}
		if c.State != isOK {
			fmt.Fprintf(out, "  %s\n", c.Fix)
			goOn, err := ask("Set RAS up anyway? `ras check` shows this until it is fixed. [Y/n] ", "y", yesOrNo)
			if err != nil {
				return a, err
			}
			if strings.EqualFold(goOn, "n") {
				return a, errNotSetUp
			}
		}
	}

	stages, err := ask("\nWhich stages does every release go through, in order? [staging,production] ", "staging,production", func(given string) error {
		for _, stage := range strings.Split(given, ",") {
			if !stageName.MatchString(stage) {
				return fmt.Errorf("%q can't be a stage's name; use lower-case letters, digits and dashes, with commas between", stage)
			}
		}
		return nil
	})
	if err != nil {
		return a, err
	}
	a.stages = strings.Split(stages, ",")
	a.name, err = ask("What should RAS call you? [admin] ", "admin", func(given string) error {
		if !personName.MatchString(given) {
			return fmt.Errorf("%q can't be a name here; use letters, digits, dots and dashes, with no spaces", given)
		}
		return nil
	})
	fmt.Fprintln(out)
	return a, err
}

// tailnetSelf is this machine on a tailnet: its name and address there,
// and whether the tailnet gives out HTTPS certificates. It is the zero
// value when the machine is on none.
type tailnetSelf struct {
	name, ip string
	certs    bool
}

// tailnet asks Tailscale who this machine is. A machine without Tailscale,
// or logged out of it, is on no tailnet.
func (s setup) tailnet(ctx context.Context) tailnetSelf {
	raw, err := s.tailscale(ctx, "status", "--json")
	if err != nil {
		return tailnetSelf{}
	}
	var status struct {
		BackendState string
		Self         struct {
			DNSName      string
			TailscaleIPs []string
		}
		CertDomains []string
	}
	if json.Unmarshal(raw, &status) != nil || status.BackendState != "Running" || status.Self.DNSName == "" {
		return tailnetSelf{}
	}
	self := tailnetSelf{name: strings.TrimSuffix(status.Self.DNSName, "."), certs: len(status.CertDomains) > 0}
	if len(status.Self.TailscaleIPs) > 0 {
		self.ip = status.Self.TailscaleIPs[0]
	}
	return self
}

// serveTailnet gives RAS HTTPS at this machine's tailnet name with
// `tailscale serve`, and waits for RAS to answer there. It never replaces
// what the machine already serves on 443. It returns what is still to do,
// or "" when RAS answers.
func (s setup) serveTailnet(ctx context.Context, self tailnetSelf, address string, out io.Writer) string {
	const serve = "On this machine: tailscale serve --bg 7300"
	if !self.certs {
		return "Turn on HTTPS certificates in Tailscale's admin console, on the DNS page. Then, " + strings.ToLower(serve[:1]) + serve[1:]
	}
	raw, err := s.tailscale(ctx, "serve", "status", "--json")
	var served struct {
		TCP map[string]struct{ TCPForward string }
		Web map[string]struct {
			Handlers map[string]struct{ Proxy string }
		}
	}
	if err == nil {
		err = json.Unmarshal(raw, &served)
	}
	if err != nil {
		return fmt.Sprintf("Tailscale couldn't say what this machine serves (%v). %s", err, serve)
	}
	if to := served.TCP["443"].TCPForward; to != "" {
		return fmt.Sprintf("This machine already forwards 443 to %s, so RAS left it alone. To serve RAS there instead: tailscale serve --bg 7300", to)
	}
	ours := false
	for host, web := range served.Web {
		for path, handler := range web.Handlers {
			if host == self.name+":443" && path == "/" && handler.Proxy == "http://127.0.0.1:7300" {
				ours = true
				continue
			}
			if strings.HasSuffix(host, ":443") {
				return fmt.Sprintf("This machine already serves %s%s on 443, to %s, so RAS left it alone. To serve RAS there instead: tailscale serve --bg 7300", host, path, handler.Proxy)
			}
		}
	}
	if !ours {
		fmt.Fprintln(out, "Setting up HTTPS with tailscale serve.")
		if _, err := s.tailscale(ctx, "serve", "--bg", "7300"); err != nil {
			return fmt.Sprintf("tailscale serve failed: %v. %s", err, serve)
		}
	}
	c := s.answering(ctx, &surroundings{public: address, web: s.web})
	if c.State != isOK {
		return c.Said + " " + c.Fix
	}
	fmt.Fprintln(out, c.Said)
	return ""
}

// serveCaddy installs Caddy, which gets RAS a certificate for its address
// and passes requests on to it, and waits for RAS to answer there. The
// interview offers it only where no web server runs, so the Caddyfile it
// writes replaces only the one its package came with. It returns what is
// still to do, or "" when RAS answers.
func (s setup) serveCaddy(ctx context.Context, address string, out io.Writer) string {
	fmt.Fprintln(out, "Installing Caddy to get a certificate.")
	// A fresh machine's package lists may be too old to find Caddy.
	err := s.aptGet(ctx, "update")
	if err == nil {
		err = s.aptGet(ctx, "install", "-y", "caddy")
	}
	if err == nil {
		err = s.write("etc/caddy/Caddyfile", 0o644, caddyfile(hostOf(address)))
	}
	if err == nil {
		err = s.systemctl(ctx, "reload", "caddy")
	}
	if err != nil {
		return fmt.Sprintf("Caddy couldn't be set up: %v. Put RAS behind TLS at %s yourself. %s", err, address, withCaddy(hostOf(address)))
	}
	c := s.answering(ctx, &surroundings{public: address, web: s.web})
	if c.State != isOK {
		return c.Said + " Caddy is installed; a certificate that can't be had almost always means DNS or port 80 is wrong: journalctl -u caddy -n 50"
	}
	fmt.Fprintln(out, c.Said)
	return ""
}

// caddyfile is the Caddyfile that gives RAS a certificate for host and
// passes requests on to it. Caddy wants the closing brace on a line of its
// own: on one line, the whole block is refused.
func caddyfile(host string) string {
	return host + " {\n\treverse_proxy 127.0.0.1:7300\n}\n"
}

// withCaddy says, in a sentence, what that Caddyfile is.
func withCaddy(host string) string {
	return fmt.Sprintf("With Caddy, /etc/caddy/Caddyfile is three lines: %s {, then reverse_proxy 127.0.0.1:7300, then }", host)
}

// answering waits for RAS to answer at its address, as it starts and its
// certificate is issued, for as long as the machine's patience. It returns
// the last HTTPS check.
func (s setup) answering(ctx context.Context, look *surroundings) server.Check {
	deadline := time.Now().Add(s.patience)
	for {
		c := look.https(ctx)
		if c.State == isOK || time.Now().After(deadline) {
			return c
		}
		select {
		case <-ctx.Done():
			return c
		case <-time.After(2 * time.Second):
		}
	}
}
