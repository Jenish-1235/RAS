import { Tooltip as RadixTooltip } from "radix-ui";
import type { ReactElement, ReactNode } from "react";
import styles from "./Tooltip.module.css";

/**
 * Mount once at the app root. After one tooltip opens, the next opens
 * instantly, so scanning a toolbar doesn't wait on every icon.
 */
export function TooltipProvider({ children }: { children: ReactNode }) {
  return (
    <RadixTooltip.Provider delayDuration={400} skipDelayDuration={300}>
      {children}
    </RadixTooltip.Provider>
  );
}

export type TooltipSide = "top" | "right" | "bottom" | "left";

type TooltipProps = {
  content: ReactNode;
  /** Keys shown as keycaps after the content, such as ["⌘", "C"]. */
  shortcut?: string[];
  side?: TooltipSide;
  /** The trigger: one focusable element, such as an icon Button with an aria-label. */
  children: ReactElement;
};

/**
 * A short hint on hover or focus: what an icon button does, or its shortcut.
 * Never the only place important information lives; touch users can't hover.
 */
export function Tooltip({ content, shortcut, side = "top", children }: TooltipProps) {
  return (
    <RadixTooltip.Root>
      <RadixTooltip.Trigger asChild>{children}</RadixTooltip.Trigger>
      <RadixTooltip.Portal>
        <RadixTooltip.Content side={side} sideOffset={6} collisionPadding={8} className={styles.content}>
          {content}
          {shortcut && shortcut.length > 0 && (
            <span className={styles.keys}>
              {shortcut.map((key, i) => (
                // Keyed by position: a shortcut can repeat a key, such as ["G", "G"].
                <kbd key={i} className={styles.key}>
                  {key}
                </kbd>
              ))}
            </span>
          )}
        </RadixTooltip.Content>
      </RadixTooltip.Portal>
    </RadixTooltip.Root>
  );
}
