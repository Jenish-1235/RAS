---
name: set-up-ras
description: Install RAS on a team's own machine, put it behind TLS, add the machines it releases to and hand over to attaching repositories. Use when asked to set up, install or deploy RAS itself, before any other RAS skill can be used.
---

# Setting up RAS

Setting RAS up gives one machine the power to change production on others. You do it in the person's own terminal, with their access, because RAS doesn't exist yet to grant you anything. That is the only time you act as the person. Once RAS runs, you reach it only with an agent token and a grant, like every other agent.

So you change a machine only after the person has said which machine and agreed to the step. Never guess an address, a stage or a machine.

## What you need from the person

Ask for all of it before you change anything:

- **The RAS machine.** A Linux machine with systemd that you can run commands on as root, over SSH or in a terminal on it. Ports 80 and 443 must be reachable from the internet, or from wherever the machines and GitLab are, so it can get a certificate and be called.
- **Its address.** A hostname whose DNS already points at that machine, such as `ras.example.com`. RAS refuses `http://`.
- **The GitLab.** Its HTTPS address. It needs its container registry on, and a runner whose jobs can run `docker` (the Docker executor with the host's Docker socket, as the build jobs use `docker:29-cli`).
- **The stages, in order.** For example `staging,production`. Each stage is a group of machines.
- **The machines of each stage.** Linux with systemd, Docker installed if services run as containers, and able to reach RAS's address over HTTPS. RAS never connects to them; they call RAS.

## Steps

1. **Check before touching anything.** Tell the person what each check found.
   - `dig +short <hostname>` matches the RAS machine's public address.
   - On the RAS machine: `uname -m` (`x86_64` is `amd64`, `aarch64` is `arm64`), `systemctl --version`, and that nothing already listens on 80, 443 or 7300 (`ss -ltn`).
   - `/etc/ras/ras.json` doesn't exist. If it does, RAS was set up there before: stop and ask.
   - `curl -fsS <gitlab>/users/sign_in -o /dev/null` answers.
2. **Put the program on the RAS machine.** Use the `ras-linux-<arch>` the project publishes for the version the person wants, or build it in a checkout of RAS with `make cli` and copy `dist/ras-linux-<arch>` across. Check it against its line in `SHA256SUMS`, then install it as `/usr/local/bin/ras`, mode 755.
3. **Start RAS.** On the RAS machine, as root:

   ```sh
   ras init -url https://<hostname> -gitlab https://<gitlab> -stages <stages> -name <the person's name> -token-file /root/ras-token
   ```

   Always pass `-token-file`. Without it the person's token is printed, and it would be in your transcript. Never `cat` the file.
4. **Put RAS behind TLS.** RAS listens on `127.0.0.1:7300` only.
   - If the machine already runs a web server the person uses, ask them how they want RAS added to it.
   - Otherwise install Caddy from the system's packages (`apt-get install -y caddy` on Debian or Ubuntu) and make `/etc/caddy/Caddyfile` exactly this one block, then `systemctl reload caddy`:

     ```
     <hostname> {
       reverse_proxy 127.0.0.1:7300
     }
     ```

   - Wait until `curl -fsS https://<hostname>/healthz` answers. If it doesn't within two minutes, read `journalctl -u caddy -n 50`: a certificate that can't be had almost always means DNS or port 80 is wrong. Tell the person; don't work around it with `http://` or a self-signed certificate.
5. **Give the person their token, without reading it.** Ask where they keep secrets on the machine you run on. Copy the file there so that it never passes through your output, for example:

   ```sh
   ssh root@<ras machine> cat /root/ras-token > ~/.config/ras/token && chmod 600 ~/.config/ras/token
   ```

   From then on run RAS commands with `RAS_URL=https://<hostname> RAS_TOKEN="$(cat ~/.config/ras/token)" ras ...` inside the command. Never echo it, and never put it in a file in a repository. Tell the person that `/root/ras-token` on the RAS machine can be deleted once they have their copy.
6. **Add the machines,** one at a time, with the person's agreement for each:
   - `ras host add -target <stage> -name <name>` prints one line. Run it at once on that machine, as root. Its code works once and only for 15 minutes, so don't keep it or show it again.
   - The machine makes its own token and sends RAS only its hash. RAS never holds a machine's credential.
   - Check it joined: in `GET https://<hostname>/api/state`, read with the person's token inside the command, the machine is in `targets[].hosts[]` under its stage with `online: true`. If it doesn't within a minute, read `journalctl -u ras-agent -n 50` on the machine.
7. **Attach the repositories.** For each repository the person names, follow the `attach-a-repository` skill. Attaching happens in a checkout and needs the person's own `GITLAB_TOKEN`; it is never sent to RAS.
8. **Report.** Use the `read-the-platform` skill and tell the person: RAS's address, each stage and its machines and whether each is online, the repositories attached, and that their token is at the path they chose. Mention anything you skipped or that failed.

## Rules

- Ask before every step that changes a machine: installing, writing a file, starting a service, joining a machine.
- A token never reaches your output: not the person's, not a machine's, not GitLab's. Read secrets only inside the command that uses them.
- Never weaken what RAS refuses. It refuses `http://` addresses because machines pipe its join script into a root shell. If a check fails, fix the cause or stop and say what is wrong.
- If a step fails halfway, say exactly what was changed and what was not. `ras init` takes its own settings and token file away when RAS can't start, so it can be run again; Caddy and the program are left in place.
- Don't create grants for yourself or another agent. A person makes grants on the running RAS.
