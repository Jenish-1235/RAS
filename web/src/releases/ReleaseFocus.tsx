import { Check as CheckIcon, X } from "lucide-react";
import type { Check, Release, Target, ReleaseStage } from "../api/contract";
import { useAgentActions } from "../api/queries";
import { cx } from "../lib/cx";
import { formatDayAndClock, formatDuration, formatRelative } from "../lib/format";
import { useNow } from "../lib/useNow";
import { Card } from "../ui/Card";
import { formatIncrease, formatLimit, formatMeasure, stepLabel, waitingApproval, stageProgress, whatStarts } from "./release";
import styles from "./ReleaseFocus.module.css";

/** The checks from the most recent step that has any: the evidence a person decides on. */
function latestChecks(stage: ReleaseStage): Check[] {
  for (const rollout of stage.rollouts) {
    const steps = [...rollout.steps].reverse();
    const step = steps.find((s) => (s.status === "failed" || s.status === "active" || s.status === "passed") && s.checks.length > 0);
    if (step) return step.checks;
  }
  return [];
}

type ReleaseFocusProps = {
  release: Release;
  targets: Map<string, Target>;
};

/** The one thing that matters about this release right now, with the few numbers behind it. */
export function ReleaseFocus({ release, targets }: ReleaseFocusProps) {
  const waiting = waitingApproval(release);
  const active = release.stages.find((w) => w.status === "progressing");
  const failed = release.stages.find((w) => w.status === "rolled-back");
  const lastDone = release.stages.filter((w) => w.status === "completed").at(-1);

  if (waiting) {
    const soak = waiting.stage.gates.find((g) => g.kind === "soak");
    return (
      <Card padding="lg" className={styles.focus}>
        <h2 className={styles.title}>{waiting.stage.name} is waiting for approval</h2>
        {lastDone && <Metrics checks={latestChecks(lastDone)} />}
        <p className={styles.line}>
          {lastDone && <>Every check passed in {lastDone.name}. </>}
          {soak?.kind === "soak" && soak.status === "passed" && <>The {formatDuration(soak.seconds)} soak is done. </>}
          Approving: {whatStarts(waiting.stage, release.version.tag, targets)}
        </p>
        <AgentAttempts releaseId={release.id} />
      </Card>
    );
  }

  if (failed) {
    // A failed check names the stage it failed in; a rollback by hand returns every stage at once.
    const byCheck = release.stages.find((w) => w.status === "rolled-back" && latestChecks(w).some((c) => c.result === "fail"));
    if (!byCheck) {
      return (
        <Card padding="lg" className={styles.focus}>
          <h2 className={styles.title}>Rolled back</h2>
          <p className={styles.line}>Rolled back by hand. Every stage that ran {release.version.tag} is back on {release.replaces.tag}, and the rest didn't start.</p>
        </Card>
      );
    }
    return (
      <Card padding="lg" className={styles.focus}>
        <h2 className={styles.title}>Rolled back in {byCheck.name}</h2>
        <Metrics checks={latestChecks(byCheck)} />
        <p className={styles.line}>A check failed, so RAS rolled it back. Traffic is back on {release.replaces.tag}, and the stages after it didn't start.</p>
      </Card>
    );
  }

  if (release.status === "paused") {
    const at = active ?? release.stages.find((w) => w.status === "pending");
    return (
      <Card padding="lg" className={styles.focus}>
        <h2 className={styles.title}>Paused{at ? ` at ${at.name}` : ""}</h2>
        <p className={styles.line}>Every target keeps its traffic where it is. Nothing moves forward until someone resumes it; rolling back still works.</p>
      </Card>
    );
  }

  if (release.status === "superseded") {
    return (
      <Card padding="lg" className={styles.focus}>
        <h2 className={styles.title}>Superseded{release.supersededBy ? ` by ${release.supersededBy}` : ""}</h2>
        <p className={styles.line}>A newer version took over. Stages this one finished keep it until the newer release reaches them.</p>
      </Card>
    );
  }

  if (active) {
    const step = active.rollouts.flatMap((r) => r.steps.map((s) => ({ rollout: r, step: s }))).find((x) => x.step.status === "active");
    const next = step && step.rollout.steps[step.rollout.steps.indexOf(step.step) + 1];
    return (
      <Card padding="lg" className={styles.focus}>
        <h2 className={styles.title}>
          {active.name} at {stageProgress(active)}%
        </h2>
        <Metrics checks={latestChecks(active)} />
        {step && (
          <p className={styles.line}>
            Holding for {formatDuration(step.step.holdSeconds)}, then checking.
            {next && <> Next step: {stepLabel(step.rollout.strategy, next.weight)}.</>}
          </p>
        )}
      </Card>
    );
  }

  if (release.status === "completed" && release.finishedAt) {
    const seconds = (Date.parse(release.finishedAt) - Date.parse(release.startedAt)) / 1000;
    const ran = release.stages.filter((w) => w.status !== "skipped");
    const skipped = release.stages.filter((w) => w.status === "skipped");
    return (
      <Card padding="lg" className={styles.focus}>
        <h2 className={styles.title}>Live everywhere</h2>
        <p className={styles.line}>
          Finished in {formatDuration(Math.round(seconds))} across {ran.length} {ran.length === 1 ? "stage" : "stages"}, on{" "}
          {formatDayAndClock(release.finishedAt)}.
          {skipped.length > 0 && <> Skipped {skipped.map((w) => w.name).join(", ")}: not placed there.</>}
        </p>
      </Card>
    );
  }

  return null;
}

/** Each check as one number against its limit. */
function Metrics({ checks }: { checks: Check[] }) {
  if (checks.length === 0) return null;

  return (
    <dl className={styles.metrics}>
      {checks.map((check) => {
        const value = check.candidate === null ? "–" : formatMeasure(check.candidate, check.unit);
        const increase = formatIncrease(check);
        return (
          <div key={check.name} className={cx(styles.metric, check.result === "fail" && styles.failed)}>
            <dt className={styles.metricName}>{check.name}</dt>
            <dd className={styles.metricValue}>
              {value}
              {check.result === "pass" && <CheckIcon className={styles.pass} aria-label="passed" />}
              {check.result === "fail" && <X className={styles.fail} aria-label="failed" />}
            </dd>
            <dd className={styles.metricLimit}>
              {increase ? `${increase} vs stable, ` : ""}
              {formatLimit(check)}
            </dd>
          </div>
        );
      })}
    </dl>
  );
}

/** Agents that tried to act on this release and were stopped: the boundary, visible where it matters. */
function AgentAttempts({ releaseId }: { releaseId: string }) {
  const actions = useAgentActions();
  const now = useNow();
  const denied = actions.data?.filter((a) => a.releaseId === releaseId && a.outcome === "denied") ?? [];

  return denied.map((attempt) => (
    <p key={attempt.id} className={styles.attempt}>
      {attempt.agent.name} tried to {attempt.action} {formatRelative(attempt.at, now)} and was denied. {attempt.deniedReason}
    </p>
  ));
}
