import type { ComponentProps } from "react";
import { cx } from "../lib/cx";
import styles from "./Button.module.css";

/**
 * primary: the one red action on a view. At most one per view.
 * neutral: strong but quiet; most confirm actions.
 * secondary: the default.
 * ghost: low emphasis and utility actions.
 * danger: destructive intent. Tinted until hover; pair it with a confirmation.
 */
export type ButtonVariant = "primary" | "neutral" | "secondary" | "ghost" | "danger";
export type ButtonSize = "sm" | "md" | "lg";

type ButtonProps = ComponentProps<"button"> & {
  variant?: ButtonVariant;
  size?: ButtonSize;
  /** Square, for a lone icon. Needs an aria-label. */
  iconOnly?: boolean;
  /**
   * Shows a spinner over the label, keeps the width and the accessible name, and
   * marks the button busy. It stays focusable and ignores clicks until done.
   */
  loading?: boolean;
};

/** Any action that does something, as opposed to navigating. Name the consequence in the label. */
export function Button({
  variant = "secondary",
  size = "md",
  iconOnly = false,
  loading = false,
  className,
  children,
  type = "button",
  onClick,
  ...rest
}: ButtonProps) {
  return (
    <button
      type={type}
      className={cx(styles.button, styles[variant], styles[size], iconOnly && styles.iconOnly, className)}
      aria-disabled={loading || undefined}
      aria-busy={loading || undefined}
      onClick={loading ? (e) => e.preventDefault() : onClick}
      {...rest}
    >
      <span className={cx(styles.content, loading && styles.hidden)}>{children}</span>
      {loading && <span className={styles.spinner} aria-hidden="true" />}
    </button>
  );
}
