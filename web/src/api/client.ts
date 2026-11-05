/**
 * The dashboard's only way to get data. Today every function returns fixtures
 * after a short delay, so every screen is designed against real loading states.
 * When the API exists, only the bodies of these functions change.
 */
import type {
  AddServiceRequest,
  AddServiceResponse,
  Agent,
  AgentActionRecord,
  ConnectTargetRequest,
  ConnectTargetResponse,
  CreateEnvironmentRequest,
  Environment,
  EnvironmentChangeResult,
  EnvironmentHistoryRecord,
  EnvironmentSpec,
  FreezeEnvironmentRequest,
  GitConnection,
  GitRepo,
  Release,
  ReleaseEvent,
  Service,
  ServiceVersion,
  SkipWaitRequest,
  Target,
  Workload,
  Workspace,
} from "./contract";
import { agentActions, agents } from "./fixtures/agents";
import { environmentStore } from "./fixtures/environmentStore";
import { events } from "./fixtures/events";
import { releaseStore } from "./fixtures/releaseStore";
import { releases } from "./fixtures/releases";
import { serviceStore } from "./fixtures/serviceStore";
import { versionStore } from "./fixtures/serviceVersions";
import { targetStore } from "./fixtures/targetStore";
import { workloads } from "./fixtures/workloads";
import { workspace } from "./fixtures/workspace";

const fixtureLatencyMs = 350;

function respond<T>(data: T): Promise<T> {
  return new Promise((resolve) => setTimeout(() => resolve(data), fixtureLatencyMs));
}

/** Runs a change against a sample-data store after the same delay, rejecting with the store's message the way the API would. */
function run<T>(change: () => T): Promise<T> {
  return new Promise((resolve, reject) =>
    setTimeout(() => {
      try {
        resolve(change());
      } catch (error) {
        reject(error);
      }
    }, fixtureLatencyMs),
  );
}

export function getWorkspace(): Promise<Workspace> {
  return respond(workspace);
}

export function listServices(): Promise<Service[]> {
  return respond(serviceStore.list());
}

export function getService(id: string): Promise<Service | null> {
  return respond(serviceStore.get(id));
}

/** Newest first. */
export function listVersions(serviceId: string): Promise<ServiceVersion[]> {
  return respond(versionStore.list(serviceId));
}

export function getVersion(serviceId: string, tag: string): Promise<ServiceVersion | null> {
  return respond(versionStore.get(serviceId, tag));
}

export function listGitConnections(): Promise<GitConnection[]> {
  return respond(serviceStore.connections());
}

export function listGitRepos(_connectionId: string): Promise<GitRepo[]> {
  return respond(serviceStore.repos());
}

/** Adding and placing run against the sample-data store, which applies the API's checks. */
export function addService(request: AddServiceRequest): Promise<AddServiceResponse> {
  return run(() => serviceStore.add(request));
}

export function placeService(id: string, placement: Service["placement"]): Promise<Service> {
  return run(() => serviceStore.place(id, placement));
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
  return run(() => targetStore.connect(request));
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

export function listEnvironmentHistory(name: string): Promise<EnvironmentHistoryRecord[]> {
  return respond(environmentStore.history(name));
}

/**
 * Environment changes run against the sample-data store, which applies the
 * API's rules: tightening applies at once, loosening waits for a second person.
 */
export function createEnvironment(request: CreateEnvironmentRequest): Promise<Environment> {
  return run(() => environmentStore.create(request));
}

export function updateEnvironment(name: string, spec: EnvironmentSpec): Promise<EnvironmentChangeResult> {
  return run(() => environmentStore.update(name, spec));
}

export function deleteEnvironment(name: string): Promise<EnvironmentChangeResult> {
  return run(() => environmentStore.remove(name));
}

/** Null when the approved change deleted the environment. */
export function approveEnvironmentChange(name: string): Promise<Environment | null> {
  return run(() => environmentStore.approve(name));
}

export function rejectEnvironmentChange(name: string): Promise<Environment> {
  return run(() => environmentStore.reject(name));
}

export function withdrawEnvironmentChange(name: string): Promise<Environment> {
  return run(() => environmentStore.withdraw(name));
}

export function freezeEnvironment(name: string, request: FreezeEnvironmentRequest): Promise<Environment> {
  return run(() => environmentStore.freeze(name, request));
}

export function unfreezeEnvironment(name: string): Promise<Environment> {
  return run(() => environmentStore.unfreeze(name));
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

/** Release actions run against the sample-data store, which writes a ledger event for each. */
export function approveRelease(releaseId: string): Promise<Release> {
  return run(() => releaseStore.approve(releaseId));
}

export function pauseRelease(releaseId: string): Promise<Release> {
  return run(() => releaseStore.pause(releaseId));
}

export function resumeRelease(releaseId: string): Promise<Release> {
  return run(() => releaseStore.resume(releaseId));
}

export function skipReleaseWait(releaseId: string, request: SkipWaitRequest): Promise<Release> {
  return run(() => releaseStore.skipWait(releaseId, request));
}

export function rollBackRelease(releaseId: string): Promise<Release> {
  return run(() => releaseStore.rollBack(releaseId));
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
