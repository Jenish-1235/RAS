/**
 * The dashboard's only way to get data. Today every function returns fixtures.
 * When the API exists, only the bodies of these functions change.
 */
import type { Release, ReleaseEvent, Service, Target, Workload } from "./contract";
import { events } from "./fixtures/events";
import { releases } from "./fixtures/releases";
import { services } from "./fixtures/services";
import { targets } from "./fixtures/targets";
import { workloads } from "./fixtures/workloads";

export async function listServices(): Promise<Service[]> {
  return services;
}

export async function listTargets(): Promise<Target[]> {
  return targets;
}

export async function listWorkloads(): Promise<Workload[]> {
  return workloads;
}

/** Newest first. */
export async function listReleases(): Promise<Release[]> {
  return releases;
}

export async function getRelease(id: string): Promise<Release | null> {
  return releases.find((r) => r.id === id) ?? null;
}

/** Newest first. */
export async function listReleaseEvents(releaseId: string): Promise<ReleaseEvent[]> {
  return events.filter((e) => e.releaseId === releaseId);
}
