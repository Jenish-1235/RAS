import type { Release, ReleaseStage } from "../api/contract";
import { cx } from "../lib/cx";
import { waitingApproval, stageProgress } from "./release";
import styles from "./StageTrack.module.css";

/** Where each stage stands, in a word. */
function stateOf(stage: ReleaseStage, release: Release): string {
  if (waitingApproval(release)?.stage === stage) return "Needs approval";
  switch (stage.status) {
    case "completed":
      return "Done";
    case "progressing":
      return `${stageProgress(stage)}%`;
    case "rolled-back":
      return "Rolled back";
    case "halted":
      return "Won't run";
    case "pending":
      return "Not started";
    case "skipped":
      return "Skipped";
  }
}

/** The release's stages side by side: how far each has got, and where it stands. */
export function StageTrack({ release }: { release: Release }) {
  return (
    <ol className={styles.track} aria-label="Stages">
      {release.stages.map((stage) => (
        <li key={stage.name} className={cx(styles.stage, styles[stage.status])}>
          <span className={styles.segment} aria-hidden="true">
            <span className={styles.fill} style={{ width: `${stageProgress(stage)}%` }} />
          </span>
          <span className={styles.name}>{stage.name}</span>
          <span className={styles.state}>{stateOf(stage, release)}</span>
        </li>
      ))}
    </ol>
  );
}
