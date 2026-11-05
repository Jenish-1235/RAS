import { ChevronRight } from "lucide-react";
import { useState } from "react";
import type { Gate, Release, Target, ReleaseStage } from "../api/contract";
import { cx } from "../lib/cx";
import { formatDuration } from "../lib/format";
import { kindLabel } from "../targets/target";
import { Card } from "../ui/Card";
import { StatusDot, type StatusDotState } from "../ui/StatusDot";
import { ChecksTable } from "./ChecksTable";
import { gateStatusOf, stageStatusOf } from "./release";
import { StepTrack } from "./StepTrack";
import styles from "./StageList.module.css";

type WaveListProps = {
  release: Release;
  targets: Map<string, Target>;
};

/** Every stage on one line each; open one to see its gates, steps and checks. */
export function StageList({ release, targets }: WaveListProps) {
  return (
    <Card padding="none">
      {release.stages.map((stage) => (
        <StageRow key={stage.name} stage={stage} targets={targets} />
      ))}
    </Card>
  );
}

function StageRow({ stage, targets }: { stage: ReleaseStage; targets: Map<string, Target> }) {
  const [open, setOpen] = useState(false);
  const status = stageStatusOf(stage);
  const names = stage.rollouts.map((r) => targets.get(r.targetId)?.name ?? r.targetId).join(", ");
  const panelId = `stage-${stage.name}`;

  return (
    <div className={styles.stage}>
      <button type="button" className={styles.row} aria-expanded={open} aria-controls={panelId} onClick={() => setOpen(!open)}>
        <ChevronRight className={cx(styles.chevron, open && styles.open)} aria-hidden="true" />
        <span className={styles.name}>{stage.name}</span>
        <span className={styles.targets}>{names}</span>
        <span className={styles.state}>
          <StatusDot state={status.state} />
          {status.label}
        </span>
      </button>
      {open && (
        <div id={panelId} className={styles.detail}>
          {stage.gates.map((gate) => (
            <GateLine key={gate.name} gate={gate} />
          ))}
          {stage.rollouts.map((rollout) => {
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
                  halted={stage.status === "halted"}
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

function gateLabel(gate: Gate): string {
  switch (gate.kind) {
    case "soak":
      return `Soak for ${formatDuration(gate.seconds)}`;
    case "tests":
      return `Tests: ${gate.job}`;
    case "requires":
      return `After ${gate.environments.join(" and ")}`;
    case "approval":
      return `Approval from ${gate.approvers}`;
  }
}

/** A gate in one line: what it checks and how it went. */
function GateLine({ gate }: { gate: Gate }) {
  const status = gateStatusOf(gate);
  const what = gateLabel(gate);
  const state: StatusDotState = status.state;

  return (
    <p className={styles.gate}>
      <StatusDot state={state} />
      <span>
        {what}
        {gate.from === "environment" && <span className={styles.muted}> (environment rule)</span>}
      </span>
      <span className={styles.muted}>
        {gate.kind === "tests" && gate.runUrl ? (
          <a href={gate.runUrl} target="_blank" rel="noreferrer" className={styles.link}>
            {status.label} · see the run
          </a>
        ) : (
          (status.detail ?? status.label)
        )}
      </span>
    </p>
  );
}
