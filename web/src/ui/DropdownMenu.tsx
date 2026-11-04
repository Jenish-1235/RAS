import { Check } from "lucide-react";
import { DropdownMenu as RadixMenu } from "radix-ui";
import type { ComponentProps, ReactElement, ReactNode } from "react";
import { cx } from "../lib/cx";
import styles from "./DropdownMenu.module.css";

/** A menu of actions or choices opened from a button. Holds the open state. */
export const DropdownMenu = RadixMenu.Root;

/** Opens the menu. Takes one element, such as a Button, and gives it the trigger behavior. */
export function DropdownMenuTrigger({ children }: { children: ReactElement }) {
  return <RadixMenu.Trigger asChild>{children}</RadixMenu.Trigger>;
}

/** The floating panel. Portalled, aligned to the trigger's start edge by default. */
export function DropdownMenuContent({
  className,
  sideOffset = 6,
  align = "start",
  collisionPadding = 8,
  ...rest
}: ComponentProps<typeof RadixMenu.Content>) {
  return (
    <RadixMenu.Portal>
      <RadixMenu.Content
        className={cx(styles.content, className)}
        sideOffset={sideOffset}
        align={align}
        collisionPadding={collisionPadding}
        {...rest}
      />
    </RadixMenu.Portal>
  );
}

type DropdownMenuItemProps = ComponentProps<typeof RadixMenu.Item> & {
  /** A decorative lucide icon before the label. */
  icon?: ReactNode;
  /** Display text for the keyboard shortcut, such as "⌘C". */
  shortcut?: string;
  /** danger: the item destroys or reverts something. Its label must say what. */
  tone?: "default" | "danger";
};

/** One action. Selecting it runs onSelect and closes the menu. */
export function DropdownMenuItem({
  icon,
  shortcut,
  tone = "default",
  className,
  children,
  ...rest
}: DropdownMenuItemProps) {
  return (
    <RadixMenu.Item className={cx(styles.item, tone === "danger" && styles.danger, className)} {...rest}>
      {icon && (
        <span className={styles.icon} aria-hidden="true">
          {icon}
        </span>
      )}
      <span className={styles.label}>{children}</span>
      {shortcut && <span className={styles.shortcut}>{shortcut}</span>}
    </RadixMenu.Item>
  );
}

/** A toggle inside a menu, such as a filter. The menu stays open so several can be picked. */
export function DropdownMenuCheckboxItem({
  className,
  children,
  onSelect,
  ...rest
}: ComponentProps<typeof RadixMenu.CheckboxItem>) {
  return (
    <RadixMenu.CheckboxItem
      className={cx(styles.item, className)}
      onSelect={(event) => {
        event.preventDefault();
        onSelect?.(event);
      }}
      {...rest}
    >
      <span className={styles.icon} aria-hidden="true">
        <RadixMenu.ItemIndicator className={styles.check}>
          <Check />
        </RadixMenu.ItemIndicator>
      </span>
      <span className={styles.label}>{children}</span>
    </RadixMenu.CheckboxItem>
  );
}

/** A mono eyebrow naming the group of items below it. Not selectable. */
export function DropdownMenuLabel({ className, ...rest }: ComponentProps<typeof RadixMenu.Label>) {
  return <RadixMenu.Label className={cx(styles.menuLabel, className)} {...rest} />;
}

/** A hairline between groups, such as before the destructive items. */
export function DropdownMenuSeparator({ className, ...rest }: ComponentProps<typeof RadixMenu.Separator>) {
  return <RadixMenu.Separator className={cx(styles.separator, className)} {...rest} />;
}
