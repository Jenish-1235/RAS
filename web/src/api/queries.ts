import { useQuery } from "@tanstack/react-query";
import * as api from "./client";

/** One key per read. Mutations use these to refresh exactly what they changed. */
export const queryKeys = {
  workspace: ["workspace"],
  services: ["services"],
  targets: ["targets"],
  workloads: ["workloads"],
  releases: ["releases"],
  release: (id: string) => ["releases", id],
  releaseEvents: (id: string) => ["releases", id, "events"],
  agents: ["agents"],
  agentActions: ["agent-actions"],
} as const;

export const useWorkspace = () => useQuery({ queryKey: queryKeys.workspace, queryFn: api.getWorkspace });
export const useServices = () => useQuery({ queryKey: queryKeys.services, queryFn: api.listServices });
export const useTargets = () => useQuery({ queryKey: queryKeys.targets, queryFn: api.listTargets });
export const useWorkloads = () => useQuery({ queryKey: queryKeys.workloads, queryFn: api.listWorkloads });
export const useReleases = () => useQuery({ queryKey: queryKeys.releases, queryFn: api.listReleases });
export const useAgents = () => useQuery({ queryKey: queryKeys.agents, queryFn: api.listAgents });
export const useAgentActions = () => useQuery({ queryKey: queryKeys.agentActions, queryFn: api.listAgentActions });

export const useRelease = (id: string) => useQuery({ queryKey: queryKeys.release(id), queryFn: () => api.getRelease(id) });

export const useReleaseEvents = (id: string) =>
  useQuery({ queryKey: queryKeys.releaseEvents(id), queryFn: () => api.listReleaseEvents(id) });
