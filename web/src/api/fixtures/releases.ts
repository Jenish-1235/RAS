import type { Check, Release, Step, StepStatus, Strategy, WaveRollout, WaveStatus } from "../contract";
import { pipeline, priya, releaseAgent } from "./actors";
import * as v from "./versions";
import { at } from "./clock";

function errorRate(stable: number, candidate: number | null, result: Check["result"]): Check {
  return { name: "5xx rate", unit: "%", stable, candidate, limit: { kind: "max", value: 1 }, result };
}

function latency(stable: number, candidate: number | null, result: Check["result"]): Check {
  return { name: "p99 latency", unit: "ms", stable, candidate, limit: { kind: "max-increase", percent: 20 }, result };
}

const healthy = [errorRate(0.29, 0.31, "pass"), latency(310, 322, "pass")];
// Each service has its own baseline, so evidence never reads as copied between releases.
const webHealthy = [errorRate(0.11, 0.12, "pass"), latency(180, 184, "pass")];
const searchHealthy = [errorRate(0.3, 0.33, "pass"), latency(240, 246, "pass")];
const edgeHealthy = [errorRate(0.02, 0.02, "pass"), latency(18, 19, "pass")];
const paymentsHealthy = [errorRate(0.05, 0.05, "pass"), latency(95, 98, "pass")];

function step(weight: number, holdSeconds: number, status: StepStatus, checks: Check[] = []): Step {
  return { weight, holdSeconds, status, checks };
}

function rollout(targetId: string, strategy: Strategy, status: WaveStatus, steps: Step[]): WaveRollout {
  return { targetId, strategy, status, steps };
}

const canaryDone = (hold: number) => [10, 50, 100].map((w) => step(w, hold, "passed", healthy));
const canaryPending = (hold: number) => [10, 50, 100].map((w) => step(w, hold, "pending"));
const blueGreenPending = [step(0, 600, "pending"), step(100, 0, "pending")];

