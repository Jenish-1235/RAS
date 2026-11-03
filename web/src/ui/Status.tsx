import type { ReactNode } from "react";
import { cx } from "../lib/cx";
import { StatusDot, type StatusDotState } from "./StatusDot";
import styles from "./Status.module.css";

export type StatusSize = "sm" | "md";

type StatusProps = {
  state: StatusDotState;
  /** What is true now, in plain words: "Needs approval". Never colored; the dot carries the color. */
  label: string;
  /** Where and why: "ring-2 · approval from @release-managers". */
  detail?: ReactNode;
  /** sm for dense rows such as tables. */
  size?: StatusSize;
  className?: string;
};

/** The two-line status pattern: a shaped dot, a plain label, and an optional muted detail line. Use it wherever a release, wave or target reports its state. */
export function Status({ state, label, detail, size = "md", className }: StatusProps) {
  return (
    <div className={cx(styles.status, styles[size], className)}>
      <span className={styles.dotCell}>
        <StatusDot state={state} />
      </span>
      <span className={styles.label}>{label}</span>
      {detail && <span className={styles.detail}>{detail}</span>}
    </div>
  );
}
