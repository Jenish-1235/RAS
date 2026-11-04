import type { ReactNode } from "react";
import { cx } from "../lib/cx";
import styles from "./Badge.module.css";

/**
 * neutral: the default. Counts, rings, plain facts.
 * accent: needs a person or failed. Counts as the view's one red moment.
 * success, warning, info: healthy, degraded, in progress.
 */
export type BadgeTone = "neutral" | "accent" | "success" | "warning" | "info";

type BadgeProps = {
  tone?: BadgeTone;
  /** A small tone-colored dot before the text. */
  dot?: boolean;
  /** Adds a breathing halo to the dot. Only for genuinely live states. Implies dot. */
  pulse?: boolean;
  className?: string;
  children: ReactNode;
};

/** A compact, non-interactive tag for a short fact beside a name: a state, a ring, a count. The words carry the meaning; the tint only supports them. */
export function Badge({ tone = "neutral", dot = false, pulse = false, className, children }: BadgeProps) {
  return (
    <span className={cx(styles.badge, styles[tone], className)}>
      {(dot || pulse) && <span className={cx(styles.dot, pulse && styles.pulse)} aria-hidden="true" />}
      {children}
    </span>
  );
}
