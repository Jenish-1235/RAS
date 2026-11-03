import type { ComponentProps } from "react";
import { cx } from "../lib/cx";
import styles from "./Kbd.module.css";

/** A keycap for a keyboard shortcut. One key per Kbd: render ⌘ and K as two, side by side. */
export function Kbd({ className, ...rest }: ComponentProps<"kbd">) {
  return <kbd className={cx(styles.kbd, className)} {...rest} />;
}
