# 0001: Targets

Status: accepted · 2026-11-04 · revised the same day: Kubernetes moved out of v0, target families added

A target is the most foundational object in RAS: a place that can run software, with one driver. Everything above it (environments, services, releases, deployments) stands on targets. This document fixes what a target is, which kinds v0 supports, and how one gets connected.

## The domain, bottom up

```
WHERE (set up once)              WHAT (every release)
Target                           Service ── repo + release path
  └─ Environment (later)         Version ── immutable build
                                 Release ── one version along the path
                                 Deployment ── one release on one target
            Workload ── what runs now: service × target → version
```

This document covers targets only. Environments, services and the rest get their own documents in that order.

## Target families

Targets are grouped by **how RAS controls them**, not by vendor. An EC2 VM is AWS but behaves like bare metal; Kubernetes runs in clouds and on-prem. Each family has one connection flow and one driver shape.

| Family | How RAS controls it | Who does the rollout | v0 | Later |
| --- | --- | --- | --- | --- |
| Platforms | The platform's API, with a scoped token | The platform; RAS asks it for the traffic split | Cloudflare (Workers) | Vercel, Netlify, Fly.io, Render |
| Hosts | ras-agent on each machine | RAS's agent: processes, health, host batches | Bare metal and VMs, including cloud VMs | |
| Cloud services | The cloud's API, with a scoped role | The cloud service, steered by RAS | | AWS ECS, AWS Lambda, Google Cloud Run, Azure Container Apps |
| Orchestrators | ras-agent inside the cluster | Argo Rollouts (or similar), steered by RAS | | Kubernetes (EKS, GKE, AKS, on-prem), Nomad |

## Decisions

| # | Decision | Why |
| --- | --- | --- |
| T1 | v0 kinds: **Cloudflare**, running Workers first (platforms), and **bare metal / VMs** (hosts). Kubernetes follows as the first orchestrator. | Cloudflare is the fastest path to a real release (pure API calls: Worker versions, gradual deployments, analytics for checks). Bare metal is underserved by modern progressive-delivery tools and is where ras-agent earns its place. Two opposite control models test the driver contract hard. |
| T2 | Hosts are reached **only through ras-agent**, installed with one command per host (systemd) | The agent connects out to RAS, so RAS stores no host credentials, firewalled hosts work, and the driver runs next to the workload. Every host that runs the same join command joins the same target. |
| T3 | Cloudflare uses a **scoped API token**; RAS calls the Cloudflare API directly | There is no host to run an agent on. The token is the narrowest credential Cloudflare offers. |
| T4 | Targets are **connected through the dashboard or `ras targets connect`** and recorded in RAS | Connecting is a live handshake (join token, agent connects, checks run), which a static file can't express. Environments, release paths and policies live in Git (`ras.yaml`, `release.ras.yaml`). |
| T5 | Install commands are **generated with a one-time join token** | A person copies one command, the CLI runs it, or an agent runs it through the `ras-connect-target` skill. |
| T6 | Every kind is shown **with its name next to its icon** | An icon alone is a guess for anyone new. |
| T7 | A target is **a place, not a workload type**. One kind is one driver over one rollout API; a target lists the workload types it can run, and each service picks one. Cloudflare is one kind running Workers (with their Durable Objects, Workflows and crons) and, next, Containers. AWS ECS and Lambda will be separate kinds. | Workers and Containers deploy through the same Workers API, so they share a driver. Durable Objects, Workflows and crons ship inside a Worker version and can't be released alone, so the driver reads them to decide what's safe (a Durable Object migration rules out a split canary) instead of treating them as workloads. ECS and Lambda roll out through different APIs. Capabilities move from per target to per workload type in the services design. |

## Connecting a target

The same four stages for every kind, so there is one connect flow:

1. **Choose the kind.**
2. **Give access.** Hosts: RAS creates a join token (valid for one hour) and prints the install command. Cloudflare: paste the account ID and a token with *Workers Scripts: Edit* and *Account Settings: Read*.
3. **Verify.** RAS runs checks and shows each as it completes: hosts connected and healthy, service manager, load balancer; or token scopes, account and gradual deployments for Cloudflare.
4. **Capabilities.** What the target can do, derived from the checks. The planner rejects strategies a target can't run.

## Target states

| State | Meaning | Releases |
| --- | --- | --- |
| Connecting | Join token issued, waiting for the agent | Skipped |
| Verifying | Agent connected, checks running | Skipped |
| Ready | Every check passed | Deploy here |
| Needs attention | A check failed; the API gives the reason and the exact fix | Skipped |
| Unreachable | The agent or API stopped answering | Skipped |
| Paused | A person paused releases here (maintenance, incident) | Skipped until resumed |

## What the API returns

A target carries its family and kind, a location written for people, structured labels, its status and the reason when it isn't ready, the checks the driver last ran (each with result, detail and an exact fix when it failed), its capabilities, its agent, and the actions the caller may take (verify, pause, resume, disconnect). The driver interface (`pkg/driver`) gets `Check()` and `Capabilities()` returning exactly these shapes, so the dashboard defines the API it needs.
