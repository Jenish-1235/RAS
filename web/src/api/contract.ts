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
/**
 * How RAS controls a target (design 0001). platform: the platform's API does the
 * rollout. hosts: ras-agent on each machine does it. cloud services and
 * orchestrators come later.
 */
export type TargetFamily = "platform" | "hosts";

/** What a target is. Each kind has its own driver; every surface treats them alike. */
export type TargetKind = "cloudflare" | "bare-metal";

/**
 * connecting: join token issued, waiting for the agent. verifying: checks running.
 * needs-attention: a check failed. paused: a person paused releases here.
 * Releases deploy only to ready targets.
 */
export type TargetStatus = "connecting" | "verifying" | "ready" | "needs-attention" | "unreachable" | "paused";

/** One verification the driver ran. A failed check carries the exact fix when there is one. */
export type TargetCheck = {
  name: string;
  result: "pass" | "warn" | "fail" | "pending";
  detail: string;
  fix: string | null;
};

/** A strategy the target can run, with a note when it runs in a limited way. */
export type TargetCapability = {
  strategy: Strategy;
  note: string | null;
};

export type TargetAction = "verify" | "pause" | "resume" | "disconnect";

/**
 * A place RAS deploys to: bare-metal hosts or VMs reached through ras-agent, or a
 * Cloudflare account reached through a scoped API token. Structured facts
 * (provider, site, ring) live in labels; location and driver are for people.
 */
export type Target = {
  id: string;
  /** Short name people use for it: "fra-dc1", "edge". */
  name: string;
  family: TargetFamily;
  kind: TargetKind;
  /** "Frankfurt DC1 · 8 hosts", "Cloudflare global network". */
  location: string;
  labels: Record<string, string>;
  status: TargetStatus;
  /** Why it can't take releases, in plain words. Null when ready. */
  statusReason: string | null;
  /** What does the work there: "systemd on 8 hosts", "Workers gradual deployments". */
  driver: string;
  /** Null for Cloudflare, which has no agent. */
  agent: { version: string; connectedAt: string } | null;
  checks: TargetCheck[];
  capabilities: TargetCapability[];
  /** The workload types it can run (decision T7): Cloudflare runs Workers, hosts run systemd services. */
  runs: WorkloadType[];
  lastSeenAt: string | null;
  /** Decided by the API for the caller. */
  availableActions: TargetAction[];
};

/** What the person gives when connecting a target. Cloudflare needs its credentials up front. */
export type ConnectTargetRequest =
  | { kind: "bare-metal"; name: string; location: string }
  | { kind: "cloudflare"; name: string; location: string; accountId: string; apiToken: string };

/** The new target and, for agent targets, the commands that install the agent with its one-time join token. */
export type ConnectTargetResponse = {
  target: Target;
  install: { label: string; command: string }[];
  /** When the join token stops working. Null for Cloudflare. */
  tokenExpiresAt: string | null;
};

/**
 * What a person sets on an environment: its targets and its rules. Creating
 * and editing send the whole spec; the API decides what applies at once.
 */
export type EnvironmentSpec = {
  /** Rings or regions, in order. An environment with one group shows no group names. */
  groups: { name: string; targetIds: string[] }[];
  /** Environments a version must have succeeded in before it may enter this one. */
  requires: string[];
  approval: { by: string[] } | null;
  freezeWindows: FreezeWindow[];
};

/**
 * Targets that serve the same audience at the same risk, and the rules for
 * releasing there. People and agents create and edit environments through the
 * API. A change that tightens the rules applies at once; one that loosens them
 * waits for a second person, and agents can never loosen them. The API lists
 * environments in promotion order.
 */
export type Environment = EnvironmentSpec & {
  name: string;
  /** Releases can enter an open environment. Targets that need attention are skipped either way. */
  status: "open" | "frozen";
  freeze: EnvironmentFreeze | null;
  /** The next scheduled freeze, worked out by the API from the windows. */
  nextFreeze: { window: string; startsAt: string } | null;
  changedAt: string;
  changedBy: Actor;
  /** At most one change waits at a time; a new loosening edit is refused until it's settled. */
  pendingChange: EnvironmentChange | null;
  availableActions: ("edit" | "delete" | "freeze" | "unfreeze")[];
};

/** A weekly window when releases can't enter, in the environment's own time zone: "Fri 18:00" to "Mon 08:00". */
export type FreezeWindow = { name: string; from: string; to: string; zone: string };

/** Why an environment is frozen: a scheduled window, or a person who froze it from the dashboard. */
export type EnvironmentFreeze =
  | { kind: "window"; window: string; until: string }
  | { kind: "manual"; reason: string; until: string | null; by: Actor; at: string };

/** What a person gives when freezing an environment. A null until lasts until someone unfreezes it. */
export type FreezeEnvironmentRequest = { reason: string; until: string | null };

export type CreateEnvironmentRequest = EnvironmentSpec & { name: string };

