import type { ReleaseStage } from "../api/contract";
import { cx } from "../lib/cx";
import { stageProgress } from "./release";
import styles from "./StageBar.module.css";

/** A release's progress in one thin bar: one segment per stage, filled as far as the stage has got. */
export function StageBar({ stages }: { stages: ReleaseStage[] }) {
  const summary = stages.map((w) => `${w.name} ${w.status === "progressing" ? `${stageProgress(w)}%` : w.status.replace("-", " ")}`);

  return (
    <span className={styles.bar} role="img" aria-label={summary.join(", ")}>
      {stages.map((stage) => (
        <span key={stage.name} className={cx(styles.segment, styles[stage.status])}>
          <span className={styles.fill} style={{ width: `${stageProgress(stage)}%` }} />
        </span>
      ))}
    </span>
  );
}
