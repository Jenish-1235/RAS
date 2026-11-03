import { cx } from "../lib/cx";
import styles from "./Skeleton.module.css";

export type SkeletonRadius = "sm" | "md" | "full";

type SkeletonProps = {
  /** Any CSS length, such as "160px" or "60%". Defaults to the full width. */
  width?: string;
  /** Any CSS length. Defaults to one line of the surrounding text. */
  height?: string;
  radius?: SkeletonRadius;
  className?: string;
};

/**
 * A placeholder block shown while content loads. Size it like the content it stands in for.
 * It is hidden from assistive technology: the container it sits in sets aria-busy and a label.
 */
export function Skeleton({ width, height, radius = "sm", className }: SkeletonProps) {
  return <span className={cx(styles.skeleton, styles[radius], className)} style={{ width, height }} aria-hidden="true" />;
}
