import type { ReactElement, ReactNode } from "react";
import { cx } from "../lib/cx";
import styles from "./EmptyState.module.css";

export type EmptyStateSize = "md" | "sm";

type EmptyStateProps = {
  /** A lucide icon element. It is decorative and hidden from assistive technology. */
  icon: ReactElement;
  title: string;
  /** Why it is empty and what to do next. */
  children: ReactNode;
  /** The next step, usually one Button. */
  action?: ReactNode;
  /** sm is the compact version for inside a card. */
  size?: EmptyStateSize;
};

/**
 * A centered message for a list or panel with nothing to show. Use different words for
 * "nothing yet" (say how things get here) and "nothing matches" (say how to widen the search).
 */
export function EmptyState({ icon, title, children, action, size = "md" }: EmptyStateProps) {
  return (
    <div className={cx(styles.empty, styles[size])}>
      <span className={styles.icon} aria-hidden="true">
        {icon}
      </span>
      <p className={styles.title}>{title}</p>
      <div className={styles.body}>{children}</div>
      {action && <div className={styles.action}>{action}</div>}
    </div>
  );
}
