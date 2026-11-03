import { RotateCcw } from "lucide-react";
import { Button } from "../../ui/Button";
import { ConfirmDialog } from "../../ui/ConfirmDialog";
import { Dialog, DialogClose, DialogContent, DialogFooter, DialogTrigger } from "../../ui/Dialog";
import { Section, Specimen } from "../Section";
import styles from "./DialogSection.module.css";

const details: { term: string; value: string }[] = [
  { term: "Service", value: "checkout-api" },
  { term: "Version", value: "2.3.0" },
  { term: "Target", value: "eu-west-1" },
  { term: "Ring", value: "ring-1 of 3" },
  { term: "Approvers", value: "@release-managers" },
];

function rollBack() {
  return new Promise<void>((resolve) => setTimeout(resolve, 1200));
}

function promoteWithTimeout() {
  return new Promise<void>((_, reject) =>
    setTimeout(() => reject(new Error("eu-west-1 didn't respond. Nothing changed; try again.")), 1200),
  );
}

export function DialogSection() {
  return (
    <Section
      id="dialogs"
      number={10}
      title="Dialogs"
      rule="A confirmation names the object, states the consequence, and repeats the verb on the button."
    >
      <Specimen label="Dialog · details">
        <Dialog>
          <DialogTrigger>
            <Button variant="secondary">View release details</Button>
          </DialogTrigger>
          <DialogContent title="Release details" description="checkout-api 2.3.0, started by release-agent.">
            <dl className={styles.details}>
              {details.map((d) => (
                <div key={d.term} className={styles.row}>
                  <dt className={styles.term}>{d.term}</dt>
                  <dd className={styles.value}>{d.value}</dd>
                </div>
              ))}
            </dl>
            <DialogFooter>
              <DialogClose>
                <Button variant="secondary">Done</Button>
              </DialogClose>
            </DialogFooter>
          </DialogContent>
        </Dialog>
      </Specimen>
      <Specimen label="Dialog · no description">
        <Dialog>
          <DialogTrigger>
            <Button variant="secondary">View ring policy</Button>
          </DialogTrigger>
          <DialogContent title="Ring policy">
            <p>Each ring waits for its gates to pass for 10 minutes before the next one starts.</p>
            <DialogFooter>
              <DialogClose>
                <Button variant="secondary">Done</Button>
              </DialogClose>
            </DialogFooter>
          </DialogContent>
        </Dialog>
      </Specimen>
      <Specimen label="Confirm · danger · succeeds">
        <ConfirmDialog
          tone="danger"
          trigger={
            <Button variant="danger">
              <RotateCcw aria-hidden="true" /> Roll back eu-west-1
            </Button>
          }
          title="Roll back checkout-api in eu-west-1?"
          description="Traffic returns to 2.2.1 within seconds. ring-2 won't start."
          cancelLabel="Keep release"
          confirmLabel="Roll back eu-west-1"
          onConfirm={rollBack}
        />
        <p className={styles.note}>Confirm shows loading for 1.2s, then closes.</p>
      </Specimen>
      <Specimen label="Confirm · neutral · fails">
        <ConfirmDialog
          tone="neutral"
          trigger={<Button variant="neutral">Promote to ring-2</Button>}
          title="Promote checkout-api 2.3.0 to ring-2?"
          description="ring-2 starts serving 2.3.0 to 25% of eu-west-1 traffic. Gates keep watching error rate and latency."
          confirmLabel="Promote to ring-2"
          onConfirm={promoteWithTimeout}
        />
        <p className={styles.note}>Confirm fails after 1.2s; the error shows above the buttons.</p>
      </Specimen>
      <Specimen label="Disabled trigger">
        <Button variant="danger" disabled>
          <RotateCcw aria-hidden="true" /> Roll back eu-west-1
        </Button>
        <p className={styles.note}>Only @release-managers can roll back eu-west-1.</p>
      </Specimen>
    </Section>
  );
}
