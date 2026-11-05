/**
 * Sample-data stand-in for the release API's actions. It changes the sample
 * releases in place and writes a ledger event for each action, so approving,
 * pausing, skipping a wait and rolling back can be tried before the engine
 * exists. The sample workloads don't follow along.
 */
import type { Actor, Release, ReleaseAction, ReleaseStage, SkipWaitRequest } from "../contract";
import { events } from "./events";
import { releases } from "./releases";

const you: Actor = { kind: "person", id: "u-you", name: "You" };
let nextEvent = 3000;

/** What the caller may do, from the release's state: the API decides this, never the screen. */
function actionsFor(release: Release): ReleaseAction[] {
  switch (release.status) {
    case "progressing":
      return ["pause", ...(waitingStep(release) ? (["skip-wait"] as const) : []), "rollback"];
    case "waiting-for-approval":
      return ["approve", "pause", "rollback"];
    case "paused":
      return ["resume", "rollback"];
    default:
      return [];
  }
}

/** The canary or rolling step holding right now, which skip-wait ends early. */
function waitingStep(release: Release) {
  for (const stage of release.stages) {
    for (const rollout of stage.rollouts) {
      const index = rollout.steps.findIndex((s) => s.status === "active");
      if (index !== -1) return { stage, rollout, index };
    }
  }
  return null;
}

function find(id: string): { release: Release; index: number } {
  const index = releases.findIndex((r) => r.id === id);
  if (index === -1) throw new Error(`There's no release ${id}.`);
  return { release: structuredClone(releases[index]), index };
}

function save(index: number, release: Release, type: (typeof events)[number]["type"], summary: string): Release {
  const next = { ...release, availableActions: actionsFor(release) };
  releases[index] = next;
  events.unshift({ id: `e-${nextEvent++}`, releaseId: next.id, at: new Date().toISOString(), type, actor: you, summary });
  return next;
}

/** Starts a stage once its gates have passed: every target's first step goes live. */
function start(stage: ReleaseStage): void {
  stage.status = "progressing";
  for (const rollout of stage.rollouts) {
    rollout.status = "progressing";
    if (rollout.steps[0]) rollout.steps[0].status = "active";
  }
}

export const releaseStore = {
  approve(id: string): Release {
    const { release, index } = find(id);
    const stage = release.stages.find((s) => s.gates.some((g) => g.kind === "approval" && g.status === "waiting-for-approval"));
    const gate = stage?.gates.find((g) => g.kind === "approval" && g.status === "waiting-for-approval");
    if (!stage || !gate || gate.kind !== "approval") throw new Error("Nothing in this release is waiting for approval.");
    gate.status = "passed";
    gate.approvedBy = you;
    start(stage);
    release.status = "progressing";
    return save(index, release, "gate.approved", `Approved ${stage.name}. ${stage.rollouts.length} target${stage.rollouts.length === 1 ? "" : "s"} started.`);
  },

  pause(id: string): Release {
    const { release, index } = find(id);
    if (release.status !== "progressing" && release.status !== "waiting-for-approval") throw new Error("Only a release under way can be paused.");
    release.status = "paused";
    return save(index, release, "release.paused", "Paused. Every target keeps its traffic where it is.");
  },

  resume(id: string): Release {
    const { release, index } = find(id);
    if (release.status !== "paused") throw new Error("This release isn't paused.");
    const waiting = release.stages.some((s) => s.gates.some((g) => g.status === "waiting-for-approval"));
    release.status = waiting && !release.stages.some((s) => s.status === "progressing") ? "waiting-for-approval" : "progressing";
    return save(index, release, "release.resumed", "Resumed from the step it was paused at.");
  },

  /** Ends a hold early. Checks still run on the next step; tests and approvals can't be skipped. */
  skipWait(id: string, request: SkipWaitRequest): Release {
    const { release, index } = find(id);
    const reason = request.reason.trim();
    if (reason === "") throw new Error("Say why the wait can end early. It's recorded with the release.");
    const held = waitingStep(release);
    if (!held) throw new Error("Nothing in this release is waiting right now.");
    const current = held.rollout.steps[held.index];
    current.status = "passed";
    const next = held.rollout.steps[held.index + 1];
    if (next) next.status = "active";
    else held.rollout.status = "completed";
    if (held.stage.rollouts.every((r) => r.status === "completed")) held.stage.status = "completed";
    return save(index, release, "wait.skipped", `Ended the ${current.weight}% hold early on ${held.stage.name}: ${reason}`);
  },

  /** Always allowed while a release is under way, even in a freeze: every stage goes back to the version before. */
  rollBack(id: string): Release {
    const { release, index } = find(id);
    if (!["progressing", "waiting-for-approval", "paused"].includes(release.status)) throw new Error("Only a release under way can be rolled back.");
    for (const stage of release.stages) {
      if (stage.status === "completed" || stage.status === "progressing") {
        stage.status = "rolled-back";
        for (const rollout of stage.rollouts) rollout.status = "rolled-back";
      } else if (stage.status === "pending") {
        stage.status = "halted";
        for (const rollout of stage.rollouts) rollout.status = "halted";
      }
    }
    release.status = "rolled-back";
    release.finishedAt = new Date().toISOString();
    return save(index, release, "release.rolled_back", `Rolled back by hand. Every stage that ran ${release.version.tag} is back on ${release.replaces.tag}.`);
  },
};
