import { CircleAlert } from "lucide-react";
import { VisuallyHidden } from "radix-ui";
import { useState, type ReactElement, type ReactNode } from "react";
import { Button } from "./Button";
import styles from "./ConfirmDialog.module.css";
import { Dialog, DialogClose, DialogContent, DialogFooter, DialogTrigger } from "./Dialog";

type ConfirmDialogProps = {
  /** The element that opens the confirmation, usually a Button. */
  trigger: ReactElement;
  /** A question naming the object: "Roll back checkout-api in eu-west-1?" */
  title: string;
  /** The consequence in plain words. */
  description: ReactNode;
  /** Repeats the verb from the title: "Roll back eu-west-1". */
  confirmLabel: string;
  cancelLabel?: string;
  /** danger for actions that take something away; neutral for ones that only move forward. */
  tone: "danger" | "neutral";
  /** May return a promise: the dialog waits for it, closes on success and shows the error message on failure. */
  onConfirm: () => void | Promise<void>;
};

/**
 * Asks before a consequential action runs. Use it for anything that changes
 * production or can't be undone; the dialog can't be dismissed while the action runs.
 */
export function ConfirmDialog({
  trigger,
  title,
  description,
  confirmLabel,
  cancelLabel = "Cancel",
  tone,
  onConfirm,
}: ConfirmDialogProps) {
  const [open, setOpen] = useState(false);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string | null>(null);

  function handleOpenChange(next: boolean) {
    // Escape, the overlay and the close button all route here; none may close a running action.
    if (pending) return;
    if (next) setError(null);
    setOpen(next);
  }

  async function confirm() {
    setPending(true);
    setError(null);
    try {
      await onConfirm();
      setOpen(false);
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : String(reason));
    } finally {
      setPending(false);
    }
  }

  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogTrigger>{trigger}</DialogTrigger>
      <DialogContent title={title} description={description} closeDisabled={pending}>
        {error !== null && (
          <p className={styles.error} role="alert">
            <CircleAlert aria-hidden="true" className={styles.errorIcon} />
            {error}
          </p>
        )}
        {/* The busy button keeps its name; this tells screen readers the action started. */}
        <VisuallyHidden.Root aria-live="polite">{pending ? `${confirmLabel}…` : ""}</VisuallyHidden.Root>
        <DialogFooter>
          <DialogClose>
            <Button variant="secondary" disabled={pending}>
              {cancelLabel}
            </Button>
          </DialogClose>
          <Button variant={tone} loading={pending} onClick={confirm}>
            {confirmLabel}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
