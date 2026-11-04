import type { Environment, Release, Service, Workload, WorkloadType } from "../api/contract";
import { isActive, needsYou, statusOf } from "../releases/release";
import type { StatusDotState } from "../ui/StatusDot";

export const workloadLabel: Record<WorkloadType, string> = {
  worker: "Worker",
  systemd: "systemd service",
};

/** One step of a service's path: an environment, or one ring of it, with the targets the service is placed on there. */
export type Stage = { environment: Environment; group: string | null; label: string; targetIds: string[] };

/** The service's path laid out as stages: each environment in order, split by ring. */
export function stagesOf(service: Service, environments: Environment[]): Stage[] {
  return service.path.flatMap((name) => {
    const environment = environments.find((e) => e.name === name);
    if (!environment) return [];
    const placed = new Set(service.placement.find((p) => p.environment === name)?.targetIds);
    return environment.groups.map((g) => ({
      environment,
      group: environment.groups.length > 1 ? g.name : null,
      label: environment.groups.length > 1 ? `${name} · ${g.name}` : name,
      targetIds: g.targetIds.filter((id) => placed.has(id)),
    }));
  });
}

/**
 * Where a version runs now, as one phrase. An environment it covers fully is
 * named once ("staging, production"); otherwise its rings are ("production · ring-1").
 */
export function reach(tag: string, stages: Stage[], workloads: Workload[]): string | null {
  const runsHere = (s: Stage) => workloads.some((w) => s.targetIds.includes(w.targetId) && w.stable.tag === tag);
  const parts: string[] = [];
  for (const name of new Set(stages.map((s) => s.environment.name))) {
    const placed = stages.filter((s) => s.environment.name === name && s.targetIds.length > 0);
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