/** A change that loosens the rules, waiting for a second person. Actions are decided for the caller. */
export type EnvironmentChange = {
  id: string;
  kind: "update" | "delete";
  /** What loosens, in words: "Removes the weekend freeze". */
  loosens: string[];
  /** The spec it would apply; null for a delete. */
  proposed: EnvironmentSpec | null;
  requestedBy: Actor;
  requestedAt: string;
  availableActions: ("approve" | "reject" | "withdraw")[];
};

/** The result of an edit or delete: applied at once, or waiting as a change. */
export type EnvironmentChangeResult = { environment: Environment | null; pendingChange: EnvironmentChange | null };

/** One change to an environment, newest first in its history. */
export type EnvironmentHistoryRecord = {
  id: string;
  at: string;
  by: Actor;
  summary: string;
  /** Set when the change loosened the rules and someone else approved it. */
  approvedBy: Actor | null;
};

/** What a service runs as. It decides which targets can run it. Containers come with Cloudflare Containers. */
export type WorkloadType = "worker" | "systemd";

/**
 * A thing you ship: one deployable unit from one place in a repo, defined by
 * the release.ras.yaml there. Where it runs (its placement) is live state set
 * through the API, so people, scripts and agents can place it; every change is
 * recorded.
 */
export type Service = {
  /** From release.ras.yaml: "checkout-api". */
  id: string;
  runs: WorkloadType;
  owner: string | null;
  repo: { name: string; url: string; path: string };
  /** How RAS hears about changes: GitLab webhooks, or CI running ras sync. */
  connection: "gitlab" | "ci";
  /** The release.ras.yaml RAS last applied. Null until the first sync. */
  sync: { file: string; commit: string; fileUrl: string; at: string; by: Actor } | null;
  /** A newer file RAS refused, and why. RAS keeps using the last good one. */
  rejected: { commit: string; at: string; reason: string } | null;
  /** push: a release starts when CI pushes a version from main. manual (the default): a person, the CLI or an agent starts it. */
  releaseOn: "push" | "manual";
  /** The release path as written in release.ras.yaml: environments in order, with optional rollout, checks and gates. */
  path: PathEntry[];
  /** The path as RAS will run it, worked out by the API: one stage per ring, defaults filled in, environment rules added as gates. */
  stages: PlannedStage[];
  /** The targets it runs on, per environment on its path. */
  placement: { environment: string; targetIds: string[] }[];
  status: "waiting-for-sync" | "ready";
  availableActions: "place"[];
};

/**
 * How a version lands on the targets of one stage. Hosts roll in batches or
 * canary by host count; a Worker canaries by traffic share or switches at once.
 */
export type RolloutSpec =
  | { strategy: "rolling"; batchPercent: number }
  | { strategy: "canary"; steps: number[]; holdSeconds: number }
  | { strategy: "blue-green" };

/** A health signal watched during a rollout. Failing it rolls the stage back and stops the release. */
export type CheckSpec = {
  name: string;
  /** Who measures it: the driver (Cloudflare analytics, ras-agent health checks) or a connected Prometheus. */
  source: "cloudflare" | "ras-agent" | "prometheus";
  /** The limit as written: "< 1%", "< +20% vs stable", "< 300ms". */
  limit: string;
  query: string | null;
};

/** What must pass after a stage before the next one starts. Tests run as a job in your CI. */
export type GateSpec =
  | { kind: "soak"; seconds: number }
  | { kind: "tests"; job: string }
  | { kind: "approval"; by: string[] };

/** One environment on a service's path, as release.ras.yaml writes it. */
export type PathEntry = { environment: string; rollout: RolloutSpec | null; checks: CheckSpec[]; gates: GateSpec[] };

/** A gate as planned: from the path, or added by the environment's rules, which the path can't remove. */
export type PlannedGate = (GateSpec | { kind: "requires"; environments: string[] }) & { from: "path" | "environment" };

/** One stage of the planned path: a ring, or an environment with one ring. Its targets roll out in parallel. */
export type PlannedStage = {
  environment: string;
  group: string | null;
  rollout: RolloutSpec;
  /** default: the workload type's default, since the path didn't set one. */
  rolloutFrom: "path" | "default";
  checks: CheckSpec[];
  /** What must pass before this stage starts. */
  gatesBefore: PlannedGate[];
};

/**
 * One build of a service, as CI pushed it: a tag people use, and the exact bits
 * behind it. Versions never change: pushing a known tag with other bits is
 * refused. RAS stores no files; the driver fetches the artifact and checks its
 * digest before anything runs.
 */
export type ServiceVersion = {
  serviceId: string;
  tag: string;
  /** An archive for a systemd service, a Worker bundle for a Worker. */
  artifact: { kind: "archive" | "worker-bundle"; url: string; digest: string; sizeBytes: number };
  commit: { sha: string; message: string; url: string };
  /** The CI run that built it. */
  builtBy: { name: string; url: string };
  pushedAt: string;
  /** Targets it runs on now, as the stable version or one rolling out. Worked out by the API. */
  runningOn: string[];
  /** Releases of this version, newest first. */
  releaseIds: string[];
};

