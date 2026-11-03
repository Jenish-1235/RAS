import type { Gate, Wave, WaveRollout } from "../api/contract";
import { StatusBadge } from "../ui/StatusBadge";
import { VisuallyHidden } from "../ui/VisuallyHidden";
import { ChecksTable } from "./ChecksTable";
import { minutes, stepLabel } from "./format";
import { gateStatus, stepMark, waveStatus } from "./status";
import styles from "./WaveCard.module.css";

type WaveCardProps = {
  wave: Wave;
  targetName: (targetId: string) => string;
};

/** One wave: the gates it waits behind, then its progress on each target. */
export function WaveCard({ wave, targetName }: WaveCardProps) {
  const status = waveStatus[wave.status];

  return (
    <article className={styles.wave}>
      <header className={styles.header}>
        <h2 className={styles.name}>{wave.name}</h2>
        <StatusBadge tone={status.tone} label={status.label} />
      </header>
      {wave.gates.map((g) => (
        <GateRow key={g.name} gate={g} />
      ))}
      {wave.rollouts.map((r) => (
        <RolloutRow key={r.targetId} rollout={r} name={targetName(r.targetId)} />
      ))}
    </article>
  );
}

function GateRow({ gate }: { gate: Gate }) {
  const status = gateStatus[gate.status];

  return (
    <div className={styles.row}>
      <div className={styles.rowHead}>
        <span className={styles.label}>Gate · {gate.name}</span>
        <span className={styles.detail}>{describeGate(gate)}</span>
        <StatusBadge tone={status.tone} label={status.label} />
      </div>
      {gate.kind === "metric" && <ChecksTable checks={gate.checks} caption="Gate checks" />}
    </div>
  );
}

function describeGate(gate: Gate): string {
  switch (gate.kind) {
    case "soak":
      return `Soak ${minutes(gate.elapsedSeconds)} of ${minutes(gate.seconds)} min`;
    case "metric":
      return `${gate.checks.length} metric checks`;
    case "approval":
      return gate.approvedBy ? `Approved by ${gate.approvedBy.name}` : `Approval from ${gate.approvers}`;
  }
}

function RolloutRow({ rollout, name }: { rollout: WaveRollout; name: string }) {
  const status = waveStatus[rollout.status];
  const evidence = rollout.steps.find((s) => s.status === "active" || s.status === "failed");

  return (
    <div className={styles.row}>
      <div className={styles.rowHead}>
        <span className={styles.label}>{name}</span>
        <span className={styles.detail}>{rollout.strategy === "blue-green" ? "Blue-green" : "Canary"}</span>
        <StatusBadge tone={status.tone} label={status.label} />
      </div>
      <ol className={styles.steps} aria-label={`Steps on ${name}`}>
        {rollout.steps.map((s) => {
          const label = stepLabel(rollout.strategy, s.weight);
          return (
            <li key={s.weight} className={`${styles.step} ${styles[s.status]}`} title={`Hold ${minutes(s.holdSeconds)} min`}>
              <span aria-hidden="true">{stepMark[s.status]}</span> {label}
              <VisuallyHidden> {s.status}</VisuallyHidden>
            </li>
          );
        })}
      </ol>
      {evidence && evidence.checks.length > 0 && (
        <ChecksTable checks={evidence.checks} caption={`Checks at ${stepLabel(rollout.strategy, evidence.weight)}`} />
      )}
    </div>
  );
}
