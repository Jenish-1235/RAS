/**
 * Words for release state, shared by every screen that shows a release. Pure
 * functions over the contract: they describe what the API reported and never
 * decide what a person may do.
 */
import type { Check, Gate, Release, Strategy, Target, ReleaseStage } from "../api/contract";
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

/** How far a stage has got, 0 to 100: the highest weight any of its targets has reached. */
export function stageProgress(stage: ReleaseStage): number {
  if (stage.status === "completed" || stage.status === "rolled-back") return 100;
  let reached = 0;
  for (const rollout of stage.rollouts) {
    for (const step of rollout.steps) {
      if (step.status === "passed" || step.status === "active") reached = Math.max(reached, step.weight);
    }
  }
  return reached;
}

/** "canary 50%", from the first target in the stage with a step running. */
function activeStep(stage: ReleaseStage): string | undefined {
  for (const rollout of stage.rollouts) {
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

function failedCheck(stage: ReleaseStage): string | undefined {
  return describeFailure(stage.rollouts.flatMap((r) => r.steps.flatMap((s) => s.checks)));
}

function gateProgress(gate: Gate): string {
  if (gate.kind === "soak") return `${formatDuration(Math.max(gate.seconds - gate.elapsedSeconds, 0))} left`;
  if (gate.kind === "tests") return `${gate.job} running in CI`;
  return `checking ${gate.name}`;
}

/** The approval gate holding the release, and the stage it holds. */
export function waitingApproval(release: Release): { stage: ReleaseStage; gate: ApprovalGate } | undefined {
  for (const stage of release.stages) {
    for (const gate of stage.gates) {
      if (gate.kind === "approval" && gate.status === "waiting-for-approval") return { stage, gate };
    }
  }
  return undefined;
}

/** True when the release is waiting on a person: an approval the caller may give. */
export function needsYou(release: Release): boolean {
  return release.availableActions.includes("approve");
}

/** True while the release is under way: moving, holding for an approval, or paused by someone. */
export function isActive(release: Release): boolean {
  return release.status === "progressing" || release.status === "waiting-for-approval" || release.status === "paused";
}

/** True when traffic went back to the version before. A rollback is final: nothing in Git needs undoing. */
export function isRolledBack(release: Release): boolean {
  return release.status === "rolled-back";
}

export function statusOf(release: Release): StatusSummary {
  const rolledBack = release.stages.find((w) => w.status === "rolled-back");

  switch (release.status) {
    case "planned": {
      const count = release.stages.length;
      return { state: "idle", label: "Planned", detail: `${count} ${count === 1 ? "stage" : "stages"} · not started` };
    }
    case "progressing": {
      const stage =
        release.stages.find((w) => w.status === "progressing") ?? release.stages.find((w) => w.status === "pending");
      if (!stage) return { state: "active", label: "Progressing" };
      const gate = stage.gates.find((g) => g.status === "evaluating");
      const progress = activeStep(stage) ?? (gate && gateProgress(gate));
      return { state: "active", label: "Progressing", detail: progress ? `${stage.name} · ${progress}` : stage.name };
    }
    case "waiting-for-approval": {
      const waiting = waitingApproval(release);
      return {
        state: "danger",
        label: "Needs approval",
        detail: waiting && `${waiting.stage.name} · approval from ${waiting.gate.approvers}`,
      };
    }
    case "completed":
      return { state: "success", label: "Completed", detail: "live on every stage" };
    case "rolled-back": {
      const why = rolledBack && failedCheck(rolledBack);
      return {
        state: "danger",
        label: "Rolled back",
        detail: rolledBack && (why ? `${rolledBack.name} · ${why}` : rolledBack.name),
      };
    }
    case "paused": {
      const at = release.stages.find((w) => w.status === "progressing") ?? release.stages.find((w) => w.status === "pending");
      return { state: "warning", label: "Paused", detail: at && `at ${at.name}` };
    }
    case "superseded":
      return { state: "idle", label: "Superseded", detail: release.supersededBy ? `by ${release.supersededBy}` : undefined };
  }
}

export function stageStatusOf(stage: ReleaseStage): StatusSummary {
  switch (stage.status) {
    case "pending": {
      if (stage.gates.some((g) => g.status === "waiting-for-approval")) return { state: "idle", label: "Waiting for approval" };
      const gate = stage.gates.find((g) => g.status === "evaluating");
      if (gate) return { state: "active", label: gate.kind === "soak" ? "Soaking" : "Checking gate", detail: gateProgress(gate) };
      return { state: "idle", label: "Pending" };
    }
    case "progressing":
      return { state: "active", label: "In progress", detail: activeStep(stage) };
    case "completed":
      return { state: "success", label: "Completed" };
    case "rolled-back":
      return { state: "danger", label: "Rolled back", detail: failedCheck(stage) };
    case "halted":
      return { state: "idle", label: "Didn't start", detail: "an earlier stage rolled back" };
    case "skipped":
      return { state: "idle", label: "Skipped", detail: "not placed here" };
  }
}

function gateTerms(gate: Gate): string {
  switch (gate.kind) {
    case "soak":
      return `holds ${formatDuration(gate.seconds)}`;
    case "approval":
      return `approval from ${gate.approvers}`;
    case "tests":
      return `${gate.job} in CI`;
    case "requires":
      return `after ${gate.environments.join(" and ")}`;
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
      if (gate.kind === "soak" && gate.skipped) {
        return {
          state: "success",
          label: "Ended early",
          detail: `ended early after ${formatDuration(gate.elapsedSeconds)} by ${gate.skipped.by.name}: ${gate.skipped.reason}`,
        };
      }
      return { state: "success", label: "Passed", detail: gate.kind === "soak" ? `held ${formatDuration(gate.seconds)}` : gateTerms(gate) };
    case "failed":
      return { state: "danger", label: "Failed", detail: gateTerms(gate) };
  }
}

/** "us-east-1 switches to 2.3.0 with blue-green after a 10 min preview. asia-south1 starts a canary at 10%." */
export function whatStarts(stage: ReleaseStage, tag: string, targets: Map<string, Target>): string {
  return stage.rollouts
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
