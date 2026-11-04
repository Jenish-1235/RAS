import type { Environment, Target, Workload } from "../api/contract";
import { formatDayAndClock } from "../lib/format";
import type { StatusDotState } from "../ui/StatusDot";

/**
 * Whether releases can enter, which is what people look for first. Frozen is a
 * choice, so it reads as idle rather than a warning. An open environment with a
 * target that needs attention is amber: releases still enter, but skip that target.
 */
export function environmentStatus(environment: Environment, attention: number): { state: StatusDotState; label: string } {
  if (environment.status === "frozen") return { state: "idle", label: "Frozen" };
  return { state: attention > 0 ? "warning" : "success", label: "Open" };
}

/** "until 9 Nov, 07:00 UTC", or "until someone unfreezes it". */
export function frozenUntil(environment: Environment): string {
  const until = environment.freeze?.until;
  return until ? `until ${formatDayAndClock(until)}` : "until someone unfreezes it";
}

/** The environment and group a target belongs to. A target is in at most one environment. */
export function placeOf(environments: Environment[], targetId: string): { environment: Environment; group: string | null } | null {
  for (const environment of environments) {
    const group = environment.groups.find((g) => g.targetIds.includes(targetId));
    if (group) return { environment, group: environment.groups.length > 1 ? group.name : null };
  }
  return null;
}

/** The environment's rules as sentences, in the order people check them. */
export function ruleSentences(environment: Environment): string[] {
  const rules = [
    environment.approval && `Needs approval from ${environment.approval.by.join(" or ")}.`,
    environment.requires.length > 0 && `Only takes versions that succeeded in ${environment.requires.join(" and ")}.`,
    ...environment.freezeWindows.map((w) => `${w.name}: ${w.from} to ${w.to}, ${w.zone}.`),
  ];
  return rules.filter((rule): rule is string => typeof rule === "string");
}

/** One service across the environment's groups: "2.3.0 in ring-1 · 2.2.1 in ring-2", or one version everywhere. */
export function versionsByGroup(environment: Environment, workloads: Workload[]): { serviceId: string; summary: string; rolling: string | null }[] {
  const services = new Map<string, { group: string; workload: Workload }[]>();
  for (const group of environment.groups) {
    for (const workload of workloads.filter((w) => group.targetIds.includes(w.targetId))) {
      services.set(workload.serviceId, [...(services.get(workload.serviceId) ?? []), { group: group.name, workload }]);
    }
  }

  return [...services].map(([serviceId, cells]) => {
    const tagsByGroup = environment.groups
      .map((g) => ({ group: g.name, tags: [...new Set(cells.filter((c) => c.group === g.name).map((c) => c.workload.stable.tag))] }))
      .filter((g) => g.tags.length > 0);
    const allTags = new Set(tagsByGroup.flatMap((g) => g.tags));
    const summary =
      allTags.size === 1 ? [...allTags][0] : tagsByGroup.map((g) => `${g.tags.join(", ")} in ${g.group}`).join(" · ");
    const candidate = cells.find((c) => c.workload.candidate && c.workload.state === "progressing")?.workload.candidate;
    return { serviceId, summary, rolling: candidate ? `${candidate.version.tag} at ${candidate.weight}%` : null };
  });
}

/** A first ras.yaml from the connected targets, for an organisation with no environments yet. */
export function starterConfig(targets: Target[]): string {
  return ["environments:", "  production:", `    targets: [${targets.map((t) => t.name).join(", ")}]`].join("\n");
}
