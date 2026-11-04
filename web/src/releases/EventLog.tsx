import { useState } from "react";
import { useReleaseEvents } from "../api/queries";
import { formatDayAndClock, formatRelative } from "../lib/format";
import { useNow } from "../lib/useNow";
import { Button } from "../ui/Button";
import { Card } from "../ui/Card";
import { Notice } from "../ui/Notice";
import { Skeleton } from "../ui/Skeleton";
import { ActorLabel } from "./ActorLabel";
import styles from "./EventLog.module.css";

const shownAtFirst = 4;

/** The release's ledger, newest first: when, who, and what changed. */
export function EventLog({ releaseId }: { releaseId: string }) {
  const events = useReleaseEvents(releaseId);
  const now = useNow();
  const [all, setAll] = useState(false);

  if (events.isError) {
    return (
      <Notice tone="danger" title="Couldn't load activity" action={<Button onClick={() => void events.refetch()}>Try again</Button>}>
        {events.error.message}
      </Notice>
    );
  }
  if (!events.data) return <Skeleton height="var(--space-16)" radius="md" />;
  if (events.data.length === 0) return <p className={styles.quiet}>Nothing has happened yet.</p>;

  const shown = all ? events.data : events.data.slice(0, shownAtFirst);

  return (
    <Card padding="none">
      <ol className={styles.list}>
        {shown.map((event) => (
          <li key={event.id} className={styles.event}>
            <time className={styles.time} dateTime={event.at} title={formatDayAndClock(event.at)}>
              {formatRelative(event.at, now)}
            </time>
            <p className={styles.summary}>{event.summary}</p>
            <ActorLabel actor={event.actor} size="sm" />
          </li>
        ))}
      </ol>
      {events.data.length > shownAtFirst && (
        <button type="button" className={styles.more} onClick={() => setAll(!all)}>
          {all ? "Show less" : `Show all ${events.data.length}`}
        </button>
      )}
    </Card>
  );
}
