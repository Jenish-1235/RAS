/**
 * The dashboard's only way to get data. Today every function returns fixtures
 * after a short delay, so every screen is designed against real loading states.
 * When the API exists, only the bodies of these functions change.
 */
import type {
  Agent,
  AgentActionRecord,
  ConnectTargetRequest,
  ConnectTargetResponse,
  Environment,
  FreezeEnvironmentRequest,
  Release,
  ReleaseEvent,
  Service,
  Target,
  Workload,
  Workspace,
} from "./contract";
import { agentActions, agents } from "./fixtures/agents";
import { environmentStore } from "./fixtures/environmentStore";
import { events } from "./fixtures/events";
import { releases } from "./fixtures/releases";
import { services } from "./fixtures/services";
import { targetStore } from "./fixtures/targetStore";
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
  return respond(targetStore.list());
}

export function getTarget(id: string): Promise<Target | null> {
  return respond(targetStore.get(id));
}

/**
 * Target actions run against the sample-data store, so the connect flow and the
 * target page can be tried end to end. They become API calls with the agent.
 */
export function connectTarget(request: ConnectTargetRequest): Promise<ConnectTargetResponse> {
  return new Promise((resolve, reject) =>
    setTimeout(() => {
      try {
        resolve(targetStore.connect(request));
      } catch (error) {
        reject(error);
      }
    }, fixtureLatencyMs),
  );
}

export function verifyTarget(id: string): Promise<Target> {
  return respond(targetStore.update(id, (t) => ({ ...t, lastSeenAt: new Date().toISOString() })));
}

export function pauseTarget(id: string): Promise<Target> {
  return respond(
    targetStore.update(id, (t) => ({
      ...t,
      status: "paused",
      statusReason: "Paused by you. Releases skip this target until it's resumed.",
      availableActions: ["verify", "resume", "disconnect"],
    })),
  );
}

export function resumeTarget(id: string): Promise<Target> {
  return respond(
    targetStore.update(id, (t) => ({ ...t, status: "ready", statusReason: null, availableActions: ["verify", "pause", "disconnect"] })),
  );
}

export function disconnectTarget(id: string): Promise<void> {
  targetStore.remove(id);
  return respond(undefined);
}

/** In promotion order. */
export function listEnvironments(): Promise<Environment[]> {
  return respond(environmentStore.list());
}

export function getEnvironment(name: string): Promise<Environment | null> {
  return respond(environmentStore.get(name));
}

/** A freeze is the one environment change the dashboard makes; it runs against the sample-data store. */
export function freezeEnvironment(name: string, request: FreezeEnvironmentRequest): Promise<Environment> {
  return respond(environmentStore.freeze(name, request));
}

export function unfreezeEnvironment(name: string): Promise<Environment> {
  return respond(environmentStore.unfreeze(name));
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

/**
 * Actions. The prototype has no engine behind it, so each one fails the way a
 * real outage would, after the same delay, and changes nothing. Screens get to
 * show their error states honestly until the API exists.
 */
function notConnected(): Promise<never> {
  return new Promise((_, reject) =>
    setTimeout(() => reject(new Error("This prototype isn't connected to an engine yet. Nothing changed.")), fixtureLatencyMs),
  );
}

export function approveRelease(_releaseId: string): Promise<Release> {
  return notConnected();
}

export function pauseRelease(_releaseId: string): Promise<Release> {
  return notConnected();
}

export function rollBackRelease(_releaseId: string): Promise<Release> {
  return notConnected();
}

export function pauseAgent(_agentId: string): Promise<Agent> {
  return notConnected();
}

export function resumeAgent(_agentId: string): Promise<Agent> {
  return notConnected();
}

export function freezeAgents(): Promise<Workspace> {
  return notConnected();
}

export function unfreezeAgents(): Promise<Workspace> {
  return notConnected();
}
