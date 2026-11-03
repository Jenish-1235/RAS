/**
 * The RAS API contract, written by hand while the dashboard is a prototype.
 *
 * Every type is a domain resource, not a screen: the CLI and the MCP tools
 * will return these same shapes. Once they settle they become API v1 in api/,
 * and generated types replace this file.
 *
 * Times are RFC 3339 strings. Durations are whole seconds. Weights are the
 * percent of traffic on the new version.
 */

/** Who did something. Agents act through the same API as people and pipelines. */
export type Actor = {
  kind: "person" | "agent" | "pipeline" | "system";
  id: string;
  name: string;
};

/** A container image, pinned by digest so every wave runs exactly the same bits. */
export type Version = {
  tag: string;
  digest: string;
};

/**
 * How a release reaches a workload. In push mode RAS sets the image on the
 * Rollout. In GitOps mode Git declares the version and RAS only decides when
 * each wave's Argo CD application syncs it.
 */
export type ReleaseMode = "push" | "gitops";

export type Provider = "aws" | "gcp" | "azure" | "on-prem";

export type TargetReadiness =
  | { status: "ready" }
  | { status: "argo-rollouts-missing" }
  | { status: "unreachable"; reason: string };

/** A place RAS deploys to. In v0 every target is a Kubernetes cluster running Argo Rollouts. */
export type Target = {
  id: string;
  /** Short name people use for it: "eu-west-1", "internal". */
  name: string;
  kind: "kubernetes";
  provider: Provider;
  region: string;
  zone: string | null;
  labels: Record<string, string>;
  readiness: TargetReadiness;
  /** How RAS reaches the cluster: its own service account, or a kubeconfig held as a secret. */
  connection: "in-cluster" | "kubeconfig";
  /** Null when Argo Rollouts isn't installed. */
  argoRolloutsVersion: string | null;
  lastSeenAt: string;
};

/** A deployable unit with its own release.ras.yaml. */
export type Service = {
  id: string;
  repo: string;
};

export type WorkloadState = "steady" | "progressing" | "paused" | "aborted" | "unknown";

/** One service running on one target: a cell of "what's live where". */
export type Workload = {
  serviceId: string;
  targetId: string;
  mode: ReleaseMode;
  rollout: { namespace: string; name: string };
  state: WorkloadState;
  stable: Version;
  /** The version being rolled out here, if any. Weight 0 after an abort. */
  candidate: { version: Version; weight: number; releaseId: string } | null;
};

export type ReleaseTrigger =
  | { kind: "api"; actor: Actor }
  | { kind: "git"; commit: string; author: string };

/** A soak counts as progressing: time is passing and nobody needs to act. */
export type ReleaseStatus =
  | "planned"
  | "progressing"
  | "waiting-for-approval"
  | "completed"
  | "rolled-back"
  /** GitOps only: traffic is back on stable, but Git still declares the new version. */
  | "revert-needed";

/** Something the caller may do to a release right now. */
export type ReleaseAction = "approve" | "pause" | "rollback";

/** One version of one service moving through its waves, in order. */
export type Release = {
  id: string;
  serviceId: string;
  version: Version;
  replaces: Version;
  mode: ReleaseMode;
  trigger: ReleaseTrigger;
  status: ReleaseStatus;
  waves: Wave[];
  /** Decided by the API for the caller, so no surface works out permissions itself. */
  availableActions: ReleaseAction[];
  startedAt: string;
  finishedAt: string | null;
};

export type WaveStatus = "pending" | "progressing" | "completed" | "rolled-back" | "halted";

/** An ordered group of targets. Every gate must pass before the wave starts. */
export type Wave = {
  name: string;
  status: WaveStatus;
  gates: Gate[];
  rollouts: WaveRollout[];
};

export type Strategy = "canary" | "blue-green";

/** The release's progress on one target. Targets in the same wave progress in parallel. */
export type WaveRollout = {
  targetId: string;
  strategy: Strategy;
  status: WaveStatus;
  steps: Step[];
};

export type StepStatus = "pending" | "active" | "passed" | "failed";

/**
 * A traffic weight, held, then checked. A canary has one step per weight.
 * Blue-green has two: preview at 0%, then switch at 100%.
 */
export type Step = {
  weight: number;
  holdSeconds: number;
  status: StepStatus;
  checks: Check[];
};

export type CheckLimit =
  | { kind: "max"; value: number }
  | { kind: "max-increase"; percent: number };

/** One measurement of the new version against its limit, with the stable version for comparison. */
export type Check = {
  name: string;
  unit: string;
  stable: number | null;
  candidate: number | null;
  limit: CheckLimit;
  result: "pending" | "pass" | "fail";
};

export type GateStatus = "pending" | "evaluating" | "waiting-for-approval" | "passed" | "failed";

export type Gate =
  | { kind: "soak"; name: string; status: GateStatus; seconds: number; elapsedSeconds: number }
  | { kind: "metric"; name: string; status: GateStatus; checks: Check[] }
  | {
      kind: "approval";
      name: string;
      status: GateStatus;
      approvers: string;
      approvedBy: Actor | null;
    };

export type ReleaseEventType =
  | "release.planned"
  | "wave.started"
  | "step.applied"
  | "step.promoted"
  | "gate.evaluated"
  | "gate.approved"
  | "release.rolled_back"
  | "release.completed";

/** One entry in the ledger. Every change to a release produces exactly one. */
export type ReleaseEvent = {
  id: string;
  releaseId: string;
  at: string;
  type: ReleaseEventType;
  actor: Actor;
  summary: string;
};

/** The workspace the dashboard is looking at. */
export type Workspace = {
  name: string;
  environment: string;
  /** Set while every agent is frozen. Agents can still read; they can't change anything. */
  agentsFrozen: { by: Actor; at: string } | null;
  /** Decided by the API for the caller, so no surface works out permissions itself. */
  availableActions: ("freeze" | "unfreeze")[];
};

/** What a grant lets an agent do. Rolling back and narrowing a release never need a grant. */
export type GrantAction = "plan" | "release" | "promote" | "approve" | "pause";

/** A permission boundary a person gave an agent. Policy checks every agent action against its grants. */
export type Grant = {
  id: string;
  /** Service ids, or every service. */
  services: string[] | "all";
  /** The waves this grant reaches, in release order. */
  waves: string[];
  actions: GrantAction[];
  /** The highest traffic weight the agent may set on its own. */
  maxWeight: number;
  /** When the agent may act, in plain words, or null for any time. */
  window: string | null;
  grantedBy: Actor;
  grantedAt: string;
  expiresAt: string | null;
};

/** An agent identity that acts through RAS. */
export type Agent = {
  id: string;
  name: string;
  /** What the agent runs on, as it reported when it connected. */
  runtime: string;
  /** The team responsible for what the agent does. */
  owner: string;
  status: "active" | "paused";
  grants: Grant[];
  lastActiveAt: string | null;
  /** Decided by the API for the caller, so no surface works out permissions itself. */
  availableActions: ("pause" | "resume")[];
};

/**
 * One thing an agent did or tried, with what the decision rested on. The skill
 * digest pins the exact playbook version, because agents' skills change over time.
 */
export type AgentActionRecord = {
  id: string;
  /** The agent that acted, as an Actor of kind "agent". */
  agent: Actor;
  at: string;
  releaseId: string | null;
  action: GrantAction | "rollback";
  outcome: "allowed" | "denied";
  summary: string;
  /** Why policy refused it, in plain words. Null when allowed. */
  deniedReason: string | null;
  skill: { name: string; digest: string };
  model: string;
};
