import { useQueryClient } from "@tanstack/react-query";
import { CircleAlert } from "lucide-react";
import { type FormEvent, useState } from "react";
import { freezeEnvironment } from "../api/client";
import type { Environment } from "../api/contract";
import { queryKeys } from "../api/queries";
import { Button } from "../ui/Button";
import { Dialog, DialogClose, DialogContent, DialogFooter, DialogTrigger } from "../ui/Dialog";
import { Field } from "../ui/Field";
import { Input } from "../ui/Input";
import { SegmentedControl } from "../ui/SegmentedControl";
import { toast } from "../ui/Toast";
import styles from "./FreezeDialog.module.css";
import { refreshEnvironments } from "./refresh";

const durations = [
  { value: "open", label: "Until unfrozen", until: () => null },
  { value: "1h", label: "1 hour", until: () => new Date(Date.now() + 3_600_000).toISOString() },
  { value: "4h", label: "4 hours", until: () => new Date(Date.now() + 4 * 3_600_000).toISOString() },
  {
    value: "tomorrow",
    label: "Tomorrow 09:00 UTC",
    until: () => {
      const day = new Date();
      day.setUTCDate(day.getUTCDate() + 1);
      day.setUTCHours(9, 0, 0, 0);
      return day.toISOString();
    },
  },
] satisfies { value: string; label: string; until: () => string | null }[];

/** Stops releases entering an environment at once, with a reason people will read on every screen that shows it. */
export function FreezeDialog({ environment }: { environment: Environment }) {
  const queryClient = useQueryClient();
  const [open, setOpen] = useState(false);
  const [reason, setReason] = useState("");
  const [duration, setDuration] = useState("open");
  const [reasonError, setReasonError] = useState<string | null>(null);
  const [failure, setFailure] = useState<string | null>(null);
  const [pending, setPending] = useState(false);

  function handleOpenChange(next: boolean) {
    if (pending) return;
    if (next) {
      setReason("");
      setDuration("open");
      setReasonError(null);
      setFailure(null);
    }
    setOpen(next);
  }

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (reason.trim() === "") {
      setReasonError("Say why, so people know when it's safe to unfreeze.");
      return;
    }
    const until = (durations.find((d) => d.value === duration) ?? durations[0]).until();
    setPending(true);
    setFailure(null);
    try {
      const next = await freezeEnvironment(environment.name, { reason: reason.trim(), until });
      queryClient.setQueryData(queryKeys.environment(environment.name), next);
      refreshEnvironments(queryClient, environment.name);
      toast({ title: `${environment.name} is frozen`, tone: "success" });
      setOpen(false);
    } catch (error) {
      setFailure(error instanceof Error ? error.message : String(error));
    } finally {
      setPending(false);
    }
  }

  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogTrigger>
        <Button>Freeze now</Button>
      </DialogTrigger>
      <DialogContent
        title={`Freeze ${environment.name}?`}
        description="No release can enter until it's unfrozen. Running releases wait at their next step, and rollbacks still work."
        closeDisabled={pending}
      >
        <form className={styles.form} onSubmit={(e) => void submit(e)} noValidate>
          <Field label="Reason" hint="Shown wherever the freeze is." error={reasonError ?? undefined}>
            <Input
              value={reason}
              autoFocus
              placeholder="Incident 4121: payments latency"
              onChange={(e) => {
                setReason(e.target.value);
                setReasonError(null);
              }}
            />
          </Field>
          <div className={styles.until}>
            <span className={styles.label}>How long</span>
            <SegmentedControl
              size="sm"
              aria-label="How long the freeze lasts"
              value={duration}
              onValueChange={setDuration}
              options={durations.map((d) => ({ value: d.value, label: d.label }))}
            />
          </div>
          {failure !== null && (
            <p className={styles.error} role="alert">
              <CircleAlert aria-hidden="true" className={styles.errorIcon} />
              {failure}
            </p>
          )}
          <DialogFooter>
            <DialogClose>
              <Button variant="secondary" disabled={pending}>
                Cancel
              </Button>
            </DialogClose>
            <Button type="submit" variant="neutral" loading={pending}>
              Freeze {environment.name}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
