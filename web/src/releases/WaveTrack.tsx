import type { Release, Wave } from "../api/contract";
import { cx } from "../lib/cx";
import { waitingApproval, waveProgress } from "./release";
import styles from "./WaveTrack.module.css";

/** Where each wave stands, in a word. */
function stateOf(wave: Wave, release: Release): string {
  if (waitingApproval(release)?.wave === wave) return "Needs approval";
  switch (wave.status) {
    case "completed":
      return "Done";
    case "progressing":
      return `${waveProgress(wave)}%`;
    case "rolled-back":
      return "Rolled back";
    case "halted":
      return "Won't run";
    case "pending":
      return "Not started";
  }
}

/** The release's waves side by side: how far each has got, and where it stands. */
export function WaveTrack({ release }: { release: Release }) {
  return (
    <ol className={styles.track} aria-label="Waves">
      {release.waves.map((wave) => (
        <li key={wave.name} className={cx(styles.wave, styles[wave.status])}>
          <span className={styles.segment} aria-hidden="true">
            <span className={styles.fill} style={{ width: `${waveProgress(wave)}%` }} />
          </span>
          <span className={styles.name}>{wave.name}</span>
          <span className={styles.state}>{stateOf(wave, release)}</span>
        </li>
      ))}
    </ol>
  );
}
