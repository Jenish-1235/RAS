import { Activity } from "lucide-react";
import { useId } from "react";
import { useReleaseEvents } from "../api/queries";
import { formatDayAndClock, formatRelative } from "../lib/format";
import { useNow } from "../lib/useNow";
import { Button } from "../ui/Button";
import { Card } from "../ui/Card";
import { EmptyState } from "../ui/EmptyState";
import { Eyebrow } from "../ui/Eyebrow";
import { Notice } from "../ui/Notice";
import { Skeleton } from "../ui/Skeleton";
import { ActorLabel } from "./ActorLabel";
import styles from "./EventLog.module.css";

/** The release's ledger, newest first: when, who, and what changed. */
export function EventLog({ releaseId }: { releaseId: string }) {
  const events = useReleaseEvents(releaseId);
  const now = useNow();
  const id = useId();

  return (
    <Card as="article" padding="none" aria-labelledby={id}>
      <div className={styles.header}>
        <Eyebrow id={id} role="heading" aria-level={2}>
          Events
        </Eyebrow>
        {events.data && <span className={styles.count}>{events.data.length}</span>}
      </div>

      {events.isPending && (
        <div aria-busy="true" aria-label="Loading events">
          {[1, 2, 3, 4].map((row) => (
            <div key={row} className={styles.event}>
              <Skeleton width="48px" height="12px" />
              <div className={styles.body}>
                <Skeleton width="110px" height="12px" />
                <Skeleton width="90%" height="12px" />
              </div>
            </div>
          ))}
        </div>
      )}

      {events.isError && (
        <div className={styles.padded}>
          <Notice
            tone="danger"
            title="Couldn't load the events"
            action={
              <Button size="sm" loading={events.isFetching} onClick={() => void events.refetch()}>
                Try again
              </Button>
            }
          >
            {events.error.message}
          </Notice>
        </div>
      )}

      {events.data?.length === 0 && (
        <EmptyState icon={<Activity />} title="No events yet" size="sm">
          Every change to this release is recorded here with who made it, whether a person, an agent or RAS.
        </EmptyState>
      )}

      {events.data && events.data.length > 0 && (
        <ol className={styles.list}>
          {events.data.map((event) => (
            <li key={event.id} className={styles.event}>
              <time className={styles.time} dateTime={event.at} title={formatDayAndClock(event.at)}>
                {formatRelative(event.at, now)}
              </time>
              <div className={styles.body}>
                <ActorLabel actor={event.actor} size="sm" />
                <p className={styles.summary}>{event.summary}</p>
              </div>
            </li>
          ))}
        </ol>
      )}
    </Card>
  );
}
