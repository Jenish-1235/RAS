import type { ReleaseStatus, WaveStatus } from "../api/contract";
import type { Tone } from "../ui/StatusBadge";

export const releaseStatus: Record<ReleaseStatus, { tone: Tone; label: string }> = {
  planned: { tone: "muted", label: "Planned" },
  progressing: { tone: "active", label: "Progressing" },
  "waiting-for-approval": { tone: "attention", label: "Needs approval" },
  completed: { tone: "calm", label: "Completed" },
  "rolled-back": { tone: "attention", label: "Rolled back" },
  "revert-needed": { tone: "attention", label: "Git revert needed" },
};

export const waveStatus: Record<WaveStatus, { tone: Tone; label: string; mark: string }> = {
  pending: { tone: "muted", label: "Pending", mark: "○" },
  progressing: { tone: "active", label: "In progress", mark: "●" },
  completed: { tone: "calm", label: "Completed", mark: "✓" },
  "rolled-back": { tone: "attention", label: "Rolled back", mark: "✕" },
  halted: { tone: "muted", label: "Halted", mark: "–" },
};
