# Install the server

RAS runs on one Linux machine (amd64 or arm64, with systemd). Everything else calls it: you, GitLab, its runners and every machine RAS releases to. So the one real decision is how they reach it over HTTPS.

```mermaid
flowchart TD
  start{Is your GitLab on<br/>a Tailscale tailnet?}
  start -- yes --> ts[Put RAS's machine on the tailnet too.<br/>tailscale serve gives it HTTPS<br/>at https://machine.tailnet.ts.net]
  start -- no --> pub[Give RAS a hostname whose DNS<br/>points at its machine, with 80 and 443 open.<br/>Caddy gets the certificate]
  ts --> init[ras init]
  pub --> init
```

A tailnet keeps RAS off the internet: only what your tailnet's access rules allow can reach it. RAS never accepts plain `http://`, for itself or for GitLab, because machines run what RAS hands them as root.

## 1. Put `ras` on the machine

As root on the machine RAS will run on:

```sh
curl -fsSL https://ras.devcat.site/install.sh | sh
```

## 2. Start RAS

```sh
ras init -url https://ras.example.com \
  -gitlab https://gitlab.example.com \
  -stages staging,production \
  -name alice \
  -token-file /root/ras-token
```

- `-url` is the address everything will reach RAS at: the tailnet name or the hostname from above.
- `-gitlab` is your GitLab, so its pipelines can prove which project and branch they run for.
- `-stages` is the path every release takes, in order. Each stage is a group of machines.
- `-name` is you, the first person who may act. Your token is written to `-token-file`, readable only by root; without it the token is shown once on screen. RAS keeps only its hash.

It writes `/etc/ras/ras.json`, starts RAS as the `ras` service listening on `127.0.0.1:7300`, and refuses to run a second time on the same machine. If RAS can't start, it takes its settings and token file away again, so you can fix the problem and rerun it.

RAS hands machines and pipelines the `ras` program for its own kind of CPU. If your stage machines or runners are the other kind, put that build beside it:

```sh
arch=arm64   # the kind they are
cd /var/lib/ras-server/cli
curl -fsSL https://ras.devcat.site/dl/ras-linux-$arch -o ras-linux-$arch && chmod 755 ras-linux-$arch
curl -fsSL https://ras.devcat.site/dl/SHA256SUMS | grep " ras-linux-$arch$" >> SHA256SUMS
```

## 3. Put it behind HTTPS

**On a tailnet:** in Tailscale's admin console, turn on MagicDNS and HTTPS certificates. Then, on RAS's machine:

```sh
tailscale serve --bg 7300
```

Its address is `https://<machine>.<tailnet>.ts.net`. Your tailnet's access rules must let GitLab, its runners and every stage machine reach it on 443. `ras init`'s closing steps mention Caddy either way; on a tailnet you don't need it.

**With a public hostname:** install Caddy (`apt-get install -y caddy`), make `/etc/caddy/Caddyfile` these three lines, and reload it (`systemctl reload caddy`). Caddy refuses the block written on one line.

```
ras.example.com {
	reverse_proxy 127.0.0.1:7300
}
```

When Caddy can't get a certificate, the cause is almost always DNS or port 80 (`journalctl -u caddy -n 50`).

Either way, this must answer `{"ok":true}` from your own computer:

```sh
curl -fsS https://ras.example.com/healthz
```

## 4. Take your token home

From your own computer, so the token passes through nothing that keeps output:

```sh
ssh <ras machine> sudo cat /root/ras-token > ~/.ras-token && chmod 600 ~/.ras-token
ssh <ras machine> sudo rm /root/ras-token
export RAS_URL=https://ras.example.com RAS_TOKEN="$(cat ~/.ras-token)"
```

Open `RAS_URL` in a browser and paste the token: that is RAS's screen. It is part of the program and fetches nothing from outside.

## 5. Add the machines

Each machine RAS releases to needs Docker and a login to your registry, so it can pull what your pipelines build. A GitLab deploy token with `read_registry` is enough:

```sh
apt-get install -y docker.io
docker login <registry> -u <deploy token user> --password-stdin < <file holding the token>
```

Then, from your own computer, one machine at a time:

```sh
ras host add -target staging -name staging-1
```

It prints one line. Run it as root on that machine. It works once, for 15 minutes. It fetches the `ras` program from RAS (the machine needs no `install.sh`), makes the machine's own token there, registers only the token's hash, and starts the `ras-agent` service. The machine appears on RAS's screen under its stage within a minute; if not, read `journalctl -u ras-agent -n 50` on it.

RAS publishes every service on its own port on all of a machine's addresses, so let in only 80 and 443 from outside.

Next: [prepare GitLab](prepare-gitlab.md), then attach a repository with `ras attach` in a checkout of it.
