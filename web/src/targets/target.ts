import type { Strategy, Target, TargetFamily, TargetKind, TargetStatus } from "../api/contract";
import type { StatusDotState } from "../ui/StatusDot";

/**
 * How a target's status reads. Needs attention is amber: it must be fixed, but it
 * isn't an incident. Unreachable is red: RAS has lost the target.
 */
export const targetStatus: Record<TargetStatus, { state: StatusDotState; label: string }> = {
  connecting: { state: "idle", label: "Connecting" },
  verifying: { state: "active", label: "Verifying" },
  ready: { state: "success", label: "Ready" },
  "needs-attention": { state: "warning", label: "Needs attention" },
  unreachable: { state: "danger", label: "Unreachable" },
  paused: { state: "idle", label: "Paused" },
};

/** A target a person must fix before releases reach it again. Paused is a choice, so it doesn't count. */
export function needsAttention(target: Target): boolean {
  return target.status === "needs-attention" || target.status === "unreachable";
}

export const kindLabel: Record<TargetKind, string> = {
  "bare-metal": "Bare metal",
  cloudflare: "Cloudflare",
};

/** Families group kinds by how RAS controls them; see docs/design/0001-targets.md. */
export const familyLabel: Record<TargetFamily, string> = {
  platform: "Platform",
  hosts: "Your servers",
};

export const strategyLabel: Record<Strategy, string> = {
  rolling: "Rolling",
  "blue-green": "Blue-green",
  canary: "Canary",
};
