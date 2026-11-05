import type { CheckSpec, Environment, PlannedGate, PlannedStage, Release, RolloutSpec, Service, Workload, WorkloadType } from "../api/contract";
import { formatDuration } from "../lib/format";
import { isActive, needsYou, statusOf } from "../releases/release";
import type { StatusDotState } from "../ui/StatusDot";

export const workloadLabel: Record<WorkloadType, string> = {
  worker: "Worker",
  systemd: "systemd service",
};

/** One stage of a service's path as RAS plans it, with the targets the service is placed on there. */
export type Stage = PlannedStage & { env: Environment; label: string; targetIds: string[] };

/** The planned stages joined with the environments and the service's placement. */
export function stagesOf(service: Service, environments: Environment[]): Stage[] {
  return service.stages.flatMap((stage) => {
    const env = environments.find((e) => e.name === stage.environment);
    if (!env) return [];
    const placed = new Set(service.placement.find((p) => p.environment === stage.environment)?.targetIds);
    const group = env.groups.find((g) => g.name === (stage.group ?? env.name)) ?? env.groups[0];
    return [{ ...stage, env, label: stage.group ? `${stage.environment} · ${stage.group}` : stage.environment, targetIds: (group?.targetIds ?? []).filter((id) => placed.has(id)) }];
  });
}

/** "Canary 10 → 50 → 100%, 10 min at each step", "Rolling, 25% of hosts at a time", "Blue-green, all at once". */
export function rolloutText(rollout: RolloutSpec): string {
  switch (rollout.strategy) {
    case "rolling":
      return `Rolling, ${rollout.batchPercent}% of hosts at a time`;
    case "canary":
      return `Canary ${rollout.steps.join(" → ")}%, ${formatDuration(rollout.holdSeconds)} at each step`;
    case "blue-green":
      return "Blue-green, all at once";
  }
}

/** A gate as people read it: "Soak 1 h", "Tests: smoke-tests", "Approval from release-managers", "After staging". */
export function gateText(gate: PlannedGate): string {
  switch (gate.kind) {
    case "soak":
      return `Soak ${formatDuration(gate.seconds)}`;
    case "tests":
      return `Tests: ${gate.job}`;
    case "approval":
      return `Approval from ${gate.by.join(" or ")}`;
    case "requires":
      return `After ${gate.environments.join(" and ")}`;
  }
}

export const checkSource: Record<CheckSpec["source"], string> = {
  cloudflare: "Cloudflare",
  "ras-agent": "ras-agent",
  prometheus: "Prometheus",
};

/**
 * Where a version runs now, as one phrase. An environment it covers fully is
 * named once ("staging, production"); otherwise its rings are ("production · ring-1").
 */
export function reach(tag: string, stages: Stage[], workloads: Workload[]): string | null {
  const runsHere = (s: Stage) => workloads.some((w) => s.targetIds.includes(w.targetId) && w.stable.tag === tag);
  const parts: string[] = [];
  for (const name of new Set(stages.map((s) => s.environment))) {
    const placed = stages.filter((s) => s.environment === name && s.targetIds.length > 0);
    const hits = placed.filter(runsHere);
    if (hits.length === 0) continue;
    parts.push(hits.length === placed.length ? name : hits.map((s) => s.label).join(", "));
  }
  return parts.length > 0 ? parts.join(", ") : null;
}

/** Every version the service runs now or released lately, newest release first, then versions still running from before. */
export function versionsOf(service: Service, releases: Release[], workloads: Workload[]): { tag: string; release: Release | null }[] {
  const released = releases.filter((r) => r.serviceId === service.id);
  const placed = new Set(service.placement.flatMap((p) => p.targetIds));
  const running = workloads.filter((w) => w.serviceId === service.id && placed.has(w.targetId)).map((w) => w.stable.tag);
  const older = [...new Set(running)].filter((tag) => !released.some((r) => r.version.tag === tag));
  return [...released.map((r) => ({ tag: r.version.tag, release: r })), ...older.map((tag) => ({ tag, release: null }))];
}

/** The service's most recent release. Releases arrive newest first. */
export function latestRelease(service: Service, releases: Release[]): Release | undefined {
  return releases.find((r) => r.serviceId === service.id);
}

/** How a service reads in a list: waiting for its file, its release in flight, or steady. */
export function serviceStatus(service: Service, latest: Release | undefined): { state: StatusDotState; label: string } {
  if (service.status === "waiting-for-sync") return { state: "idle", label: "Waiting for first sync" };
  if (!latest) return { state: "idle", label: "Not released yet" };
  if (isActive(latest) || needsYou(latest)) {
    const status = statusOf(latest);
    return { state: status.state, label: status.label };
  }
  return { state: "success", label: "Steady" };
}
