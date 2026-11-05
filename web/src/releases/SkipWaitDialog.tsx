import { CircleAlert, FastForward } from "lucide-react";
import { type FormEvent, useState } from "react";
import type { Release } from "../api/contract";
import { Button } from "../ui/Button";
import { Dialog, DialogClose, DialogContent, DialogFooter, DialogTrigger } from "../ui/Dialog";
import { Field } from "../ui/Field";
import { Input } from "../ui/Input";
import styles from "./SkipWaitDialog.module.css";

/** Ending a soak or canary hold early, with the reason recorded. Checks still run; tests and approvals can't be skipped. */
export function SkipWaitDialog({ release, onSkip }: { release: Release; onSkip: (reason: string) => Promise<void> }) {
  const [open, setOpen] = useState(false);
  const [reason, setReason] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [pending, setPending] = useState(false);

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (reason.trim() === "") {
      setError("Say why it can't wait. The reason stays with the release.");
      return;
    }
    setPending(true);
    setError(null);
    try {
      await onSkip(reason.trim());
      setOpen(false);
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : String(failure));
    } finally {
      setPending(false);
    }
  }

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (pending) return;
        if (next) {
          setReason("");
          setError(null);
        }
        setOpen(next);
      }}
    >
      <DialogTrigger>
        <Button variant="secondary">
          <FastForward aria-hidden="true" /> End wait early
        </Button>
      </DialogTrigger>
      <DialogContent
        title={`End the wait for ${release.serviceId} ${release.version.tag}?`}
        description="The current hold ends now and the next step starts. Its checks still run, and a failing check still rolls the stage back. Only people can do this; agents never can."
        closeDisabled={pending}
      >
        <form className={styles.form} onSubmit={(e) => void submit(e)} noValidate>
          <Field label="Why can't it wait?" hint="Recorded with the release and shown in its history.">
            <Input value={reason} autoFocus placeholder="Customer fix; ring-1 has been clean for 30 minutes" onChange={(e) => setReason(e.target.value)} />
          </Field>
          {error && (
            <p className={styles.error} role="alert">
              <CircleAlert aria-hidden="true" className={styles.errorIcon} />
              {error}
            </p>
          )}
          <DialogFooter>
            <DialogClose>
              <Button variant="secondary" disabled={pending}>
                Keep waiting
              </Button>
            </DialogClose>
            <Button type="submit" variant="neutral" loading={pending}>
              End wait
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
