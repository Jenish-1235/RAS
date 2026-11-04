/**
 * Words for release state, shared by every screen that shows a release. Pure
 * functions over the contract: they describe what the API reported and never
 * decide what a person may do.
 */
import type { Check, Gate, Release, Strategy, Target, Wave } from "../api/contract";
import { formatDuration } from "../lib/format";
import type { StatusDotState } from "../ui/StatusDot";

/** The props ui/Status takes. */
type StatusSummary = { state: StatusDotState; label: string; detail?: string };

type ApprovalGate = Extract<Gate, { kind: "approval" }>;

const measure = new Intl.NumberFormat("en", { maximumFractionDigits: 2 });
const change = new Intl.NumberFormat("en", { maximumFractionDigits: 0, signDisplay: "exceptZero" });

/** "0.31%", "322 ms" */
export function formatMeasure(value: number, unit: string): string {
  return unit === "%" ? `${measure.format(value)}%` : `${measure.format(value)} ${unit}`;
}

function limitValue(check: Check): string {
  return check.limit.kind === "max" ? formatMeasure(check.limit.value, check.unit) : `+${check.limit.percent}%`;
}

/** "under 1%", "under +20%" */
export function formatLimit(check: Check): string {
  return `under ${limitValue(check)}`;
}

/** The new version's change against stable, "+5%", for limits written as an increase. Null for every other check. */
export function formatIncrease(check: Check): string | null {
  if (check.limit.kind !== "max-increase" || check.stable === null || check.candidate === null || check.stable === 0) {
    return null;
  }
  return `${change.format(((check.candidate - check.stable) / check.stable) * 100)}%`;
}

/** "10%" for canary traffic or rolling host share; blue-green has two steps, "preview" at 0% and "switch" at 100%. */
export function stepLabel(strategy: Strategy, weight: number): string {
  if (strategy !== "blue-green") return `${weight}%`;
  return weight === 0 ? "preview" : "switch";
}

/** How far a wave has got, 0 to 100: the highest weight any of its targets has reached. */
export function waveProgress(wave: Wave): number {
  if (wave.status === "completed" || wave.status === "rolled-back") return 100;
  let reached = 0;
  for (const rollout of wave.rollouts) {
    for (const step of rollout.steps) {
      if (step.status === "passed" || step.status === "active") reached = Math.max(reached, step.weight);
    }
  }
  return reached;
}

/** "canary 50%", from the first target in the wave with a step running. */
function activeStep(wave: Wave): string | undefined {
  for (const rollout of wave.rollouts) {
    const step = rollout.steps.find((s) => s.status === "active");
    if (step) return `${rollout.strategy} ${stepLabel(rollout.strategy, step.weight)}`;
  }
  return undefined;
}

/** "5xx rate 3.2%, limit 1%", for the first check that failed. */
function describeFailure(checks: Check[]): string | undefined {
  const check = checks.find((c) => c.result === "fail");
  if (!check) return undefined;
  const measured = formatIncrease(check) ?? (check.candidate === null ? null : formatMeasure(check.candidate, check.unit));
  return measured ? `${check.name} ${measured}, limit ${limitValue(check)}` : check.name;
}

function failedCheck(wave: Wave): string | undefined {
  return describeFailure([
    ...wave.gates.flatMap((g) => (g.kind === "metric" ? g.checks : [])),
    ...wave.rollouts.flatMap((r) => r.steps.flatMap((s) => s.checks)),
  ]);
}

function gateProgress(gate: Gate): string {
  if (gate.kind === "soak") return `${formatDuration(Math.max(gate.seconds - gate.elapsedSeconds, 0))} left`;
  return `checking ${gate.name}`;
}

/** The approval gate holding the release, and the wave it holds. */
export function waitingApproval(release: Release): { wave: Wave; gate: ApprovalGate } | undefined {
  for (const wave of release.waves) {
    for (const gate of wave.gates) {
      if (gate.kind === "approval" && gate.status === "waiting-for-approval") return { wave, gate };
    }
  }
  return undefined;
}

/** True when the release is waiting on a person: an approval the caller may give, or a Git revert. */
export function needsYou(release: Release): boolean {
  return release.availableActions.includes("approve") || release.status === "revert-needed";
}

/** True while the release is under way: moving, or holding for an approval. */
export function isActive(release: Release): boolean {
  return release.status === "progressing" || release.status === "waiting-for-approval";
}

/** True when traffic went back to stable, whether or not Git still needs a revert. */
export function isRolledBack(release: Release): boolean {
  return release.status === "rolled-back" || release.status === "revert-needed";
}

