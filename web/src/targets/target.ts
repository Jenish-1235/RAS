import type { TargetKind } from "../api/contract";

/**
 * How a target's readiness reads as a status. Needs setup is a warning: it must be
 * fixed, but it isn't an incident. Unreachable is danger: RAS can't see the target.
 */
export const readinessStatus = {
  ready: { state: "success", label: "Ready" },
  "needs-setup": { state: "warning", label: "Needs setup" },
  unreachable: { state: "danger", label: "Unreachable" },
} as const;

export const kindLabel: Record<TargetKind, string> = {
  kubernetes: "Kubernetes",
  "bare-metal": "Bare metal",
  cloudflare: "Cloudflare",
};
