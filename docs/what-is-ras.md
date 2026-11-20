# What RAS is

Most teams have nobody whose job is the release. Shipping is a pipeline someone copied once, a deploy script, and a held breath. RAS is the release done the way a careful platform engineer would set it up, from day one: in stages, watched, on the record, and taken back when it is worse.

It is one program, `ras`, that plays three parts:

- **The server.** One per team, on a Linux machine. It keeps every release, decides when one moves on, and keeps a ledger of everything that happened.
- **The agent.** On each machine RAS releases to. It calls the server, runs what it is told, and reports how it went. The server never connects to a machine and holds no machine's credentials.
- **The command line.** On your own computer: read a repository, attach it, see what is moving.

## Who talks to whom

```mermaid
flowchart LR
  dev[Developer<br/>push to main] --> gitlab[GitLab]
  gitlab -- fetches the pipeline --> ras[RAS server]
  runner[GitLab runner] -- checks, builds, hands over the image --> ras
  gitlab --> runner
  ras -- told what to run --> agentS[Agent on a<br/>staging machine]
  ras --> agentP[Agent on a<br/>production machine]
  agentS -. calls in .-> ras
  agentP -. calls in .-> ras
  person[Person or AI agent] -- screen, CLI, MCP --> ras
```

Arrows point the way a request goes. Machines call RAS; RAS never calls them.

## What happens to a push

```mermaid
flowchart LR
  push[Push to main] --> checks[Checks<br/>lint, tests]
  checks --> build[Build the image<br/>once, pinned by digest]
  build --> staging[Staging]
  staging --> canary[Canary<br/>a share of machines]
  canary --> approve{A person approves,<br/>if the stage asks}
  approve --> prod[Production<br/>10% → 50% → 100%<br/>of its machines]
  canary -- worse than before --> back[Taken back<br/>by itself]
  prod -- worse than before --> back
```

- **No pipeline to write.** RAS reads the repository and drafts a `ras.yaml` per service: how it is built, what is checked, where it listens. A person reviews it like code. From then on RAS writes each run's pipeline from those files.
- **Each stage is watched.** A new version's error rate and p95 latency are held against the version it replaces, at each step. Worse means it is taken back, with nobody woken. With too little to judge, RAS waits rather than pass the step. On machines today the numbers come from the agent's health probes, not from your users' requests.
- **Approval where you want it.** A stage can wait for a person. An agent can never approve, and acts only within a grant a person gave it.
- **Everything is on the record.** Every action, by a person, a pipeline or an agent, goes into a ledger where each entry carries the hash of the one before.

## What RAS releases to

- **Machines:** bare metal or VMs, running Docker containers. This is what RAS is built around, and what it has run on for real. Systemd units are tested but not yet run on real machines.
- **Cloudflare Workers**, run for real.
- **Kubernetes**, run on one k3s machine. Optional: RAS needs no cluster.

RAS works with GitLab and has been run with a self-hosted GitLab and its own runners, which need Docker. gitlab.com's shared runners and GitHub are not supported yet.

## What RAS is not

Not a hosted service: you run it. Not a replacement for your build tools, your registry or your machines: it uses what you have. Not finished: [the root README](../README.md#what-is-proven-and-what-isnt) says plainly what is proven and what isn't.
