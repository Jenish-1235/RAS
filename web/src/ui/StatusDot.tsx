import type { ComponentProps } from "react";
import { cx } from "../lib/cx";
import styles from "./StatusDot.module.css";

/**
 * idle: hollow ring. Nothing is happening yet.
 * active: blue dot with a soft halo. Work is in progress.
 * success: filled circle. Finished and healthy.
 * warning: diamond. Paused or degraded, no person needed yet.
 * danger: red square. Needs a person, or failed.
 */
export type StatusDotState = "idle" | "active" | "success" | "warning" | "danger";

type StatusDotProps = ComponentProps<"span"> & {
  state: StatusDotState;
};

/**
 * A few pixels of state beside a plain label. Each state has its own shape, so it never relies on color.
 * Hidden from assistive tech by default because the label next to it carries the meaning.
 */
export function StatusDot({ state, className, "aria-hidden": ariaHidden = true, ...rest }: StatusDotProps) {
  return <span className={cx(styles.dot, styles[state], className)} aria-hidden={ariaHidden} {...rest} />;
}
