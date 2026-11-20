---
name: set-up-ras
description: Install RAS on a team's own Linux machine, put it behind HTTPS, prepare and add the machines it releases to, attach a repository and see its first release through. Use when asked to set up, install or deploy RAS itself, before any other RAS skill can be used.
---

# Setting up RAS

Setting RAS up gives one machine the power to change production on others. You do it in the person's own terminal, with their access, because RAS doesn't exist yet to grant you anything. Until the person gives you an agent token of your own, every RAS command here runs with the person's token: you act as them, and RAS records each action under their name.

So you change a machine only after the person has agreed to that step. Never guess an address, a stage, a machine or a credential.

## What you need from the person

Ask for all of it before you change anything:

- **The RAS machine.** Linux with systemd that you can run commands on as root (SSH, Tailscale SSH, or a terminal on it). RAS runs only on Linux; a Mac is where the person drives it from.
- **How the others reach it.** RAS is called by GitLab, its runners, the machines it releases to and the person's browser. Ask which applies:
  - **Everything is on one tailnet** (Tailscale), GitLab included: RAS stays private, at the machine's tailnet name, with `tailscale serve` for HTTPS.
  - **Otherwise:** a hostname whose DNS points at the machine, with ports 80 and 443 reachable by all of those, and Caddy for HTTPS.
