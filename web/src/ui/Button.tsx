import { Slot } from "radix-ui";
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
  /** Shows a spinner in place of the label, keeps the width, and marks the button busy. */
  loading?: boolean;
  /** Styles the single child element instead, such as a router Link. */
  asChild?: boolean;
};

export function Button({
  variant = "secondary",
  size = "md",
  iconOnly = false,
  loading = false,
  asChild = false,
  className,
  children,
  disabled,
  type = "button",
  ...rest
}: ButtonProps) {
  const classes = cx(styles.button, styles[variant], styles[size], iconOnly && styles.iconOnly, className);

  if (asChild) {
    return (
      <Slot.Root className={classes} {...rest}>
        {children}
      </Slot.Root>
    );
  }

  return (
    <button type={type} className={classes} disabled={disabled || loading} aria-busy={loading || undefined} {...rest}>
      <span className={cx(styles.content, loading && styles.hidden)}>{children}</span>
      {loading && <span className={styles.spinner} aria-label="Loading" role="status" />}
    </button>
  );
}
