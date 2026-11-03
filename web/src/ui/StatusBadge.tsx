import styles from "./StatusBadge.module.css";

/**
 * attention: a person must act, or something failed. The only red in the UI.
 * active: moving right now. calm: done and healthy. muted: not started or halted.
 */
export type Tone = "attention" | "active" | "calm" | "muted";

type StatusBadgeProps = {
  tone: Tone;
  label: string;
};

/** A state shown by both color and words, so it never depends on color alone. */
export function StatusBadge({ tone, label }: StatusBadgeProps) {
  return (
    <span className={`${styles.badge} ${styles[tone]}`}>
      <span className={styles.dot} aria-hidden="true" />
      {label}
    </span>
  );
}
