import { X } from "lucide-react";
import { Dialog as RadixDialog } from "radix-ui";
import type { ReactElement, ReactNode } from "react";
import { Button } from "./Button";
import styles from "./Dialog.module.css";

/**
 * A modal dialog for focused work that interrupts the page: details, a short form.
 * Holds the open state; pass open and onOpenChange to control it.
 * For "are you sure" moments use ConfirmDialog instead.
 */
export const Dialog = RadixDialog.Root;

/** Opens the dialog. Takes one element, such as a Button, and gives it the trigger behavior. */
export function DialogTrigger({ children }: { children: ReactElement }) {
  return <RadixDialog.Trigger asChild>{children}</RadixDialog.Trigger>;
}

type DialogContentProps = {
  /** Names the dialog; screen readers announce it on open. */
  title: string;
  /** One or two sentences under the title, announced with it. */
  description?: ReactNode;
  /** Disables the close button; use it while an action that can't be interrupted runs. */
  closeDisabled?: boolean;
  children?: ReactNode;
};

/** The dialog panel: overlay, title, optional description, a close button and your content. */
export function DialogContent({ title, description, closeDisabled, children }: DialogContentProps) {
  return (
    <RadixDialog.Portal>
      <RadixDialog.Overlay className={styles.overlay} />
      <RadixDialog.Content
        className={styles.content}
        // Without a description Radix would point aria-describedby at nothing; opt out explicitly.
        {...(description === undefined && { "aria-describedby": undefined })}
      >
        <header className={styles.header}>
          <RadixDialog.Title className={styles.title}>{title}</RadixDialog.Title>
          {description !== undefined && (
            <RadixDialog.Description className={styles.description}>{description}</RadixDialog.Description>
          )}
        </header>
        {children}
        {/* Last in the DOM so initial focus lands on the content, not on Close. */}
        <RadixDialog.Close asChild>
          <Button
            variant="ghost"
            size="sm"
            iconOnly
            aria-label="Close"
            disabled={closeDisabled}
            className={styles.close}
          >
            <X aria-hidden="true" />
          </Button>
        </RadixDialog.Close>
      </RadixDialog.Content>
    </RadixDialog.Portal>
  );
}

/** The action row at the bottom of a dialog. Put the safe action first and the consequential one last. */
export function DialogFooter({ children }: { children: ReactNode }) {
  return <div className={styles.footer}>{children}</div>;
}

/** Closes the dialog. Takes one element, such as a Button, and gives it the close behavior. */
export function DialogClose({ children }: { children: ReactElement }) {
  return <RadixDialog.Close asChild>{children}</RadixDialog.Close>;
}
