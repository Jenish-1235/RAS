import { ChevronRight, Plus, Server } from "lucide-react";
import { Link } from "react-router";
import type { Target } from "../api/contract";
import { useTargets } from "../api/queries";
import { formatDayAndClock, formatRelative } from "../lib/format";
import { useNow } from "../lib/useNow";
import { Button } from "../ui/Button";
import { Card } from "../ui/Card";
import { EmptyState } from "../ui/EmptyState";
import { Notice } from "../ui/Notice";
import { Page, PageHeader } from "../ui/Page";
import { Skeleton } from "../ui/Skeleton";
import { StatusDot } from "../ui/StatusDot";
import { KindBadge } from "./KindIcon";
import { targetStatus } from "./target";
import styles from "./TargetsScreen.module.css";

const connect = (
  <Button asChild variant="neutral">
    <Link to="/targets/connect">
      <Plus aria-hidden="true" /> Connect target
    </Link>
  </Button>
);

/** Every place RAS deploys to. Targets that can't take releases come first. */
export function TargetsScreen() {
  const targets = useTargets();
  const now = useNow();

  if (targets.isError) {
    return (
      <Page>
        <PageHeader title="Targets" documentTitle="Targets" actions={connect} />
        <Notice tone="danger" title="Couldn't load targets" action={<Button onClick={() => void targets.refetch()}>Try again</Button>}>
          {targets.error.message}
        </Notice>
      </Page>
    );
  }

  const all = targets.data;
  const ready = all?.filter((t) => t.status === "ready").length ?? 0;
  // Anything that isn't taking releases reads first; the rest keep their order.
  const sorted = all && [...all.filter((t) => t.status !== "ready"), ...all.filter((t) => t.status === "ready")];

  return (
    <Page>
      <PageHeader title="Targets" documentTitle="Targets" meta={all && `${ready} of ${all.length} ready`} actions={connect} />

      {!sorted ? (
        <Skeleton height="var(--space-16)" radius="md" />
      ) : sorted.length === 0 ? (
        <EmptyState icon={<Server />} title="No targets yet" action={connect}>
          Connect a Cloudflare account or your own servers. Releases deploy to targets.
        </EmptyState>
      ) : (
        <Card padding="none">
          {sorted.map((target) => (
            <TargetLine key={target.id} target={target} now={now} />
          ))}
        </Card>
      )}
    </Page>
  );
}

function TargetLine({ target, now }: { target: Target; now: number }) {
  const status = targetStatus[target.status];

  return (
    <Link to={`/targets/${target.id}`} className={styles.line}>
      <span className={styles.name}>{target.name}</span>
      <span className={styles.muted}>{target.statusReason ?? target.location}</span>
      <span className={styles.kind}>
        <KindBadge kind={target.kind} />
      </span>
      <span className={styles.status}>
        <StatusDot state={status.state} />
        {status.label}
      </span>
      <span className={styles.seen}>
        {target.lastSeenAt && (
          <time dateTime={target.lastSeenAt} title={`Last seen ${formatDayAndClock(target.lastSeenAt)}`}>
            {formatRelative(target.lastSeenAt, now)}
          </time>
        )}
      </span>
      <ChevronRight className={styles.chevron} aria-hidden="true" />
    </Link>
  );
}
