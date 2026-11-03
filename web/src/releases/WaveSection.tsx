import { ChevronDown } from "lucide-react";
import { useId, useState } from "react";
import type { Gate, ReleaseEvent, Strategy, Target, Wave, WaveRollout, WaveStatus } from "../api/contract";
import { cx } from "../lib/cx";
import { formatDayAndClock, formatRelative } from "../lib/format";
import { useNow } from "../lib/useNow";
import { Button } from "../ui/Button";
import { Card } from "../ui/Card";
import { Eyebrow } from "../ui/Eyebrow";
import { Status } from "../ui/Status";
import type { StatusDotState } from "../ui/StatusDot";
import { ActorLabel } from "./ActorLabel";
import { ChecksTable } from "./ChecksTable";
import { gateStatusOf, stepLabel, waveStatusOf } from "./release";
import { StepTrack } from "./StepTrack";
import styles from "./WaveSection.module.css";

const providers: Record<Target["provider"], string> = { aws: "AWS", gcp: "GCP", azure: "Azure", "on-prem": "On-prem" };
const strategies: Record<Strategy, string> = { canary: "Canary", "blue-green": "Blue-green" };
const gateKinds: Record<Gate["kind"], string> = { soak: "Soak", metric: "Metric", approval: "Approval" };

const rolloutStatus: Record<WaveStatus, { state: StatusDotState; label: string }> = {
  pending: { state: "idle", label: "Not started" },
  progressing: { state: "active", label: "In progress" },
  completed: { state: "success", label: "Completed" },
  "rolled-back": { state: "danger", label: "Rolled back" },
  halted: { state: "warning", label: "Halted" },
};

type WaveSectionProps = {
  wave: Wave;
  /** 1-based, for "Wave 2 of 3". */
  position: number;
  count: number;
  targets: Map<string, Target>;
  /** The release's ledger, for when an approval was given. Undefined while it loads. */
  events: ReleaseEvent[] | undefined;
};

/** One wave of a release: its gates, then each target's steps and the checks of the step that matters now. */
export function WaveSection({ wave, position, count, targets, events }: WaveSectionProps) {
  // Finished waves are history; the running, waiting or failed one is what a person came to read.
  const [open, setOpen] = useState(wave.status !== "completed");
  const id = useId();
  const names = wave.rollouts.map((r) => targets.get(r.targetId)?.name ?? r.targetId);
  const steps = wave.rollouts.flatMap((r) => r.steps);
  const passed = steps.filter((s) => s.status === "passed").length;

  return (
    <Card as="article" padding="none" aria-labelledby={`${id}-name`}>
      <header className={styles.header}>
        <div className={styles.heading}>
          <Eyebrow>
            Wave {position} of {count}
          </Eyebrow>
          <h2 id={`${id}-name`} className={styles.name}>
            {wave.name}
          </h2>
        </div>
        <Status {...waveStatusOf(wave)} className={styles.status} />
        <span className={styles.count}>
          {names.length} {names.length === 1 ? "target" : "targets"}
        </span>
        <Button variant="ghost" size="sm" aria-expanded={open} aria-controls={`${id}-body`} onClick={() => setOpen(!open)}>
          Details
          <ChevronDown aria-hidden="true" className={cx(styles.chevron, open && styles.open)} />
        </Button>
      </header>
      {!open && (
        <p className={styles.summary}>
          <span className={styles.mono}>{names.join(", ")}</span> ·{" "}
          <span className={styles.mono}>
            {passed} of {steps.length}
          </span>{" "}
          steps passed
        </p>
      )}
      <div id={`${id}-body`} hidden={!open}>
        {wave.gates.length > 0 && (
          <section className={styles.block} aria-labelledby={`${id}-gates`}>
            <Eyebrow id={`${id}-gates`}>Gates before {wave.name}</Eyebrow>
            <ul className={styles.gates}>
              {wave.gates.map((gate) => (
                <GateItem key={gate.name} gate={gate} events={events} />
              ))}
            </ul>
          </section>
        )}
        {wave.rollouts.map((rollout) => (
          <RolloutItem
            key={rollout.targetId}
            rollout={rollout}
            target={targets.get(rollout.targetId)}
            waveStatus={wave.status}
          />
        ))}
      </div>
    </Card>
  );
}

