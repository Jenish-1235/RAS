import { CircleAlert } from "lucide-react";
import type { ComponentProps } from "react";
import { cx } from "../lib/cx";
import { useFieldControl } from "./Field";
import styles from "./Input.module.css";

export type InputSize = "md" | "lg";

type InputProps = Omit<ComponentProps<"input">, "size"> & {
  size?: InputSize;
  /** Geist Mono, for technical values such as digests, URLs and IDs. */
  mono?: boolean;
};

/**
 * A single-line text input. Put it inside a Field for its label, hint and
 * error. className styles the outer box, so it sets width and layout.
 */
export function Input({
  size = "md",
  mono = false,
  className,
  id,
  "aria-describedby": describedBy,
  "aria-invalid": ariaInvalid,
  ...rest
}: InputProps) {
  const field = useFieldControl();
  const invalid = Boolean(field?.invalid) || (ariaInvalid !== undefined && ariaInvalid !== false && ariaInvalid !== "false");
  const describedByIds = [field?.describedBy, describedBy].filter(Boolean).join(" ") || undefined;
  // Inside a Field the alert sits on the Field's error line, next to the words.
  const showAlert = invalid && !field?.invalid;

  return (
    <span className={cx(styles.root, className)}>
      <input
        // Inside a Field the Field owns the id, so its label always points here.
        id={field?.id ?? id}
        className={cx(styles.control, styles[size], mono && styles.mono, showAlert && styles.withAlert)}
        aria-describedby={describedByIds}
        aria-invalid={invalid || undefined}
        {...rest}
      />
      {showAlert && <CircleAlert className={styles.alert} aria-hidden="true" />}
    </span>
  );
}
