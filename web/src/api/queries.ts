import { useQuery } from "@tanstack/react-query";
import * as api from "./client";

/** One key per read. Mutations use these to refresh exactly what they changed. */
export const queryKeys = {
  workspace: ["workspace"],
  services: ["services"],
  service: (id: string) => ["services", id],
  versions: (serviceId: string) => ["services", serviceId, "versions"],
  version: (serviceId: string, tag: string) => ["services", serviceId, "versions", tag],
  gitConnections: ["git-connections"],
  gitRepos: (connectionId: string) => ["git-connections", connectionId, "repos"],
  environments: ["environments"],
  environment: (name: string) => ["environments", name],
  environmentHistory: (name: string) => ["environments", name, "history"],
  targets: ["targets"],
  target: (id: string) => ["targets", id],
  workloads: ["workloads"],
  releases: ["releases"],
  release: (id: string) => ["releases", id],
  releaseEvents: (id: string) => ["releases", id, "events"],
  agents: ["agents"],
  agentActions: ["agent-actions"],
} as const;

export const useWorkspace = () => useQuery({ queryKey: queryKeys.workspace, queryFn: api.getWorkspace });
export const useServices = () => useQuery({ queryKey: queryKeys.services, queryFn: api.listServices });
export const useEnvironments = () => useQuery({ queryKey: queryKeys.environments, queryFn: api.listEnvironments });
export const useGitConnections = () => useQuery({ queryKey: queryKeys.gitConnections, queryFn: api.listGitConnections });
export const useTargets = () => useQuery({ queryKey: queryKeys.targets, queryFn: api.listTargets });
export const useWorkloads = () => useQuery({ queryKey: queryKeys.workloads, queryFn: api.listWorkloads });
export const useReleases = () => useQuery({ queryKey: queryKeys.releases, queryFn: api.listReleases });
export const useAgents = () => useQuery({ queryKey: queryKeys.agents, queryFn: api.listAgents });
export const useAgentActions = () => useQuery({ queryKey: queryKeys.agentActions, queryFn: api.listAgentActions });

export const useEnvironment = (name: string) =>
  useQuery({ queryKey: queryKeys.environment(name), queryFn: () => api.getEnvironment(name) });

export const useEnvironmentHistory = (name: string) =>
  useQuery({ queryKey: queryKeys.environmentHistory(name), queryFn: () => api.listEnvironmentHistory(name) });

export const useGitRepos = (connectionId: string | null) =>
  useQuery({
    queryKey: queryKeys.gitRepos(connectionId ?? ""),
    queryFn: () => api.listGitRepos(connectionId ?? ""),
    enabled: connectionId !== null,
  });

/** Polls while the service waits for its first sync, so the page follows the commit or CI run as it lands. */
export const useService = (id: string) =>
  useQuery({
    queryKey: queryKeys.service(id),
    queryFn: () => api.getService(id),
    refetchInterval: (query) => (query.state.data?.status === "waiting-for-sync" ? 1000 : false),
  });

export const useVersions = (serviceId: string) =>
  useQuery({ queryKey: queryKeys.versions(serviceId), queryFn: () => api.listVersions(serviceId) });

export const useVersion = (serviceId: string, tag: string) =>
  useQuery({ queryKey: queryKeys.version(serviceId, tag), queryFn: () => api.getVersion(serviceId, tag) });

export const useRelease = (id: string) => useQuery({ queryKey: queryKeys.release(id), queryFn: () => api.getRelease(id) });

export const useReleaseEvents = (id: string) =>
  useQuery({ queryKey: queryKeys.releaseEvents(id), queryFn: () => api.listReleaseEvents(id) });

/** Polls while a new target is connecting or verifying, so the page follows the agent as it arrives. */
export const useTarget = (id: string) =>
  useQuery({
    queryKey: queryKeys.target(id),
    queryFn: () => api.getTarget(id),
    refetchInterval: (query) => {
      const status = query.state.data?.status;
      return status === "connecting" || status === "verifying" ? 1000 : false;
    },
  });
