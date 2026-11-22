---
name: set-up-ras
description: Install RAS on a team's own Linux machine, put it behind HTTPS, prepare and add the machines it releases to, attach a repository and see its first release through. Use when asked to set up, install or deploy RAS itself, before any other RAS skill can be used.
---

# Setting up RAS

Setting RAS up gives one machine the power to change production on others. You do it in the person's own terminal, with their access, because RAS doesn't exist yet to grant you anything. Until the person gives you an agent token of your own, every RAS command here runs with the person's token: you act as them, and RAS records each action under their name.

Work as an interview, in five parts: find out what you can, ask only what is left, agree one plan, carry it out, report. Never guess an address, a stage, a machine or a credential.

## 1. Find out, changing nothing

Ask the person only which machines you may look at and how you reach them (SSH, Tailscale SSH, a terminal). Then check, and keep what you find:

- On each machine: `uname -m` (`x86_64` is `amd64`, `aarch64` is `arm64`), `systemctl --version`, `docker version`, and `ss -ltn` (is anything on 80, 443 or 7300?). RAS runs only on Linux with systemd; a Mac is where the person drives it from.
- On the machine RAS may run on: does `/etc/ras/ras.json` exist (RAS was set up there before: stop and ask)? Is it on a tailnet (`tailscale status`), and what is its tailnet name (`tailscale status --json | grep -m1 '"DNSName"'`, without the trailing dot)?
- The GitLab: resolve its name (`dig +short <gitlab>`). An address from `100.64.0.0` to `100.127.255.255` means it is on a tailnet. Check it answers (`curl -s -o /dev/null -w '%{http_code}' https://<gitlab>/users/sign_in` gives 200) and that its registry is on (`https://<registry>/v2/` gives 401; the registry is `<gitlab host>:5050` unless the person says otherwise).

## 2. Ask only what is left

Ask a few questions at a time. With each, say why you ask and offer what you found as the likely answer. Skip any question you already have the answer to, and accept "I don't know": then say what you will do instead, or stop that part.

