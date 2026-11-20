# Install the server

RAS runs on one Linux machine (amd64 or arm64, with systemd). Everything else calls it: you, GitLab, its runners and every machine RAS releases to. So the one real decision is how they reach it over HTTPS.

```mermaid
flowchart TD
  start{Is RAS's machine on<br/>a Tailscale tailnet?}
  start -- yes --> ts[ras init offers its tailnet name<br/>and runs tailscale serve:<br/>https://machine.tailnet.ts.net]
  start -- no --> pub[You give RAS a hostname whose DNS<br/>points at its machine, with 80 and 443 open.<br/>ras init offers to install Caddy]
```

A tailnet keeps RAS off the internet: only what your tailnet's access rules allow can reach it. On a tailnet, turn on MagicDNS and HTTPS certificates in Tailscale's admin console first. RAS never accepts plain `http://`, for itself or for GitLab, because machines run what RAS hands them as root.

## 1. Put `ras` on the machine

```sh
curl -fsSL https://ras.devcat.site/install.sh | sudo sh
```

## 2. Run `ras init`

```sh
sudo ras init
```

It finds out what it can and asks the rest, one line at a time. Enter takes the answer in brackets. On a tailnet it goes like this:

```
RAS will run on this machine, ras-1 (Linux, arm64).

It is on your tailnet as ras-1.tail1234.ts.net.
RAS can stay private there, at https://ras-1.tail1234.ts.net. Use that? [Y/n]

Where is your GitLab? Such as https://gitlab.example.com, or Enter if RAS takes no pipelines: https://gitlab.tail1234.ts.net
  GitLab answers at https://gitlab.tail1234.ts.net and publishes the keys its pipelines prove themselves with.
  GitLab is on your tailnet too. It refuses to fetch from tailnet addresses until you allow RAS: …

Which stages does every release go through, in order? [staging,production]
What should RAS call you? [admin] alice

RAS is running on this machine and listens on 127.0.0.1:7300.
Setting up HTTPS with tailscale serve.
RAS answers at https://ras-1.tail1234.ts.net.
```

- **RAS's address** is what everything will reach it at. Off a tailnet, you type a hostname whose DNS points at this machine. If the machine has apt and runs no web server, `ras init` offers to install Caddy, which gets the certificate.
- **GitLab** is where your pipelines run. RAS checks that it answers, and that its pipelines will be able to prove which project they run for.
- **The stages** are the path every release takes, in order. Each is a group of machines.
- **Your name** is the first person who may act.

Nothing changes on the machine until the last answer. Then `ras init` writes `/etc/ras/ras.json`, starts RAS as the `ras` service, sets up HTTPS, and waits until RAS answers there. It shows your token once (RAS keeps only its hash) and ends with the address to open. If RAS can't start, it takes its settings away again, so you can fix the problem and rerun it.

With flags it asks nothing, for scripts and agents: `ras init -url https://ras.example.com -gitlab https://gitlab.example.com -stages staging,production -name alice -token-file /root/ras-token`. `-token-file` writes the token to a file only root can read, instead of the screen.

RAS hands machines and pipelines the `ras` program for its own kind of CPU. If your stage machines or runners are the other kind, put that build beside it:

```sh
arch=arm64   # the kind they are
cd /var/lib/ras-server/cli
curl -fsSL https://ras.devcat.site/dl/ras-linux-$arch -o ras-linux-$arch && chmod 755 ras-linux-$arch
curl -fsSL https://ras.devcat.site/dl/SHA256SUMS | grep " ras-linux-$arch$" >> SHA256SUMS
```

## 3. If HTTPS isn't done yet

When `ras init` couldn't finish HTTPS, the first of its next steps says what is left, and RAS keeps running meanwhile:

- **HTTPS certificates are off on your tailnet:** turn them on in Tailscale's admin console (DNS page), then run `tailscale serve --bg 7300`.
- **The machine already serves something on 443:** `ras init` left it alone. Add RAS to that web server, sending requests to `127.0.0.1:7300`.
- **You set up the web server yourself:** with Caddy, make `/etc/caddy/Caddyfile` these three lines and reload it (`systemctl reload caddy`). Caddy refuses the block written on one line.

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

If `ras init` showed the token on screen instead, save it in `~/.ras-token` yourself, readable only by you (`chmod 600`). Open `RAS_URL` in a browser and paste the token: that is RAS's screen. It is part of the program and fetches nothing from outside. Until RAS has everything it needs, the screen opens with what is left, and `ras check` prints the same list.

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

Next: [prepare GitLab](prepare-gitlab.md), then attach a repository with `ras attach` in a checkout of it. `ras check` says what is still left at any point.
