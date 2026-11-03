/**
 * How a target's readiness reads as a status. A missing Argo Rollouts is a warning: it must be fixed, but it isn't an incident.
 * Unreachable is danger: RAS can't see the cluster at all. Neither can take a release until a person fixes it.
 */
export const readinessStatus = {
  ready: { state: "success", label: "Ready" },
  "argo-rollouts-missing": { state: "warning", label: "Argo Rollouts missing" },
  unreachable: { state: "danger", label: "Unreachable" },
} as const;
