import type { ReactNode } from "react";
import styles from "./VisuallyHidden.module.css";

/** Text for screen readers that would only repeat what sighted people already see. */
export function VisuallyHidden({ children }: { children: ReactNode }) {
  return <span className={styles.hidden}>{children}</span>;
}