- **The GitLab.** Its HTTPS address; its container registry's address (`<gitlab host>:5050` by default); a read-only pull credential for it (a group deploy token with `read_registry`), for the machines to pull images; and whether a runner uses the Docker executor with the host's Docker socket, and its CPU type (you can't see this without an admin token).
- **The stages, in order,** such as `staging,production`, and **the machines of each,** with what to call each one (or let RAS name them).
- **The repositories to attach,** a checkout of each, and the person's own GitLab token (api scope, Maintainer on the project) in their environment. It is sent only to the GitLab RAS uses.

## Steps

1. **Check before touching anything,** and tell the person what each check found.
   - On every machine (RAS's and each stage's): `uname -m` (`x86_64` is `amd64`, `aarch64` is `arm64`), `systemctl --version`. On each stage machine also `docker version`.
   - On the RAS machine: nothing already listens on 80, 443 or 7300 (`ss -ltn`), and `/etc/ras/ras.json` doesn't exist (if it does, RAS was set up there before: stop and ask).
   - Without a tailnet: `dig +short <hostname>` matches the machine's public address (`curl -s https://checkip.amazonaws.com` on it).
   - GitLab: `curl -s -o /dev/null -w '%{http_code}' https://<gitlab>/users/sign_in` gives 200, and `https://<registry>/v2/` gives 401 (the registry is on).
2. **Install `ras` on the RAS machine and on the person's own computer:**
   ```sh
   curl -fsSL https://ras.devcat.site/install.sh | sh        # as root on the RAS machine: sudo sh
   ```
   It picks the build for the machine, checks it against `SHA256SUMS`, and refuses one that doesn't match.
3. **Start RAS.** On the RAS machine, as root:
   ```sh
   ras init -url https://<address> -gitlab https://<gitlab> -stages <stages> -name <the person's name> -token-file /root/ras-token
   ```
   `<address>` is the tailnet name (`tailscale status --json | grep -m1 '"DNSName"'`, without the trailing dot) or the hostname. Always pass `-token-file`: without it the token is printed into your transcript. Never `cat` the file here.
   - `ras init` offers machines and pipelines only its own CPU type. If a stage machine or the runner differs, add that build:
     ```sh
     curl -fsSL https://ras.devcat.site/dl/ras-linux-<arch> -o /var/lib/ras-server/cli/ras-linux-<arch>
     curl -fsSL https://ras.devcat.site/dl/SHA256SUMS | grep " ras-linux-<arch>$" >> /var/lib/ras-server/cli/SHA256SUMS
     ```
4. **Put RAS behind HTTPS.** RAS listens on `127.0.0.1:7300` only and refuses `http://`.
   - **On a tailnet:** `tailscale serve --bg 7300`. The tailnet needs MagicDNS and HTTPS certificates on (an admin setting). Ask the person to check the tailnet's access rules let GitLab, its runners and the stage machines reach this machine on 443, and that GitLab's outbound-request settings allow it (Admin, Settings, Network, Outbound requests), since GitLab fetches each project's pipeline from RAS.
   - **Otherwise:** if the machine already runs a web server the person uses, ask how to add RAS to it. If not, install Caddy from the system's packages (`apt-get install -y caddy`), make `/etc/caddy/Caddyfile` exactly `<hostname> { reverse_proxy 127.0.0.1:7300 }`, and `systemctl reload caddy`. A certificate that can't be had almost always means DNS or port 80 is wrong (`journalctl -u caddy -n 50`).
   - Then `curl -fsS https://<address>/healthz` must answer `{"ok":true}`. Never work around HTTPS with `http://` or a self-signed certificate.
5. **Give the person their token, without reading it.** Copy the file over a channel that doesn't keep output, such as SSH, straight into a file:
   ```sh
   ssh <ras machine> sudo cat /root/ras-token > ~/.ras-token && chmod 600 ~/.ras-token
   ```
   If you can reach the machine only through something that records output (SSM, a CI job, a web console), tell the person the token is now in that history too. Offer to delete `/root/ras-token` once they have it. From then on run RAS commands with `RAS_URL=https://<address> RAS_TOKEN="$(cat ~/.ras-token)" ras ...` inside the command, and read RAS with `curl -s -H "Authorization: Bearer $(cat ~/.ras-token)" https://<address>/api/state`. Never echo the token.
6. **Prepare and add each stage machine,** one at a time, with the person's agreement:
   - If Docker is missing: `apt-get install -y docker.io`.
   - Log it in to the registry, the deploy token read from a file inside the command, never on the command line or in your output: `docker login <registry> -u <user> --password-stdin < <file>`.
   - `ras host add -target <stage> -name <name>` prints a few lines with one `curl ... | sudo sh -s -- <code>` line in them. Pass that line straight to the machine in the same command, without showing it. It works once, for 15 minutes.
   - Check it joined: in `/api/state`, `targets[].hosts[]` has it under its stage with `online: true`. If not within a minute, read `journalctl -u ras-agent -n 50` on the machine.
7. **Attach each repository** with the `attach-a-repository` skill. You run it with the person's token and no terminal, so the questions go into the merge request; a person needs no grant. Then:
   - Put every secret `ras attach` lists, with the person, on every machine of the stages it names, at the path it gives. A release is refused where one is missing.
   - Start the first pipeline on the default branch (`POST https://<gitlab>/api/v4/projects/<id>/pipeline?ref=<branch>`, or Run pipeline in GitLab) and follow it until it passes.
   - A service whose manifest says `release: on-request` is built and waits; use the `release-on-request` skill if the person asks for its first release. Any other is released by itself.
8. **Report.** From `/api/state` (or the `read-the-platform` skill, once an MCP client is connected to `https://<address>/mcp` with a token as a bearer header), tell the person: RAS's address; each stage, its machines and whether each is online; the repositories attached; where their token is; and anything you skipped or that failed. Say plainly that a first release goes to every machine of a stage at once, with nothing to compare it with, and that a job that runs after traffic, such as a smoke test, runs only after the hold.

## Rules

- Ask before every step that changes a machine: installing, writing a file, logging in, starting a service, joining.
- A token never reaches your output: not the person's, not a machine's, not a registry's, not GitLab's. Read secrets only inside the command that uses them.
- Never weaken what RAS refuses. It refuses `http://` because machines pipe its join script into a root shell. If a check fails, fix the cause or stop and say what is wrong.
- If a step fails halfway, say exactly what was changed and what was not. `ras init` takes its own settings and token file away when RAS can't start, so it can be run again.
- Don't create grants for yourself or another agent. A person makes grants on the running RAS.
