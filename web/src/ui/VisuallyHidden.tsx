import { VisuallyHidden as RadixVisuallyHidden } from "radix-ui";
import type { ComponentProps } from "react";

/**
 * Text for screen readers only, such as a label for something shown visually or a
 * live announcement. Pass aria-live="polite" to announce changes.
 */
export function VisuallyHidden({ children, ...rest }: ComponentProps<"span">) {
  return <RadixVisuallyHidden.Root {...rest}>{children}</RadixVisuallyHidden.Root>;
}
