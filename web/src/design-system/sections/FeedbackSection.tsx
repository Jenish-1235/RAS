import { Button } from "../../ui/Button";
import { Notice } from "../../ui/Notice";
import { toast } from "../../ui/Toast";
import { Section, Specimen } from "../Section";
import styles from "./FeedbackSection.module.css";

export function FeedbackSection() {
  return (
    <Section
      id="feedback"
      number={11}
      title="Feedback"
      rule="Toasts confirm what just happened and what it means. Notices stay on the page until the situation changes."
    >
      <Specimen label="Toast · success">
        <Button
          onClick={() =>
            toast({
              tone: "success",
              title: "Approved ring-2",
              description: "us-east-1 switches to 2.3.0 now. asia-south1 follows after its checks.",
            })
          }
        >
          Show success toast
        </Button>
      </Specimen>
      <Specimen label="Toast · danger">
        <Button
          onClick={() =>
            toast({
              tone: "danger",
              title: "Couldn't pause the release",
              description: "eu-west-1 didn't respond. Nothing changed.",
            })
          }
        >
          Show danger toast
        </Button>
      </Specimen>
      <Specimen label="Toast · neutral">
        <Button
          onClick={() =>
            toast({
              title: "Handed off to release-agent",
              description: "It watches the ring-2 checks and asks @release-managers before promoting.",
            })
          }
        >
          Show neutral toast
        </Button>
        <Button onClick={() => toast({ title: "Copied 2.3.0 release notes" })}>Show title-only toast</Button>
      </Specimen>
      <Specimen label="Notice · info">
        <div className={styles.notice}>
          <Notice tone="info" title="ring-3 opens at 14:00 UTC">
            release-agent holds checkout-api 2.3.0 on ring-2 until the change window opens.
          </Notice>
        </div>
      </Specimen>
      <Specimen label="Notice · success">
        <div className={styles.notice}>
          <Notice tone="success" title="All checks passed on ring-2">
            Error rate and p99 latency stayed inside budget for 30 minutes. ring-3 can start.
          </Notice>
        </div>
      </Specimen>
      <Specimen label="Notice · warning">
        <div className={styles.notice}>
          <Notice
            tone="warning"
            title="Approval expires in 2 hours"
            action={<Button size="sm">Ask again</Button>}
          >
            @release-managers approved ring-2 at 09:12. Promote before 11:12 or the approval lapses.
          </Notice>
        </div>
      </Specimen>
      <Specimen label="Notice · danger · red moment">
        <div className={styles.notice}>
          <Notice
            tone="danger"
            title="Git revert needed"
            action={
              <Button variant="neutral" size="sm">
                Revert c9f1e2a
              </Button>
            }
          >
            Traffic is back on 1.13.4, but Git still declares 1.14.0. Revert commit c9f1e2a to finish the rollback.
          </Notice>
        </div>
      </Specimen>
    </Section>
  );
}
