import type { Wave } from "../api/contract";
import { cx } from "../lib/cx";
import { waveProgress } from "./release";
import styles from "./WaveBar.module.css";

/** A release's progress in one thin bar: one segment per wave, filled as far as the wave has got. */
export function WaveBar({ waves }: { waves: Wave[] }) {
  const summary = waves.map((w) => `${w.name} ${w.status === "progressing" ? `${waveProgress(w)}%` : w.status.replace("-", " ")}`);

  return (
    <span className={styles.bar} role="img" aria-label={summary.join(", ")}>
      {waves.map((wave) => (
        <span key={wave.name} className={cx(styles.segment, styles[wave.status])}>
          <span className={styles.fill} style={{ width: `${waveProgress(wave)}%` }} />
        </span>
      ))}
    </span>
  );
}
