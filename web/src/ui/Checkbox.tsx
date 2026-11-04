import { Check } from "lucide-react";
import { Checkbox as RadixCheckbox } from "radix-ui";
import { useId, type ReactNode } from "react";
import { cx } from "../lib/cx";
import styles from "./Checkbox.module.css";

type CheckboxProps = {
  checked: boolean;
  onCheckedChange: (checked: boolean) => void;
  /** Always visible; the whole row toggles the box. */
  label: ReactNode;
  /** A short fact after the label, such as why the box is disabled. */
  note?: ReactNode;
  disabled?: boolean;
  className?: string;
};

/** An on/off choice with its label, for picking items from a list or turning one setting on. Checked is silver, never red. */
export function Checkbox({ checked, onCheckedChange, label, note, disabled, className }: CheckboxProps) {
  const id = useId();
  return (
    <span className={cx(styles.root, disabled && styles.disabled, className)}>
      <RadixCheckbox.Root
        id={id}
        className={styles.box}
        checked={checked}
        onCheckedChange={(next) => onCheckedChange(next === true)}
        disabled={disabled}
      >
        <RadixCheckbox.Indicator className={styles.indicator}>
          <Check aria-hidden="true" />
        </RadixCheckbox.Indicator>
      </RadixCheckbox.Root>
      <label htmlFor={id} className={styles.label}>
        {label}
        {note && <span className={styles.note}>{note}</span>}
      </label>
    </span>
  );
}
