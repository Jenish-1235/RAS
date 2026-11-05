import type { Actor, Check, Gate, Release, ReleaseStage, Step, StepStatus, StageRollout, StageStatus, Strategy } from "../contract";
import { dev, pipeline, priya, releaseAgent, sam } from "./actors";
import { at } from "./clock";
import * as v from "./versions";

// Checks carry the names the services' paths watch (release.ras.yaml), each with its own baseline.
function check(name: string, unit: string, stable: number | null, candidate: number | null, limit: Check["limit"], result: Check["result"]): Check {
  return { name, unit, stable, candidate, limit, result };
}
const max = (value: number): Check["limit"] => ({ kind: "max", value });
const increase = (percent: number): Check["limit"] => ({ kind: "max-increase", percent });

const checkoutHealthy = [check("HTTP 5xx rate", "%", 0.29, 0.31, max(1), "pass"), check("p95 latency", "ms", 310, 322, increase(20), "pass")];
const webHealthy = [check("HTTP 5xx rate", "%", 0.11, 0.12, max(1), "pass")];
const webPending = [check("HTTP 5xx rate", "%", 0.11, 0.12, max(1), "pending")];
const searchHealthy = [check("search p99 latency", "ms", 240, 246, max(300), "pass")];
const searchFailed = [check("search p99 latency", "ms", 240, 412, max(300), "fail")];
const paymentsHealthy = [check("HTTP 5xx rate", "%", 0.05, 0.05, max(0.5), "pass"), check("payment failures", "%", 0.08, 0.09, max(0.2), "pass")];
const edgeHealthy = [check("error rate", "%", 0.02, 0.02, max(0.5), "pass"), check("CPU time p99", "ms", 18, 19, max(50), "pass")];

function step(weight: number, holdSeconds: number, status: StepStatus, checks: Check[] = []): Step {
  return { weight, holdSeconds, status, checks };
}

function rollout(targetId: string, strategy: Strategy, status: StageStatus, steps: Step[]): StageRollout {
  return { targetId, strategy, status, steps };
}

function stage(environment: string, group: string | null, status: StageStatus, gates: Gate[], rollouts: StageRollout[]): ReleaseStage {
  return { name: group ? `${environment} · ${group}` : environment, environment, group, status, gates, rollouts };
}

const done = (weights: number[], hold: number, checks: Check[] = []) => weights.map((w) => step(w, hold, "passed", checks));
const pending = (weights: number[], hold: number) => weights.map((w) => step(w, hold, "pending"));
/** Staging rolls a quarter of the hosts at a time, the systemd default. */
const rolling = [25, 50, 75, 100];

/** Production's own rules, which every service's first production stage waits for. */
function productionRules(status: Gate["status"], approvedBy: Actor | null): Gate[] {
  return [
    { kind: "requires", name: "after staging", status: "passed", from: "environment", environments: ["staging"] },
    { kind: "approval", name: "release managers", status, from: "environment", approvers: "release-managers", approvedBy },
  ];
}

