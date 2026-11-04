import { Tabs as RadixTabs } from "radix-ui";
import type { ComponentProps } from "react";
import { cx } from "../lib/cx";
import styles from "./Tabs.module.css";

/**
 * Switches between views of one thing, such as a release's waves, evidence
 * and events. For filtering a list, use SegmentedControl.
 */
export const Tabs = RadixTabs.Root;

/** The row of triggers, over a hairline. */
export function TabsList({ className, ...rest }: ComponentProps<typeof RadixTabs.List>) {
  return <RadixTabs.List className={cx(styles.list, className)} {...rest} />;
}

type TabsTriggerProps = ComponentProps<typeof RadixTabs.Trigger> & {
  /** What is behind the tab, shown in mono after the label. */
  count?: number;
};

/** One tab. The active one is underlined in silver. */
export function TabsTrigger({ count, className, children, ...rest }: TabsTriggerProps) {
  return (
    <RadixTabs.Trigger className={cx(styles.trigger, className)} {...rest}>
      {children}
      {count !== undefined && <span className={styles.count}>{count}</span>}
    </RadixTabs.Trigger>
  );
}

/** The panel shown while its trigger is active. */
export function TabsContent({ className, ...rest }: ComponentProps<typeof RadixTabs.Content>) {
  return <RadixTabs.Content className={cx(styles.content, className)} {...rest} />;
}
