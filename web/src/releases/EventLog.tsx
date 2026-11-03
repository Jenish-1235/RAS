import type { ReleaseEvent } from "../api/contract";
import { formatTime } from "./format";
import styles from "./EventLog.module.css";

/** The release's ledger, newest first: every change, who made it and when. */
export function EventLog({ events }: { events: ReleaseEvent[] }) {
  return (
    <section aria-labelledby="events-title" className={styles.log}>
      <h2 id="events-title" className={styles.title}>
        Events
      </h2>
      <ol className={styles.list}>
        {events.map((e) => (
          <li key={e.id} className={styles.event}>
            <time dateTime={e.at} className={styles.time}>
              {formatTime(e.at)}
            </time>
            <span>{e.summary}</span>
            <span className={styles.actor}>
              {e.actor.name} ({e.actor.kind})
            </span>
          </li>
        ))}
      </ol>
    </section>
  );
}
