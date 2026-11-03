import { Fragment } from "react";
import type { Gate, GateStatus, Target, Wave } from "../api/contract";
import { cx } from "../lib/cx";
import { StatusDot } from "../ui/StatusDot";
import { VisuallyHidden } from "../ui/VisuallyHidden";
import { gateStatusOf, waveStatusOf } from "./release";
import styles from "./WaveRail.module.css";

type WaveRailProps =
  /** One line for a list row: wave names may truncate. */
  | { variant: "compact"; waves: Wave[] }
  /** The release detail rail: each wave's state, step and targets. Below 480 px it becomes a vertical list. */
  | { variant: "full"; waves: Wave[]; targets: Target[] };

const gateClass: Record<GateStatus, string> = {
  pending: styles.gatePending,
  evaluating: styles.gateEvaluating,
  "waiting-for-approval": styles.gateWaiting,
  passed: styles.gatePassed,
  failed: styles.gateFailed,
};

// The line stays silver into a rolled-back wave: the wave was reached, and its red node carries the failure.
function connectorClass(into: Wave): string {
  if (into.status === "completed" || into.status === "progressing" || into.status === "rolled-back") return styles.intoReached;
  return styles.intoAhead;
}

/** The line into a wave, with the gates that must pass before it sitting on the line. */
function Connector({ into, captions }: { into: Wave; captions: boolean }) {
  return (
    <span className={cx(styles.connector, connectorClass(into))}>
      <span className={styles.segment} />
      {into.gates.map((gate) => (
        <Fragment key={gate.name}>
          <span className={cx(styles.gate, gateClass[gate.status])}>
            {captions && (
              <span className={styles.caption} title={gate.name}>
                {gate.name}
              </span>
            )}
            <span className={styles.diamondBox}>
              <span className={styles.diamond} />
            </span>
          </span>
          <span className={styles.segment} />
        </Fragment>
      ))}
    </span>
  );
}

function sentence(label: string, detail: string | undefined): string {
  return detail ? `${label.toLowerCase()}, ${detail}` : label.toLowerCase();
}

function describeGate(gate: Gate): string {
  const status = gateStatusOf(gate);
  return `Gate ${gate.name}: ${sentence(status.label, status.detail)}.`;
}

/** The release's waves in order, with their gates on the lines between them. */
export function WaveRail(props: WaveRailProps) {
  const { waves } = props;
  if (props.variant === "compact") {
    const summary = waves.map((w) => `${w.name} ${waveStatusOf(w).label.toLowerCase()}`).join(", ");
    return (
      <div role="img" aria-label={summary} className={styles.compact}>
        {waves.map((wave, i) => (
          <Fragment key={wave.name}>
            {(i > 0 || wave.gates.length > 0) && <Connector into={wave} captions={false} />}
            <span className={styles.wave}>
              <StatusDot state={waveStatusOf(wave).state} />
              <span className={styles.name}>{wave.name}</span>
            </span>
          </Fragment>
        ))}
      </div>
    );
  }

  const names = new Map(props.targets.map((t) => [t.id, t.name]));
  const first = waves[0];
  const hasGates = waves.some((w) => w.gates.length > 0);

  return (
    <div className={styles.scroller} tabIndex={0} role="region" aria-label="Wave rail">
      <div className={cx(styles.full, hasGates && styles.withGates)}>
        {first && first.gates.length > 0 && (
          <div className={styles.track} aria-hidden="true">
            <Connector into={first} captions />
          </div>
        )}
        <ol className={styles.waves} aria-label="Waves">
          {waves.map((wave, i) => {
            const status = waveStatusOf(wave);
            const next = waves[i + 1];
            // A running wave reads best as its step ("canary 50%"); the step is already its detail.
            const stepOnly = wave.status === "progressing" && status.detail;
            const targetNames = wave.rollouts.map((r) => names.get(r.targetId) ?? r.targetId);
            return (
              <li key={wave.name} className={styles.item}>
                <div className={styles.track} aria-hidden="true">
                  <span className={styles.nodeBox}>
                    <StatusDot state={status.state} className={styles.node} />
                  </span>
                  {next && <Connector into={next} captions />}
                </div>
                <div className={styles.text} aria-hidden="true">
                  <span className={styles.waveName}>{wave.name}</span>
                  <span className={styles.state}>{stepOnly || status.label}</span>
                  {!stepOnly && status.detail && <span className={styles.detail}>{status.detail}</span>}
                  <span className={styles.targets}>
                    {targetNames.map((name) => (
                      <span key={name}>{name}</span>
                    ))}
                  </span>
                </div>
                <VisuallyHidden>
                  {wave.gates.map(describeGate).join(" ")} Wave {i + 1} of {waves.length}, {wave.name}:{" "}
                  {sentence(status.label, status.detail)}. Targets: {targetNames.join(", ")}.
                </VisuallyHidden>
              </li>
            );
          })}
        </ol>
      </div>
    </div>
  );
}