/**
 * The contract has no approval time yet, so it comes from the ledger: the one
 * gate.approved event by the approver. With more than one, it can't be told
 * which gate each was for, so no time is shown rather than a wrong one.
 */
function approvedAt(gate: Extract<Gate, { kind: "approval" }>, events: ReleaseEvent[] | undefined): string | undefined {
  const approver = gate.approvedBy;
  if (!approver || !events) return undefined;
  const matches = events.filter((e) => e.type === "gate.approved" && e.actor.id === approver.id);
  return matches.length === 1 ? matches[0].at : undefined;
}

function GateItem({ gate, events }: { gate: Gate; events: ReleaseEvent[] | undefined }) {
  const now = useNow();
  // The detail line would repeat what the gate shows below it, so only the state and label.
  const { state, label } = gateStatusOf(gate);
  const approved = gate.kind === "approval" ? approvedAt(gate, events) : undefined;

  return (
    <li className={styles.gate}>
      <div className={styles.gateHead}>
        <span className={styles.gateName}>{gate.name}</span>
        <Eyebrow>{gateKinds[gate.kind]}</Eyebrow>
        <Status size="sm" state={state} label={label} className={styles.gateStatus} />
      </div>
      {gate.kind === "soak" && <Soak gate={gate} />}
      {gate.kind === "metric" && <ChecksTable checks={gate.checks} />}
      {gate.kind === "approval" && (
        <dl className={styles.facts}>
          <div className={styles.fact}>
            <dt>
              <Eyebrow>Approvers</Eyebrow>
            </dt>
            <dd className={styles.mono}>{gate.approvers}</dd>
          </div>
          <div className={styles.fact}>
            <dt>
              <Eyebrow>Approved by</Eyebrow>
            </dt>
            <dd className={styles.approvedBy}>
              {gate.approvedBy ? (
                <>
                  <ActorLabel actor={gate.approvedBy} size="sm" />
                  {approved && (
                    <time className={styles.time} dateTime={approved} title={formatDayAndClock(approved)}>
                      {formatRelative(approved, now)}
                    </time>
                  )}
                </>
              ) : (
                <span className={styles.nobody}>Nobody yet</span>
              )}
            </dd>
          </div>
        </dl>
      )}
    </li>
  );
}

function Soak({ gate }: { gate: Extract<Gate, { kind: "soak" }> }) {
  const elapsed = Math.min(gate.elapsedSeconds, gate.seconds);
  const text = `${Math.floor(elapsed / 60)} of ${Math.round(gate.seconds / 60)} min`;
  const percent = gate.seconds === 0 ? 100 : (elapsed / gate.seconds) * 100;

  return (
    <div className={styles.soak}>
      <div
        role="progressbar"
        aria-label={`${gate.name} soak`}
        aria-valuemin={0}
        aria-valuemax={gate.seconds}
        aria-valuenow={elapsed}
        aria-valuetext={text}
        className={cx(styles.meter, gate.status === "evaluating" && styles.running)}
      >
        <span className={styles.fill} style={{ width: `${percent}%` }} />
      </div>
      <span className={styles.mono}>{text}</span>
    </div>
  );
}

function RolloutItem({
  rollout,
  target,
  waveStatus,
}: {
  rollout: WaveRollout;
  target: Target | undefined;
  waveStatus: WaveStatus;
}) {
  const name = target?.name ?? rollout.targetId;
  const focus = rollout.steps.find((s) => s.status === "active" || s.status === "failed");
  // Only worth a line when this target differs from its wave, as a halted target in a running wave would.
  const own = rollout.status !== waveStatus ? rolloutStatus[rollout.status] : undefined;

  return (
    <section className={styles.block} aria-label={`Rollout on ${name}`}>
      <div className={styles.rolloutHead}>
        <span className={styles.target}>{name}</span>
        {target && (
          <span className={styles.where}>
            {providers[target.provider]} · {target.region}
          </span>
        )}
        <span className={styles.strategy}>{strategies[rollout.strategy]}</span>
        {own && <Status size="sm" {...own} className={styles.rolloutStatus} />}
      </div>
      <StepTrack strategy={rollout.strategy} steps={rollout.steps} target={name} />
      {focus && <ChecksTable checks={focus.checks} caption={`Checks at ${stepLabel(rollout.strategy, focus.weight)}`} />}
    </section>
  );
}
