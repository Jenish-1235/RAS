import { Copy } from "lucide-react";
import type { Target } from "../api/contract";
import { useTargets } from "../api/queries";
import { formatDayAndClock, formatRelative } from "../lib/format";
import { useNow } from "../lib/useNow";
import { Button } from "../ui/Button";
import { Card } from "../ui/Card";
import { Notice } from "../ui/Notice";
import { Page, PageHeader } from "../ui/Page";
import { Skeleton } from "../ui/Skeleton";
import { StatusDot } from "../ui/StatusDot";
import { toast } from "../ui/Toast";
import { KindIcon } from "./KindIcon";
import { readinessStatus } from "./target";
import styles from "./TargetsScreen.module.css";

/** Every place RAS deploys to. What can't take a release comes first, with its fix. */
export function TargetsScreen() {
  const targets = useTargets();
  const now = useNow();

  if (targets.isError) {
    return (
      <Page>
        <PageHeader title="Targets" documentTitle="Targets" />
        <Notice tone="danger" title="Couldn't load targets" action={<Button onClick={() => void targets.refetch()}>Try again</Button>}>
          {targets.error.message}
        </Notice>
      </Page>
    );
  }

  const all = targets.data;
  const problems = all?.filter((t) => t.readiness.status !== "ready") ?? [];

  return (
    <Page>
      <PageHeader
        title="Targets"
        documentTitle="Targets"
        meta={all && `${all.length - problems.length} of ${all.length} ready`}
      />

      {!all ? (
        <Skeleton height="var(--space-16)" radius="md" />
      ) : (
        <div className={styles.stack}>
          {problems.map((target) => (
            <Problem key={target.id} target={target} />
          ))}
          <Card padding="none">
            {all.map((target) => {
              const status = readinessStatus[target.readiness.status];
              return (
                <div key={target.id} className={styles.row}>
                  <KindIcon kind={target.kind} className={styles.icon} />
                  <span className={styles.name}>{target.name}</span>
                  <span className={styles.muted}>{target.location}</span>
                  <span className={styles.muted}>{target.driver}</span>
                  <span className={styles.status}>
                    <StatusDot state={status.state} />
                    {status.label}
                  </span>
                  <time className={styles.seen} dateTime={target.lastSeenAt} title={`Last seen ${formatDayAndClock(target.lastSeenAt)}`}>
                    {formatRelative(target.lastSeenAt, now)}
                  </time>
                </div>
              );
            })}
          </Card>
        </div>
      )}
    </Page>
  );
}

/** A target that can't take releases: why, and the exact fix when there is one. */
function Problem({ target }: { target: Target }) {
  const { readiness } = target;
  if (readiness.status === "ready") return null;
  const fix = readiness.status === "needs-setup" ? readiness.fix : null;

  async function copy(text: string) {
    try {
      await navigator.clipboard.writeText(text);
      toast({ title: "Command copied", tone: "success" });
    } catch {
      toast({ title: "Couldn't copy", description: "Select the command and copy it by hand.", tone: "danger" });
    }
  }

  return (
    <Card padding="lg" className={styles.problem}>
      <p className={styles.problemHead}>
        <StatusDot state={readinessStatus[readiness.status].state} />
        <span className={styles.name}>{target.name}</span>
        <span className={styles.muted}>{readiness.reason}</span>
      </p>
      {fix && (
        <div className={styles.fix}>
          <pre className={styles.command}>{fix}</pre>
          <Button iconOnly size="sm" variant="ghost" aria-label="Copy command" onClick={() => void copy(fix)}>
            <Copy aria-hidden="true" />
          </Button>
        </div>
      )}
    </Card>
  );
}
