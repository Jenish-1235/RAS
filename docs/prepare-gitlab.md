# Prepare GitLab

RAS writes your pipelines, but GitLab and its runners run them. This page is what they need. Most of it is a few settings you set once.

## Who must reach whom

```mermaid
flowchart LR
  gitlab[GitLab] -- fetches the pipeline --> ras[RAS]
  ras -- reads GitLab's signing keys --> gitlab
  runner[Runner jobs] -- fetch ras, hand over builds --> ras
  runner -- push images --> registry[GitLab registry]
  machine[Stage machines] -- call in --> ras
  machine -- pull images,<br/>log in on 443 --> gitlab
  you[You] -- ras attach, the screen --> ras
  you -- ras attach --> gitlab
```

All of it is HTTPS. Allow each of these in your firewall or your tailnet's access rules. Nothing calls into a stage machine.

## The project

- **The container registry is on.** Builds are pushed to the project's own registry and released by digest.
- **The default branch is protected.** RAS takes builds only from a protected branch or tag. Other branches and merge requests are checked and built, never released.
- **You are a Maintainer**, with a personal access token with the `api` scope, for `ras attach`. Your token goes only to GitLab, never to RAS.

`ras attach` does the rest: it sets the project's CI/CD configuration file to RAS's address, so the project needs no `.gitlab-ci.yml`, and opens a merge request with a drafted `ras.yaml` for each service.

## The runners

RAS's jobs build images with the Docker command line against the runner machine's own Docker. So today a runner must use the Docker executor with the host's Docker socket mounted, in its `config.toml`:

```toml
[runners.docker]
  volumes = ["/var/run/docker.sock:/var/run/docker.sock", "/cache"]
```

A runner with no Docker can't build for RAS yet. That is planned.

Each build is for the CPU type of the runner that runs it. Keep your runners the same type as your stage machines, or the image won't run where it is released.

RAS doesn't clean up old builds yet, and image layers fill a runner's disk over time. Prune on a schedule on the runner machine, for example weekly with `docker builder prune -af --filter until=168h` and `docker image prune -af --filter until=168h`.

## When GitLab is on a tailnet

Four things trip every tailnet set-up. Set them before the first pipeline:

1. **Let GitLab fetch from RAS.** Tailnet addresses (100.64.0.0/10) count as local, and GitLab refuses to fetch a pipeline from one ("Requests to the shared address space are not allowed"). In Admin, Settings, Network, Outbound requests, add RAS's tailnet name and address to the allowlist. Leave the "Allow requests to the local network" boxes off: the allowlist is narrower.
2. **Let jobs resolve tailnet names.** Docker gives job containers the machine's DNS, not Tailscale's. Add the tailnet's resolver to the runner's `config.toml`; public names still resolve through it:
   ```toml
   [runners.docker]
     dns = ["100.100.100.100"]
   ```
3. **Let stage machines reach GitLab on 443, not only the registry's port.** A registry login asks GitLab's own address for a token (`/jwt/auth`) before it pulls.
4. **On a cluster, let pods resolve tailnet names too.** On k3s, forward the tailnet's domain to Tailscale's resolver, then restart CoreDNS (`kubectl -n kube-system rollout restart deploy/coredns`):
   ```yaml
   apiVersion: v1
   kind: ConfigMap
   metadata: { name: coredns-custom, namespace: kube-system }
   data:
     tailnet.server: |
       <tailnet>.ts.net:53 {
         forward . 100.100.100.100
       }
   ```

If you move GitLab to a new address later, change RAS's forge address in `/etc/ras/ras.json` at the same time and restart RAS: pipelines prove who they are with tokens GitLab signs under its own address, and RAS checks that address. The runners' `url` must follow it too.

Next: in a checkout of your repository, with `RAS_URL`, `RAS_TOKEN` and `GITLAB_TOKEN` set, run `ras attach`.