1. **Where RAS runs.** "RAS will run on <machine> (<arch>, <tailnet or not>). Right?"
2. **How it is reached.** RAS is called by GitLab (which fetches each project's pipeline from it), GitLab's runners, the machines it releases to and the person's browser.
   - If GitLab is on a tailnet and RAS's machine is too: "RAS can stay private at `https://<tailnet name>` with `tailscale serve`. Use that?"
   - Otherwise: "Which hostname will RAS have? Its DNS must point at <machine>, with ports 80 and 443 reachable by all of those."
3. **GitLab's runners.** "Do they use the Docker executor with the host's Docker socket? Which CPU type?" You can't see this without an admin token.
4. **Pulling images.** "Make a group deploy token with `read_registry` for the machines to pull images, put it in a file on each machine (or tell me where to), and tell me the path." Never ask for a token or password in the conversation; ask only where the file is.
5. **Stages and machines.** "Which stages, in order? Which machines are in each, and what should each be called?" (or RAS names them).
6. **The first repository.** "Which one first? Where is its checkout? Is your own GitLab token (api scope, Maintainer on the project) in your environment?" It is sent only to the GitLab RAS uses.
7. **How careful to be.** "Is anything here production? I'd start with the first stage only and have a person approve before production. Agreed?"

## 3. Agree one plan

Write the plan in a few lines: each machine and what you will install, write, start or join there, in order; the address RAS will have; the stages; the repository. Ask the person once to go ahead. If they change anything, show the plan again. After that, say what you are doing as you do each step, and stop to ask again only if something differs from the plan.

## 4. Carry it out, checking each step

1. **Install `ras`** on the RAS machine (`curl -fsSL https://ras.devcat.site/install.sh | sudo sh`) and on the person's own computer (the same, without `sudo`). It checks the build against `SHA256SUMS` and refuses one that doesn't match.
2. **Start RAS,** as root. If the person is at the machine's terminal themselves, they can run `sudo ras init -token-file /root/ras-token`: it asks them the same things line by line and sets up HTTPS itself. When you run it, always pass flags, so it asks nothing:
   ```sh
   ras init -url https://<address> -gitlab https://<gitlab> -stages <stages> -name <the person's name> -token-file /root/ras-token
   ```
   Always pass `-token-file`: without it the token is printed into your transcript. Never `cat` the file here. `ras init` offers machines and pipelines only its own CPU type; if a stage machine or the runner differs, add that build:
   ```sh
   curl -fsSL https://ras.devcat.site/dl/ras-linux-<arch> -o /var/lib/ras-server/cli/ras-linux-<arch>
   curl -fsSL https://ras.devcat.site/dl/SHA256SUMS | grep " ras-linux-<arch>$" >> /var/lib/ras-server/cli/SHA256SUMS
   ```
3. **Make sure RAS answers over HTTPS.** Read what `ras init` printed under "Next": while HTTPS isn't done, its first step says what is left.
   - On a tailnet, with `-url` the machine's tailnet name, `ras init` ran `tailscale serve --bg 7300` itself and waited for RAS to answer. If its first step says HTTPS certificates are off, or that something else already serves 443, tell the person and do what it says only with their yes. Ask the person to check that the tailnet's access rules let GitLab, its runners and the stage machines reach this machine on 443, and that GitLab's outbound-request settings allow it (Admin, Settings, Network, Outbound requests).
   - Otherwise `ras init` installed nothing. If the machine already runs a web server the person uses, ask how to add RAS to it. If not, install Caddy (`apt-get install -y caddy`), make `/etc/caddy/Caddyfile` exactly these three lines (Caddy refuses the block on one line), and `systemctl reload caddy`:
     ```
     <hostname> {
     	reverse_proxy 127.0.0.1:7300
     }
     ```
     A certificate that can't be had almost always means DNS or port 80 is wrong (`journalctl -u caddy -n 50`).
   - `curl -fsS https://<address>/healthz` must answer `{"ok":true}`. Never work around HTTPS with `http://` or a self-signed certificate.
4. **Give the person their token without reading it,** over a channel that keeps no output:
   ```sh
   ssh <ras machine> sudo cat /root/ras-token > ~/.ras-token && chmod 600 ~/.ras-token
   ```
   If you can reach the machine only through something that records output (SSM, a CI job, a web console), tell the person the token is now in that history too. Offer to delete `/root/ras-token` once they have it. From then on run `RAS_URL=https://<address> RAS_TOKEN="$(cat ~/.ras-token)" ras ...`, and read RAS with `curl -s -H "Authorization: Bearer $(cat ~/.ras-token)" https://<address>/api/state`. Never echo the token.
5. **Prepare and add each stage machine,** one at a time:
   - Docker if missing: `apt-get install -y docker.io`.
   - Log it in to the registry, the deploy token read from its file inside the command: `docker login <registry> -u <user> --password-stdin < <file>`.
   - `ras host add -target <stage> -name <name>` prints a few lines with one `curl ... | sudo sh -s -- <code>` line. Pass that line straight to the machine in the same command, without showing it. It works once, for 15 minutes.
   - It has joined when `ras check` no longer names its stage under Machines, or `/api/state` lists it in `targets[].hosts[]` under its stage with `online: true`. If not within a minute, read `journalctl -u ras-agent -n 50` on the machine.
6. **Attach the repository** with the `attach-a-repository` skill. You run it with the person's token and no terminal, so its questions go into the merge request; a person needs no grant. Then:
   - Put every secret `ras attach` lists, with the person, at the path it gives, on every machine of its stages. A release is refused where one is missing.
   - Start the first pipeline on the default branch (`POST https://<gitlab>/api/v4/projects/<id>/pipeline?ref=<branch>`, or Run pipeline in GitLab) and follow it until it passes.
   - A service whose manifest says `release: on-request` is built and waits; use the `release-on-request` skill if the person asks for its first release. Any other is released by itself.

If a step fails, stop. Say exactly what was changed and what was not, and what you think is wrong. `ras init` takes its own settings and token file away when RAS can't start, so it can be run again.

## 5. Report

Run `ras check` with the person's token: every line that isn't `ok` says what to do, and the person sees the same list on RAS's screen until everything is in place. From it and `/api/state` (or the `read-the-platform` skill once an MCP client is connected to `https://<address>/mcp` with a token as a bearer header), tell the person: RAS's address; each stage, its machines and whether each is online; the repository attached and its first release; where their token is; anything you skipped, left for them, or that failed. Say plainly that a first release goes to every machine of a stage at once with nothing to compare it with, and that a job after traffic, such as a smoke test, runs only after the hold.

## Rules

- Find out before you ask; ask before you change. Nothing changes on a machine before the person agrees to the plan.
- A token never reaches your output or the conversation: not the person's, not a machine's, not a registry's, not GitLab's. Ask only where a secret is, read it only inside the command that uses it.
- Never weaken what RAS refuses. It refuses `http://` because machines pipe its join script into a root shell.
- Don't create grants for yourself or another agent. A person makes grants on the running RAS.
