import { CircleAlert } from "lucide-react";
import { createContext, useContext, useId, type ReactNode } from "react";
import styles from "./Field.module.css";

type FieldControl = {
  id: string;
  /** The ids of the aside and of the hint or the error, whichever is showing, space-separated. */
  describedBy: string | undefined;
  invalid: boolean;
};

const FieldContext = createContext<FieldControl | null>(null);

/** For a control inside a Field: its id, description and invalid state. Null outside a Field. */
export function useFieldControl(): FieldControl | null {
  return useContext(FieldContext);
}

type FieldProps = {
  /** Always visible. A placeholder never stands in for it. */
  label: ReactNode;
  hint?: ReactNode;
  /** Says how to recover. Replaces the hint and marks the control invalid. */
  error?: ReactNode;
  /** Sits at the end of the label row, such as a character count. */
  aside?: ReactNode;
  children: ReactNode;
};

/**
 * Wraps one form control with its label, a hint and an error. Use it for every
 * labelled input. The control picks up its id, description and invalid state
 * from the Field, so Input needs no wiring.
 */
export function Field({ label, hint, error, aside, children }: FieldProps) {
  const id = useId();
  const hintId = `${id}-hint`;
  const errorId = `${id}-error`;
  const asideId = `${id}-aside`;
  const invalid = Boolean(error);
  // Not a live region: a count would announce after every keystroke. It is read on focus instead.
  const describedBy =
    [aside ? asideId : undefined, invalid ? errorId : hint ? hintId : undefined].filter(Boolean).join(" ") || undefined;

  return (
    <FieldContext.Provider value={{ id, describedBy, invalid }}>
      <div className={styles.field}>
        <div className={styles.labelRow}>
          <label htmlFor={id} className={styles.label}>
            {label}
          </label>
          {aside && (
            <span id={asideId} className={styles.aside}>
              {aside}
            </span>
          )}
        </div>
        {children}
        {invalid ? (
          <p id={errorId} className={styles.error}>
            <CircleAlert aria-hidden="true" />
            <span>{error}</span>
          </p>
        ) : (
          hint && (
            <p id={hintId} className={styles.hint}>
              {hint}
            </p>
          )
        )}
      </div>
    </FieldContext.Provider>
  );
}