export const releases: Release[] = [
  {
    id: "r-0143",
    serviceId: "web-frontend",
    version: v.web4120,
    replaces: v.web4113,
    trigger: { kind: "push", by: pipeline, commit: "3f8e1aa" },
    status: "progressing",
    supersededBy: null,
    availableActions: ["pause", "skip-wait", "rollback"],
    startedAt: at("2026-11-03T09:58:00Z"),
    finishedAt: null,
    stages: [
      stage("staging", null, "completed", [], [rollout("metal/lab", "rolling", "completed", done(rolling, 60, webHealthy))]),
      stage(
        "production",
        "ring-1",
        "progressing",
        [
          { kind: "tests", name: "e2e", status: "passed", from: "path", job: "e2e", runUrl: "https://github.com/acme/web-frontend/actions/runs/9231190112" },
          ...productionRules("passed", priya),
        ],
        [rollout("metal/fra-dc1", "canary", "progressing", [step(25, 900, "passed", webHealthy), step(50, 900, "active", webPending), step(100, 900, "pending")])],
      ),
      stage("production", "ring-2", "pending", [], [
        rollout("metal/iad-dc1", "canary", "pending", pending([25, 50, 100], 900)),
        rollout("metal/sin-vms", "canary", "pending", pending([25, 50, 100], 900)),
        rollout("metal/syd-vms", "canary", "pending", pending([25, 50, 100], 900)),
      ]),
    ],
  },
  {
    id: "r-0142",
    serviceId: "checkout-api",
    version: v.checkout230,
    replaces: v.checkout221,
    trigger: { kind: "person", by: sam },
    status: "waiting-for-approval",
    supersededBy: null,
    availableActions: ["approve", "pause", "rollback"],
    startedAt: at("2026-11-03T07:40:00Z"),
    finishedAt: null,
    stages: [
      stage("staging", null, "completed", [], [rollout("metal/lab", "rolling", "completed", done(rolling, 60, checkoutHealthy))]),
      stage(
        "production",
        "ring-1",
        "completed",
        [
          { kind: "tests", name: "smoke-tests", status: "passed", from: "path", job: "smoke-tests", runUrl: "https://gitlab.acme.internal/acme/checkout-api/-/jobs/912044" },
          ...productionRules("passed", priya),
        ],
        [
          rollout("metal/fra-dc1", "canary", "completed", done([10, 50, 100], 600, checkoutHealthy)),
          rollout("metal/ams-dc1", "canary", "completed", done([10, 50, 100], 600, checkoutHealthy)),
        ],
      ),
      stage(
        "production",
        "ring-2",
        "pending",
        [
          { kind: "soak", name: "soak 1 h", status: "passed", from: "path", seconds: 3600, elapsedSeconds: 3600, skipped: null },
          { kind: "approval", name: "release managers", status: "waiting-for-approval", from: "path", approvers: "release-managers", approvedBy: null },
        ],
        [
          rollout("metal/iad-dc1", "canary", "pending", pending([10, 50, 100], 600)),
          rollout("metal/sin-vms", "canary", "pending", pending([10, 50, 100], 600)),
          rollout("metal/lon-vms", "canary", "pending", pending([10, 50, 100], 600)),
        ],
      ),
    ],
  },
  {
    id: "r-0139",
    serviceId: "search-api",
    version: v.search1140,
    replaces: v.search1134,
    trigger: { kind: "agent", by: releaseAgent, reason: "1.14.0 passed staging overnight; the search team asked for it in production before the EU morning peak." },
    status: "rolled-back",
    supersededBy: null,
    availableActions: [],
    startedAt: at("2026-11-03T07:05:00Z"),
    finishedAt: at("2026-11-03T09:20:00Z"),
    stages: [
      stage("staging", null, "completed", [], [rollout("metal/lab", "rolling", "completed", done(rolling, 60, searchHealthy))]),
      stage("production", "ring-1", "rolled-back", productionRules("passed", priya), [
        rollout("metal/fra-dc1", "canary", "rolled-back", [step(5, 900, "passed", searchHealthy), step(25, 900, "failed", searchFailed), step(100, 900, "pending")]),
        rollout("metal/ams-dc1", "canary", "rolled-back", [step(5, 900, "passed", searchHealthy), step(25, 900, "failed", searchFailed), step(100, 900, "pending")]),
      ]),
      stage(
        "production",
        "ring-2",
        "halted",
        [{ kind: "soak", name: "soak 30 min", status: "pending", from: "path", seconds: 1800, elapsedSeconds: 0, skipped: null }],
        [
          rollout("metal/iad-dc1", "canary", "halted", pending([5, 25, 100], 900)),
          rollout("metal/sin-vms", "canary", "halted", pending([5, 25, 100], 900)),
        ],
      ),
    ],
  },
  {
    id: "r-0141",
    serviceId: "edge-router",
    version: v.edge340,
    replaces: v.edge332,
    trigger: { kind: "push", by: pipeline, commit: "5a6b7c8" },
    status: "completed",
    supersededBy: null,
    availableActions: [],
    startedAt: at("2026-11-03T05:30:00Z"),
    finishedAt: at("2026-11-03T06:52:00Z"),
    stages: [
      stage("staging", null, "completed", [], [rollout("cloudflare/edge-staging", "canary", "completed", done([10, 50, 100], 300, edgeHealthy))]),
      stage("production", "ring-1", "completed", productionRules("passed", priya), [
        rollout("cloudflare/edge", "canary", "completed", done([1, 10, 50, 100], 300, edgeHealthy)),
      ]),
      // ring-2 is all hosts, and a Worker runs only on Cloudflare.
      stage("production", "ring-2", "skipped", [], []),
    ],
  },
  {
    id: "r-0137",
    serviceId: "payments",
    version: v.payments582,
    replaces: v.payments581,
    trigger: { kind: "person", by: priya },
    status: "completed",
    supersededBy: null,
    availableActions: [],
    startedAt: at("2026-11-02T09:00:00Z"),
    finishedAt: at("2026-11-02T14:10:00Z"),
    stages: [
      stage("staging", null, "completed", [], [rollout("metal/lab", "rolling", "completed", done(rolling, 60, paymentsHealthy))]),
      stage(
        "production",
        "ring-1",
        "completed",
        [
          { kind: "tests", name: "payments-contract", status: "passed", from: "path", job: "payments-contract", runUrl: "https://gitlab.acme.internal/acme/payments/-/jobs/905512" },
          ...productionRules("passed", dev),
        ],
        [rollout("metal/fra-dc1", "canary", "completed", done([10, 25, 50, 100], 900, paymentsHealthy))],
      ),
      stage(
        "production",
        "ring-2",
        "completed",
        [
          { kind: "soak", name: "soak 1 h", status: "passed", from: "path", seconds: 3600, elapsedSeconds: 2460, skipped: { by: priya, reason: "Provider incident window closes at noon; ring-1 was clean for 40 minutes." } },
          { kind: "approval", name: "payments leads", status: "passed", from: "path", approvers: "payments-leads", approvedBy: dev },
        ],
        ["metal/iad-dc1", "metal/sin-vms", "metal/lon-vms", "metal/syd-vms"].map((t) => rollout(t, "canary", "completed", done([10, 25, 50, 100], 900, paymentsHealthy))),
      ),
    ],
  },
];
