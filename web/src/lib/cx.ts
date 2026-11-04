/** Joins class names, skipping the falsy ones: cx(styles.row, isActive && styles.active). */
export function cx(...names: (string | false | null | undefined)[]): string {
  return names.filter(Boolean).join(" ");
}