/** A Git host RAS reads from, with a read-only token. RAS never writes to repos. */
export type GitConnection = { id: string; provider: "gitlab"; url: string; account: string; scopes: string[]; connectedAt: string };

/** A repo the connection can see, and whether it already has a release.ras.yaml at its root. */
export type GitRepo = { name: string; url: string; releaseFile: { path: string; service: string; runs: WorkloadType } | null };

/** What release.ras.yaml says about a service, for one that doesn't have the file yet. */
export type ServiceDraft = { id: string; runs: WorkloadType; owner: string | null; path: string[] };

/**
 * Adding a service. From GitLab with a release.ras.yaml already in the repo, it
 * syncs at once; otherwise RAS returns the file to commit (and for CI, the job
 * and a one-time token) and waits for the first sync.
 */
export type AddServiceRequest =
  | { connection: "gitlab"; repo: string; path: string; draft: ServiceDraft | null }
  | { connection: "ci"; repoUrl: string; path: string; draft: ServiceDraft };

export type AddServiceResponse = {
  service: Service;
  setup: { file: string; ciJob: string | null; token: string | null; tokenExpiresAt: string | null } | null;
};

export type WorkloadState = "steady" | "progressing" | "paused" | "aborted" | "unknown";

/** One service running on one target: a cell of "what's live where". */
export type Workload = {
  serviceId: string;
  targetId: string;
  state: WorkloadState;
  stable: Version;
  /** The version being rolled out here, if any. Weight 0 after an abort. */
  candidate: { version: Version; weight: number; releaseId: string } | null;
};

/** Who started a release, and why: CI pushing a version from main (on-push), a person, or an agent with its stated reason. */
export type ReleaseTrigger =
  | { kind: "push"; by: Actor; commit: string }
  | { kind: "person"; by: Actor }
  | { kind: "agent"; by: Actor; reason: string };

/**
 * A soak or a canary hold counts as progressing: time is passing and nobody needs to act.
 * paused: someone holds it at its current step. superseded: a newer version took over.
 */
export type ReleaseStatus = "planned" | "progressing" | "waiting-for-approval" | "paused" | "completed" | "rolled-back" | "superseded";

/**
 * Something the caller may do to a release right now. Rolling back is always
 * offered while a release is under way, even in a freeze. skip-wait ends a soak
 * or canary hold early; only people get it, with a reason. Checks, tests and
 * approvals are never skipped.
 */
export type ReleaseAction = "approve" | "pause" | "resume" | "skip-wait" | "rollback";

/** One version of one service moving through its stages, in order. */
export type Release = {
  id: string;
  serviceId: string;
  version: Version;
  replaces: Version;
  trigger: ReleaseTrigger;
  status: ReleaseStatus;
  /** Set when a newer release of the same service took over this one. */
  supersededBy: string | null;
  stages: ReleaseStage[];
  /** Decided by the API for the caller, so no surface works out permissions itself. */
  availableActions: ReleaseAction[];
  startedAt: string;
  finishedAt: string | null;
};

/** skipped: no target there can run the service, or it isn't placed there. halted: an earlier stage rolled back. */
export type StageStatus = "pending" | "progressing" | "completed" | "rolled-back" | "halted" | "skipped";

/** One stage of the release's path (design 0004). Its gates must pass before it starts; its targets roll out in parallel. */
export type ReleaseStage = {
  /** "staging", "production · ring-1". */
  name: string;
  environment: string;
  group: string | null;
  status: StageStatus;
  gates: Gate[];
  rollouts: StageRollout[];
};

/** rolling moves host batches on bare metal; weights are the share of hosts. */
export type Strategy = "canary" | "blue-green" | "rolling";

/** The release's progress on one target: one deployment (design 0007). Targets in the same stage progress in parallel. */
export type StageRollout = {
  targetId: string;
  strategy: Strategy;
  status: StageStatus;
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

/** A gate as it runs. from: the service's path, or the environment's own rules, which the path can't remove. */
export type Gate =
  | { kind: "soak"; name: string; status: GateStatus; from: "path"; seconds: number; elapsedSeconds: number; skipped: { by: Actor; reason: string } | null }
  | { kind: "tests"; name: string; status: GateStatus; from: "path"; job: string; runUrl: string | null }
  | { kind: "requires"; name: string; status: GateStatus; from: "environment"; environments: string[] }
  | { kind: "approval"; name: string; status: GateStatus; from: "path" | "environment"; approvers: string; approvedBy: Actor | null };

/** What a person gives when ending a wait early. */
export type SkipWaitRequest = { reason: string };

export type ReleaseEventType =
  | "release.planned"
  | "stage.started"
  | "step.applied"
  | "step.promoted"
  | "gate.evaluated"
  | "gate.approved"
  | "wait.skipped"
  | "release.paused"
  | "release.resumed"
  | "release.superseded"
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
