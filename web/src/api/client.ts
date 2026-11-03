/**
 * The dashboard's only way to get data. Today every function returns fixtures
 * after a short delay, so every screen is designed against real loading states.
 * When the API exists, only the bodies of these functions change.
 */
import type { Agent, AgentActionRecord, Release, ReleaseEvent, Service, Target, Workload, Workspace } from "./contract";
import { agentActions, agents } from "./fixtures/agents";
import { events } from "./fixtures/events";
import { releases } from "./fixtures/releases";
import { services } from "./fixtures/services";
import { targets } from "./fixtures/targets";
import { workloads } from "./fixtures/workloads";
import { workspace } from "./fixtures/workspace";

const fixtureLatencyMs = 350;

function respond<T>(data: T): Promise<T> {
  return new Promise((resolve) => setTimeout(() => resolve(data), fixtureLatencyMs));
}

export function getWorkspace(): Promise<Workspace> {
  return respond(workspace);
}

export function listServices(): Promise<Service[]> {
  return respond(services);
}

export function listTargets(): Promise<Target[]> {
  return respond(targets);
}

export function listWorkloads(): Promise<Workload[]> {
  return respond(workloads);
}

/** Newest first. */
export function listReleases(): Promise<Release[]> {
  return respond(releases);
}

export function getRelease(id: string): Promise<Release | null> {
  return respond(releases.find((r) => r.id === id) ?? null);
}

/** Newest first. */
export function listReleaseEvents(releaseId: string): Promise<ReleaseEvent[]> {
  return respond(events.filter((e) => e.releaseId === releaseId));
}

export function listAgents(): Promise<Agent[]> {
  return respond(agents);
}

/** Newest first. */
export function listAgentActions(): Promise<AgentActionRecord[]> {
  return respond(agentActions);
}
