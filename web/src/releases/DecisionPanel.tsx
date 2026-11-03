import { Bot } from "lucide-react";
import { useId } from "react";
import type { Gate, Release, Target, Wave } from "../api/contract";
import { useAgentActions } from "../api/queries";
import { formatDayAndClock, formatRelative } from "../lib/format";
import { useNow } from "../lib/useNow";
import { Button } from "../ui/Button";
import { Card } from "../ui/Card";
import { EmptyState } from "../ui/EmptyState";
import { Eyebrow } from "../ui/Eyebrow";
import { Notice } from "../ui/Notice";
import { Skeleton } from "../ui/Skeleton";
import { Status } from "../ui/Status";
import type { StatusDotState } from "../ui/StatusDot";
import { ActorLabel } from "./ActorLabel";
import { formatIncrease, formatMeasure, gateStatusOf, stepLabel } from "./release";
import styles from "./DecisionPanel.module.css";

const list = new Intl.ListFormat("en", { type: "conjunction" });

type Evidence = { key: string; state: StatusDotState; label: string; detail?: string };

/** What the waves before this one showed: whether they finished, the last checks measured, and this wave's other gates. */
function evidenceFor(release: Release, wave: Wave, gate: Gate, targets: Map<string, Target>): Evidence[] {
  const name = (targetId: string) => targets.get(targetId)?.name ?? targetId;
  const before = release.waves.slice(0, release.waves.indexOf(wave));
  const lines: Evidence[] = [];

  if (before.length > 0) {
    const done = before.filter((w) => w.status === "completed").length;
    lines.push({
      key: "waves",
      state: done === before.length ? "success" : "warning",
      label:
        done === before.length
          ? `${list.format(before.map((w) => w.name))} completed`
          : `${done} of ${before.length} earlier waves completed`,
      detail: `on ${list.format(before.flatMap((w) => w.rollouts.map((r) => name(r.targetId))))}`,
    });
  }

  const measured = before
    .flatMap((w) => w.rollouts.flatMap((rollout) => rollout.steps.map((step) => ({ rollout, step }))))
    .filter(({ step }) => step.checks.length > 0 && step.status !== "pending")
    .at(-1);
  if (measured) {
    const { rollout, step } = measured;
    const failed = step.checks.filter((c) => c.result === "fail").length;
    const waiting = step.checks.some((c) => c.result === "pending");
    const values = step.checks.flatMap((c) => {
      if (c.candidate === null) return [];
      const increase = formatIncrease(c);
      return [`${c.name} ${formatMeasure(c.candidate, c.unit)}${increase ? ` (${increase})` : ""}`];
    });
    lines.push({
      key: "checks",
      state: failed > 0 ? "danger" : waiting ? "active" : "success",
      label:
        failed > 0
          ? `${failed} ${failed === 1 ? "check" : "checks"} failed on ${name(rollout.targetId)}`
          : waiting
            ? `Checks still measuring on ${name(rollout.targetId)}`
            : `Every check passed on ${name(rollout.targetId)}`,
      detail: [`${rollout.strategy} ${stepLabel(rollout.strategy, step.weight)}`, ...values].join(" · "),
    });
  }

  for (const other of wave.gates) {
    if (other === gate) continue;
    const status = gateStatusOf(other);
    lines.push({ key: other.name, state: status.state, label: `${other.name} ${status.label.toLowerCase()}`, detail: status.detail });
  }

  return lines;
}

type DecisionPanelProps = {
  release: Release;
  /** The wave the approval gate holds. */
  wave: Wave;
  gate: Extract<Gate, { kind: "approval" }>;
  targets: Map<string, Target>;
};

/** What a person needs to approve a waiting wave: the gate, who may approve, the evidence, and what agents tried. */
export function DecisionPanel({ release, wave, gate, targets }: DecisionPanelProps) {
  const id = useId();
  const canApprove = release.availableActions.includes("approve");

  return (
    <Card as="article" aria-labelledby={`${id}-title`} className={styles.card}>
      <div className={styles.heading}>
        <Eyebrow>Decision</Eyebrow>
        <h2 id={`${id}-title`} className={styles.title}>
          {wave.name} is waiting for approval
        </h2>
      </div>

      <dl className={styles.facts}>
        <div className={styles.fact}>
          <dt>
            <Eyebrow>Gate</Eyebrow>
          </dt>
          <dd>{gate.name}</dd>
        </div>
        <div className={styles.fact}>
          <dt>
            <Eyebrow>Approvers</Eyebrow>
          </dt>
          <dd className={styles.mono}>{gate.approvers}</dd>
        </div>
        <div className={styles.fact}>
          <dt>
            <Eyebrow>You</Eyebrow>
          </dt>
          <dd>{canApprove ? "Can approve" : "Can't approve"}</dd>
        </div>
      </dl>

      <section className={styles.section} aria-labelledby={`${id}-evidence`}>
        <Eyebrow id={`${id}-evidence`}>Evidence</Eyebrow>
        <ul className={styles.lines}>
          {evidenceFor(release, wave, gate, targets).map(({ key, ...line }) => (
            <li key={key}>
              <Status size="sm" {...line} />
            </li>
          ))}
        </ul>
      </section>

      <section className={styles.section} aria-labelledby={`${id}-agents`}>
        <Eyebrow id={`${id}-agents`}>Agent attempts</Eyebrow>
        <AgentAttempts releaseId={release.id} />
      </section>
    </Card>
  );
}

/** Every action an agent took or tried on this release, with policy's answer: where agent boundaries show. */
function AgentAttempts({ releaseId }: { releaseId: string }) {
  const actions = useAgentActions();
  const now = useNow();

  if (actions.isPending) {
    return (
      <div className={styles.lines} aria-busy="true" aria-label="Loading agent attempts">
        {[1, 2].map((row) => (
          <div key={row} className={styles.attempt}>
            <Skeleton width="140px" height="12px" />
            <Skeleton width="90%" height="12px" />
          </div>
        ))}
      </div>
    );
  }

  if (actions.isError) {
    return (
      <Notice
        tone="danger"
        title="Couldn't load agent attempts"
        action={
          <Button size="sm" onClick={() => void actions.refetch()}>
            Try again
          </Button>
        }
      >
        {actions.error.message}
      </Notice>
    );
  }

  const attempts = actions.data.filter((a) => a.releaseId === releaseId);
  if (attempts.length === 0) {
    return (
      <EmptyState icon={<Bot />} title="No agent has acted on this release" size="sm">
        If an agent tries to approve, promote or pause it, the attempt and policy's answer show here.
      </EmptyState>
    );
  }

  return (
    <ul className={styles.lines}>
      {attempts.map((attempt) => (
        <li key={attempt.id} className={styles.attempt}>
          <div className={styles.attemptHead}>
            <ActorLabel actor={{ kind: "agent", id: attempt.agentId, name: attempt.agentId }} size="sm" />
            <time className={styles.time} dateTime={attempt.at} title={formatDayAndClock(attempt.at)}>
              {formatRelative(attempt.at, now)}
            </time>
          </div>
          <p className={styles.summary}>{attempt.summary}</p>
          {attempt.outcome === "denied" ? (
            <Status size="sm" state="warning" label="Denied by policy" detail={attempt.deniedReason ?? undefined} />
          ) : (
            <Status size="sm" state="success" label="Allowed by policy" />
          )}
        </li>
      ))}
    </ul>
  );
}
