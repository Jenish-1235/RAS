import type { Step, StepStatus, Strategy } from "../api/contract";
import { cx } from "../lib/cx";
import { formatDuration } from "../lib/format";
import { stepLabel } from "./release";
import styles from "./StepTrack.module.css";

const words: Record<StepStatus, string> = {
  passed: "passed",
  active: "running",
  failed: "failed",
  pending: "pending",
};

function hold(step: Step): string {
  if (step.holdSeconds === 0) return "no hold";
  const duration = formatDuration(step.holdSeconds);
  switch (step.status) {
    case "passed":
      return `held ${duration}`;
    case "active":
      return `holding ${duration}`;
    case "failed":
      return `failed during its ${duration} hold`;
    case "pending":
      return `will hold ${duration}`;
  }
}

type StepTrackProps = {
  strategy: Strategy;
  steps: Step[];
  /** The target's name, for the list's accessible name. */
  target: string;
};

/** One target's steps as segments: solid when passed, live when running, hatched when failed, hollow when pending. */
export function StepTrack({ strategy, steps, target }: StepTrackProps) {
  return (
    <ol className={styles.track} aria-label={`Steps on ${target}`}>
      {steps.map((step, i) => {
        const label = stepLabel(strategy, step.weight);
        return (
          // Steps have no id; their position is their identity.
          <li key={i} className={cx(styles.step, styles[step.status])} title={`${label} · ${hold(step)}`}>
            <span className={styles.bar} aria-hidden="true" />
            <span className={styles.text}>
              <span className={styles.label}>{label}</span>
              <span className={styles.word}>{words[step.status]}</span>
              <span className={styles.srOnly}>, {hold(step)}</span>
            </span>
          </li>
        );
      })}
    </ol>
  );
}
