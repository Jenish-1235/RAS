# 0001: Targets

Status: accepted · 2026-11-04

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

## Decisions

| # | Decision | Why |
| --- | --- | --- |
| T1 | v0 kinds: **Kubernetes**, **bare metal / VMs**, **Cloudflare Workers** | Three very different shapes (a cluster API, host agents, a SaaS API) prove the driver contract. ECS, Lambda, Cloud Run, Azure Container Apps and Nomad come next as new drivers. |
| T2 | Kubernetes and bare metal are reached **only through `ras-agent`**, installed in the cluster (Helm) or on each host (systemd or Docker) | The agent connects out to RAS, so RAS never stores cluster or host credentials, firewalled targets work, and the driver runs next to the workload. |
| T3 | Cloudflare uses a **scoped API token**; RAS calls the Cloudflare API directly | There is no host to run an agent on. The token is the narrowest credential Cloudflare offers. |
| T4 | Targets are **connected through the dashboard or `ras targets connect`** and recorded in RAS | Connecting is a live handshake (join token, agent connects, checks run), which a static file can't express. Environments, release paths and policies live in Git (`ras.yaml`, `release.ras.yaml`). |
| T5 | Install commands are **generated with a one-time join token** | A person copies one command, the CLI runs it, or an agent runs it through the `ras-connect-target` skill. |

## Connecting a target

The same four stages for every kind, so there is one connect flow:

1. **Choose the kind.**
2. **Give access.** Kubernetes and bare metal: RAS creates a join token (valid for one hour) and prints the install command. Cloudflare: paste the account ID and a token with *Workers Scripts: Edit* and *Account Settings: Read*.
3. **Verify.** RAS runs checks and shows each as it completes: agent connected, permissions, driver present (Argo Rollouts version, hosts registered), traffic routing.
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

A target carries its kind, a location written for people, structured labels, its status and the reason when it isn't ready, the checks the driver last ran (each with result, detail and an exact fix when it failed), its capabilities, its agent, and the actions the caller may take (verify, pause, resume, disconnect). The driver interface (`pkg/driver`) gets `Check()` and `Capabilities()` returning exactly these shapes, so the dashboard defines the API it needs.