export const releases: Release[] = [
  {
    id: "r-0143",
    serviceId: "web-frontend",
    version: v.web4120,
    replaces: v.web4113,
    mode: "push",
    trigger: { kind: "api", actor: releaseAgent },
    status: "progressing",
    availableActions: ["pause", "rollback"],
    startedAt: at("2026-11-03T09:58:00Z"),
    finishedAt: null,
    waves: [
      {
        name: "ring-0",
        status: "completed",
        gates: [],
        rollouts: [rollout("k8s/internal", "canary", "completed", canaryDone(600))],
      },
      {
        name: "ring-1",
        status: "progressing",
        gates: [{ kind: "metric", name: "ring-0 health", status: "passed", checks: webHealthy }],
        rollouts: [
          rollout("k8s/eu-west-1", "canary", "progressing", [
            step(10, 600, "passed", webHealthy),
            step(50, 600, "active", [errorRate(0.11, 0.12, "pending"), latency(180, 184, "pending")]),
            step(100, 600, "pending"),
          ]),
        ],
      },
      {
        name: "ring-2",
        status: "pending",
        gates: [{ kind: "approval", name: "release managers", status: "pending", approvers: "@release-managers", approvedBy: null }],
        rollouts: [
          rollout("k8s/us-east-1", "canary", "pending", canaryPending(600)),
          rollout("k8s/asia-south1", "canary", "pending", canaryPending(600)),
        ],
      },
    ],
  },
  {
    id: "r-0142",
    serviceId: "checkout-api",
    version: v.checkout230,
    replaces: v.checkout221,
    mode: "push",
    trigger: { kind: "api", actor: pipeline },
    status: "waiting-for-approval",
    availableActions: ["approve", "rollback"],
    startedAt: at("2026-11-03T07:40:00Z"),
    finishedAt: null,
    waves: [
      {
        name: "ring-0",
        status: "completed",
        gates: [],
        rollouts: [rollout("k8s/internal", "canary", "completed", canaryDone(600))],
      },
      {
        name: "ring-1",
        status: "completed",
        gates: [{ kind: "metric", name: "smoke + 5xx", status: "passed", checks: healthy }],
        rollouts: [
          rollout("k8s/eu-west-1", "canary", "completed", [5, 25, 100].map((w) => step(w, 1800, "passed", healthy))),
        ],
      },
      {
        name: "ring-2",
        status: "pending",
        gates: [
          { kind: "soak", name: "bake 1h", status: "passed", seconds: 3600, elapsedSeconds: 3600 },
          {
            kind: "approval",
            name: "release managers",
            status: "waiting-for-approval",
            approvers: "@release-managers",
            approvedBy: null,
          },
        ],
        rollouts: [
          rollout("k8s/us-east-1", "blue-green", "pending", blueGreenPending),
          rollout("k8s/asia-south1", "canary", "pending", canaryPending(600)),
        ],
      },
    ],
  },
  {
    id: "r-0139",
    serviceId: "search-api",
    version: v.search1140,
    replaces: v.search1134,
    mode: "gitops",
    trigger: { kind: "git", commit: "c9f1e2a", author: "sam.okafor" },
    status: "revert-needed",
    availableActions: [],
    startedAt: at("2026-11-03T07:05:00Z"),
    finishedAt: null,
    waves: [
      {
        name: "ring-0",
        status: "completed",
        gates: [],
        rollouts: [rollout("k8s/internal", "canary", "completed", canaryDone(600))],
      },
      {
        name: "ring-1",
        status: "rolled-back",
        gates: [{ kind: "metric", name: "ring-0 health", status: "passed", checks: searchHealthy }],
        rollouts: [
          rollout("k8s/eu-west-1", "canary", "rolled-back", [
            step(10, 600, "passed", searchHealthy),
            step(25, 600, "failed", [errorRate(0.3, 3.2, "fail"), latency(240, 251, "pass")]),
            step(100, 600, "pending"),
          ]),
        ],
      },
      {
        name: "ring-2",
        status: "halted",
        gates: [{ kind: "approval", name: "release managers", status: "pending", approvers: "@release-managers", approvedBy: null }],
        rollouts: [
          rollout("k8s/us-east-1", "canary", "halted", canaryPending(600)),
          rollout("k8s/asia-south1", "canary", "halted", canaryPending(600)),
        ],
      },
    ],
  },
  {
    id: "r-0141",
    serviceId: "edge-router",
    version: v.edge340,
    replaces: v.edge332,
    mode: "push",
    trigger: { kind: "api", actor: pipeline },
    status: "completed",
    availableActions: [],
    startedAt: at("2026-11-03T06:10:00Z"),
    finishedAt: at("2026-11-03T06:52:00Z"),
    waves: [
      {
        name: "ring-1",
        status: "completed",
        gates: [],
        rollouts: [
          rollout("cloudflare/edge", "canary", "completed", [10, 50, 100].map((w) => step(w, 600, "passed", edgeHealthy))),
        ],
      },
    ],
  },
  {
    id: "r-0137",
    serviceId: "payments",
    version: v.payments582,
    replaces: v.payments581,
    mode: "gitops",
    trigger: { kind: "git", commit: "4b7d0e9", author: "priya" },
    status: "completed",
    availableActions: [],
    startedAt: at("2026-11-02T09:00:00Z"),
    finishedAt: at("2026-11-02T14:10:00Z"),
    waves: [
      {
        name: "ring-0",
        status: "completed",
        gates: [],
        rollouts: [rollout("k8s/internal", "canary", "completed", canaryDone(600))],
      },
      {
        name: "ring-1",
        status: "completed",
        gates: [{ kind: "metric", name: "ring-0 health", status: "passed", checks: paymentsHealthy }],
        rollouts: [rollout("k8s/eu-west-1", "canary", "completed", canaryDone(1800))],
      },
      {
        name: "ring-2",
        status: "completed",
        gates: [
          { kind: "approval", name: "release managers", status: "passed", approvers: "@release-managers", approvedBy: priya },
        ],
        rollouts: [
          rollout("k8s/us-east-1", "canary", "completed", canaryDone(1800)),
          rollout("k8s/asia-south1", "canary", "completed", canaryDone(1800)),
          rollout("metal/fra-dc1", "rolling", "completed", [25, 50, 100].map((w) => step(w, 900, "passed", paymentsHealthy))),
        ],
      },
    ],
  },
];
