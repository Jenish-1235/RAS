import type { HTMLAttributes } from "react";
import { cx } from "../lib/cx";
import styles from "./Eyebrow.module.css";

type EyebrowProps = HTMLAttributes<HTMLParagraphElement> & {
  /** Leads with a quiet "/" for section eyebrows. Decorative, so screen readers skip it. */
  slash?: boolean;
};

/** A mono uppercase label: section eyebrows above a title, and metadata labels above a value. */
export function Eyebrow({ slash = false, className, children, ...rest }: EyebrowProps) {
  return (
    <p className={cx(styles.eyebrow, className)} {...rest}>
      {slash && (
        <span className={styles.slash} aria-hidden="true">
          /
        </span>
      )}
      {children}
    </p>
  );
}
