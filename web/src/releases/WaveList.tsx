import { ChevronRight } from "lucide-react";
import { useState } from "react";
import type { Gate, Release, Target, Wave } from "../api/contract";
import { cx } from "../lib/cx";
import { formatDuration } from "../lib/format";
import { kindLabel } from "../targets/target";
import { Card } from "../ui/Card";
import { StatusDot, type StatusDotState } from "../ui/StatusDot";
import { ChecksTable } from "./ChecksTable";
import { gateStatusOf, waveStatusOf } from "./release";
import { StepTrack } from "./StepTrack";
import styles from "./WaveList.module.css";

type WaveListProps = {
  release: Release;
  targets: Map<string, Target>;
};

/** Every wave on one line each; open one to see its gates, steps and checks. */
export function WaveList({ release, targets }: WaveListProps) {
  return (
    <Card padding="none">
      {release.waves.map((wave) => (
        <WaveRow key={wave.name} wave={wave} targets={targets} />
      ))}
    </Card>
  );
}

function WaveRow({ wave, targets }: { wave: Wave; targets: Map<string, Target> }) {
  const [open, setOpen] = useState(false);
  const status = waveStatusOf(wave);
  const names = wave.rollouts.map((r) => targets.get(r.targetId)?.name ?? r.targetId).join(", ");
  const panelId = `wave-${wave.name}`;

  return (
    <div className={styles.wave}>
      <button type="button" className={styles.row} aria-expanded={open} aria-controls={panelId} onClick={() => setOpen(!open)}>
        <ChevronRight className={cx(styles.chevron, open && styles.open)} aria-hidden="true" />
        <span className={styles.name}>{wave.name}</span>
        <span className={styles.targets}>{names}</span>
        <span className={styles.state}>
          <StatusDot state={status.state} />
          {status.label}
        </span>
      </button>
      {open && (
        <div id={panelId} className={styles.detail}>
          {wave.gates.map((gate) => (
            <GateLine key={gate.name} gate={gate} />
          ))}
          {wave.rollouts.map((rollout) => {
            const target = targets.get(rollout.targetId);
            const evidence = rollout.steps.find((s) => s.status === "failed" || s.status === "active");
            return (
              <div key={rollout.targetId} className={styles.rollout}>
                <p className={styles.rolloutHead}>
                  <span className={styles.targetName}>{target?.name ?? rollout.targetId}</span>
                  <span className={styles.muted}>
                    {target && `${kindLabel[target.kind]} · `}
                    {rollout.strategy}
                  </span>
                </p>
                <StepTrack
                  strategy={rollout.strategy}
                  steps={rollout.steps}
                  target={target?.name ?? rollout.targetId}
                  halted={wave.status === "halted"}
                />
                {evidence && evidence.checks.length > 0 && <ChecksTable checks={evidence.checks} />}
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
}

/** A gate in one line: what it checks and how it went. */
function GateLine({ gate }: { gate: Gate }) {
  const status = gateStatusOf(gate);
  const what =
    gate.kind === "soak"
      ? `Soak for ${formatDuration(gate.seconds)}`
      : gate.kind === "approval"
        ? `Approval from ${gate.approvers}`
        : `Checks: ${gate.name}`;
  const state: StatusDotState = status.state;

  return (
    <p className={styles.gate}>
      <StatusDot state={state} />
      <span>{what}</span>
      <span className={styles.muted}>{status.detail ?? status.label}</span>
    </p>
  );
}