export function statusOf(release: Release): StatusSummary {
  const rolledBack = release.waves.find((w) => w.status === "rolled-back");

  switch (release.status) {
    case "planned": {
      const count = release.waves.length;
      return { state: "idle", label: "Planned", detail: `${count} ${count === 1 ? "wave" : "waves"} · not started` };
    }
    case "progressing": {
      const wave =
        release.waves.find((w) => w.status === "progressing") ?? release.waves.find((w) => w.status === "pending");
      if (!wave) return { state: "active", label: "Progressing" };
      const gate = wave.gates.find((g) => g.status === "evaluating");
      const progress = activeStep(wave) ?? (gate && gateProgress(gate));
      return { state: "active", label: "Progressing", detail: progress ? `${wave.name} · ${progress}` : wave.name };
    }
    case "waiting-for-approval": {
      const waiting = waitingApproval(release);
      return {
        state: "danger",
        label: "Needs approval",
        detail: waiting && `${waiting.wave.name} · approval from ${waiting.gate.approvers}`,
      };
    }
    case "completed":
      return { state: "success", label: "Completed", detail: "live on every wave" };
    case "rolled-back": {
      const why = rolledBack && failedCheck(rolledBack);
      return {
        state: "danger",
        label: "Rolled back",
        detail: rolledBack && (why ? `${rolledBack.name} · ${why}` : rolledBack.name),
      };
    }
    case "revert-needed": {
      const where = rolledBack ? `${rolledBack.name} rolled back` : "rolled back";
      const revert = release.trigger.kind === "git" ? ` · revert ${release.trigger.commit}` : "";
      return { state: "danger", label: "Git revert needed", detail: where + revert };
    }
  }
}

export function waveStatusOf(wave: Wave): StatusSummary {
  switch (wave.status) {
    case "pending": {
      if (wave.gates.some((g) => g.status === "waiting-for-approval")) return { state: "idle", label: "Waiting for approval" };
      const gate = wave.gates.find((g) => g.status === "evaluating");
      if (gate) return { state: "active", label: gate.kind === "soak" ? "Soaking" : "Checking gate", detail: gateProgress(gate) };
      return { state: "idle", label: "Pending" };
    }
    case "progressing":
      return { state: "active", label: "In progress", detail: activeStep(wave) };
    case "completed":
      return { state: "success", label: "Completed" };
    case "rolled-back":
      return { state: "danger", label: "Rolled back", detail: failedCheck(wave) };
    case "halted":
      return { state: "warning", label: "Halted" };
  }
}

function gateTerms(gate: Gate): string {
  switch (gate.kind) {
    case "soak":
      return `holds ${formatDuration(gate.seconds)}`;
    case "approval":
      return `approval from ${gate.approvers}`;
    case "metric":
      return gate.checks.map((c) => c.name).join(", ");
  }
}

export function gateStatusOf(gate: Gate): StatusSummary {
  switch (gate.status) {
    case "pending":
      return { state: "idle", label: "Pending", detail: gateTerms(gate) };
    case "evaluating":
      return { state: "active", label: gate.kind === "soak" ? "Soaking" : "Checking", detail: gateProgress(gate) };
    case "waiting-for-approval":
      return { state: "danger", label: "Needs approval", detail: gateTerms(gate) };
    case "passed":
      if (gate.kind === "approval") {
        return { state: "success", label: "Approved", detail: gate.approvedBy ? `by ${gate.approvedBy.name}` : undefined };
      }
      return { state: "success", label: "Passed", detail: gate.kind === "soak" ? `held ${formatDuration(gate.seconds)}` : "every check passed" };
    case "failed":
      return { state: "danger", label: "Failed", detail: (gate.kind === "metric" && describeFailure(gate.checks)) || gateTerms(gate) };
  }
}

/** "us-east-1 switches to 2.3.0 with blue-green after a 10 min preview. asia-south1 starts a canary at 10%." */
export function whatStarts(wave: Wave, tag: string, targets: Map<string, Target>): string {
  return wave.rollouts
    .map((rollout) => {
      const name = targets.get(rollout.targetId)?.name ?? rollout.targetId;
      const first = rollout.steps[0];
      if (rollout.strategy === "blue-green") {
        const preview = first && first.holdSeconds > 0 ? ` after a ${formatDuration(first.holdSeconds)} preview` : "";
        return `${name} switches to ${tag} with blue-green${preview}.`;
      }
      if (rollout.strategy === "rolling") return first ? `${name} starts rolling ${first.weight}% of hosts.` : `${name} starts rolling.`;
      return first ? `${name} starts a canary at ${first.weight}%.` : `${name} starts a canary.`;
    })
    .join(" ");
}
