// Command ras is the whole product in one binary: the engine, the API, the
// MCP endpoint for agents, the agent that runs on each host, and the
// command line that talks to them.
package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/Jenish-1235/ras/drivers/hosts"
	"github.com/Jenish-1235/ras/drivers/hosts/router"
	"github.com/Jenish-1235/ras/internal/config"
	"github.com/Jenish-1235/ras/internal/ledger"
)

const usage = `ras: release any system

Set it up
  ras init [-url URL -gitlab URL -stages staging,production -name NAME] [-token-file PATH]
                                once, as root, on the machine that will be the RAS server: writes
                                the settings, makes your token, starts the service and puts it
                                behind HTTPS; with no -url at a terminal it asks, line by line;
                                -token-file keeps the token in a root-only file instead of showing it
  ras host add -target STAGE [-name NAME]
                                prints one line to run on a machine, which makes it one RAS
                                releases to (needs RAS_URL and RAS_TOKEN)
  ras check                     what RAS still needs around it, each with what to do
                                (needs RAS_URL and RAS_TOKEN)

Run it by hand
  ras serve -config ras.json    the server
  ras token                     make a token and the hash to put in ras.json
  ras agent -dir /var/lib/ras   on each host of a hosts target (needs RAS_URL and RAS_AGENT_TOKEN)
  ras join URL CODE             what the line from 'ras host add' runs on the machine
  ras router                    on each machine, port 80 to the service a request's name leads to

In any repository: what its services are
  ras plan [-dir .]             lists the services it describes, each in a ras.yaml, and shows the
                                one RAS would write for a service that has none
  ras plan -write               writes those for you to review and commit; never replaces a file
  ras plan -pipeline gitlab     writes the pipeline the manifests describe (needs RAS_URL and a token)

Put a repository under RAS (needs RAS_URL, RAS_TOKEN and your own GITLAB_TOKEN)
  ras attach [-dir .] [-stages staging,canary]
                                tells RAS about each service the repository describes and makes the
                                project's pipeline RAS's; a repository that describes none gets a
                                merge request with a manifest RAS drafted for each service

In a pipeline (needs RAS_URL and RAS_TOKEN, or the job's RAS_ID_TOKEN): the whole release step
  ras release -service links [-dir .] [-tag 1.4.0] [-wait]
                                packs the build, hands it to RAS, and RAS releases it
  ras release -service links -image REGISTRY/links@sha256:DIGEST [-part migrate=IMAGE] [-wait]
                                for a service that runs as a container on hosts; a part is
                                another image built with it, such as its migration

Use it (needs RAS_TOKEN, and RAS_URL if not http://127.0.0.1:7300)
  ras status
  ras drill -service links [-reason "..."]         prove the path catches a broken build
  ras retire -service links -reason "..."          take a service down everywhere RAS released it
  ras version push -service links -tag 1.4.0 -ref ID [-commit SHA] [-drill]
                                for a build something else already uploaded
  ras adopt -service links -tag 1.3.0 [-ref ID]    record what already runs; deploys nothing
  ras release start -service links -version 1.4.0 [-reason "..."]
  ras release approve|pause|resume|rollback|skip-wait RELEASE [-reason "..."]
  ras rehearse -service links [-version 1.4.0]
  ras ledger verify FILE        check that no recorded event was changed
  ras ledger pull FILE          take a checked copy of a running RAS's whole ledger: the backup (needs RAS_URL and RAS_TOKEN)
`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "ras:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, out io.Writer) error {
	if len(args) == 0 {
		fmt.Fprint(out, usage)
		return nil
	}
	switch args[0] {
	case "serve":
		flags := flag.NewFlagSet("serve", flag.ContinueOnError)
		path := flags.String("config", "ras.json", "settings file")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		settings, err := config.Load(*path)
		if err != nil {
			return err
		}
		return serveFile(ctx, settings, out)
	case "token":
		return token(out)
	case "agent":
		return runAgent(ctx, args[1:], out)
	case "router":
		flags := flag.NewFlagSet("router", flag.ContinueOnError)
		routes := flags.String("routes", hosts.RoutesFile, "the routes the agent writes")
		listen := flags.String("listen", ":80", "where requests arrive")
		traffic := flags.String("traffic", hosts.TrafficFile, "where to write what the requests did over the last minute")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		r := router.New(*routes, slog.New(slog.NewTextHandler(out, nil)))
		r.Traffic = *traffic
		return r.Run(ctx, *listen)
	case "plan":
		return runPlan(ctx, args[1:], out)
	case "attach":
		return runAttach(ctx, args[1:], out)
	case "init":
		return runInit(ctx, args[1:], out)
	case "join":
		return runJoin(ctx, args[1:], out)
	case "ledger":
		if len(args) == 3 && args[1] == "pull" {
			settings, err := config.ClientFromEnv()
			if err != nil {
				return err
			}
			return client{settings, out}.pull(ctx, args[2])
		}
		if len(args) != 3 || args[1] != "verify" {
			return fmt.Errorf("usage: ras ledger verify FILE, or ras ledger pull FILE")
		}
		count, head, err := ledger.Check(args[2])
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "Intact: %d events, each one follows the one before it.\nLast event: %s\nKeep that hash somewhere else: it is the only way to tell that events were cut from the end.\n", count, head)
		return nil
	case "status", "check", "version", "release", "rehearse", "adopt", "drill", "retire", "host":
		settings, err := config.ClientFromEnv()
		if err != nil {
			return err
		}
		return client{settings, out}.run(ctx, args)
	case "help", "-h", "--help":
		fmt.Fprint(out, usage)
		return nil
	}
	return fmt.Errorf("unknown command %q; run `ras help`", args[0])
}

// token prints a new random token and the hash RAS stores for it.
func token(out io.Writer) error {
	secret, hash, err := newToken()
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "Token (give it to the actor, RAS never stores it):\n  %s\n\ntokenSha256 (put this in ras.json):\n  %s\n", secret, hash)
	return nil
}

func newToken() (secret, hash string, err error) {
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		return "", "", fmt.Errorf("make a token: %w", err)
	}
	secret = "ras_" + hex.EncodeToString(raw)
	sum := sha256.Sum256([]byte(secret))
	return secret, hex.EncodeToString(sum[:]), nil
}
