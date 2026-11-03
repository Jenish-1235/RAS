import { Search, X } from "lucide-react";
import { useCallback, useRef, type ComponentProps } from "react";
import { cx } from "../lib/cx";
import { Input } from "./Input";
import { Kbd } from "./Kbd";
import styles from "./SearchInput.module.css";

type SearchInputProps = Omit<ComponentProps<typeof Input>, "value" | "onChange" | "type" | "mono" | "aria-label"> & {
  value: string;
  onValueChange: (value: string) => void;
  /** Required: a search box has no visible label. Say what it finds. */
  "aria-label": string;
  /** A key that focuses the box, shown as a hint while it is empty. The caller binds the key, focusing the box through ref. */
  shortcut?: string;
};

/**
 * A search box for filtering a list or finding something by name. It has no
 * visible label, so it is for searches whose purpose is obvious from the page.
 */
export function SearchInput({ value, onValueChange, shortcut, className, disabled, onKeyDown, ref, ...rest }: SearchInputProps) {
  const inputRef = useRef<HTMLInputElement>(null);
  // The clear button needs the input too, so the caller's ref is set alongside ours.
  const setRefs = useCallback(
    (node: HTMLInputElement | null) => {
      inputRef.current = node;
      if (typeof ref === "function") ref(node);
      else if (ref) ref.current = node;
    },
    [ref],
  );
  const canClear = value !== "" && !disabled;

  function clear() {
    onValueChange("");
    inputRef.current?.focus();
  }

  return (
    <span className={cx(styles.root, className)}>
      <Search className={styles.icon} aria-hidden="true" />
      <Input
        ref={setRefs}
        type="search"
        value={value}
        onChange={(e) => onValueChange(e.target.value)}
        onKeyDown={(e) => {
          // Not every browser clears a search box on Escape.
          if (e.key === "Escape" && canClear) onValueChange("");
          onKeyDown?.(e);
        }}
        disabled={disabled}
        aria-keyshortcuts={shortcut}
        {...rest}
      />
      {canClear ? (
        <button type="button" className={styles.clear} onClick={clear} aria-label="Clear search">
          <X aria-hidden="true" />
        </button>
      ) : (
        shortcut &&
        !disabled && (
          // Hidden from assistive tech: aria-keyshortcuts on the input announces it.
          <Kbd className={styles.shortcut} aria-hidden="true">
            {shortcut}
          </Kbd>
        )
      )}
    </span>
  );
}
