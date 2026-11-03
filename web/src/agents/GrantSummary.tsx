import type { Grant } from "../api/contract";
import { formatDayAndClock, formatRelative } from "../lib/format";
import { useNow } from "../lib/useNow";
import { Badge } from "../ui/Badge";
import { Status } from "../ui/Status";
import styles from "./GrantSummary.module.css";

const day = new Intl.DateTimeFormat("en-GB", { day: "numeric", month: "short", timeZone: "UTC" });
const list = new Intl.ListFormat("en-GB", { style: "long", type: "conjunction" });
const soonMs = 7 * 24 * 60 * 60 * 1000;

/** One grant, read top to bottom as a sentence: "Can promote · on payments · in ring-0 → ring-1 · up to 25% traffic". */
export function GrantSummary({ grant }: { grant: Grant }) {
  const now = useNow();

  return (
    <div className={styles.grant}>
      <dl className={styles.terms}>
        <dt>Can</dt>
        <dd className={styles.chips}>
          {grant.actions.length === 0
            ? "only read"
            : grant.actions.map((action) => <Badge key={action}>{action}</Badge>)}
        </dd>
        <dt>on</dt>
        <dd>
          {grant.services === "all"
            ? "every service"
            : list.formatToParts(grant.services).map((part, i) =>
                part.type === "element" ? (
                  <span key={i} className={styles.mono}>
                    {part.value}
                  </span>
                ) : (
                  part.value
                ),
              )}
        </dd>
        <dt>in</dt>
        <dd className={styles.mono}>{grant.waves.length === 0 ? "no waves" : grant.waves.join(" → ")}</dd>
        <dt>up to</dt>
        <dd>
          <span className={styles.mono}>{grant.maxWeight}%</span> traffic
        </dd>
        <dt>when</dt>
        <dd>{grant.window ?? "Any time"}</dd>
      </dl>
      <GrantTerm grant={grant} now={now} />
    </div>
  );
}

/** Who granted it and how long it lasts. A grant close to expiring warns, so someone renews it before the agent stops. */
function GrantTerm({ grant, now }: { grant: Grant; now: number }) {
  const granted = (
    <>
      Granted by {grant.grantedBy.name} on{" "}
      <time dateTime={grant.grantedAt} title={formatDayAndClock(grant.grantedAt)}>
        {day.format(new Date(grant.grantedAt))}
      </time>
    </>
  );

  if (grant.expiresAt === null) {
    return <p className={styles.term}>{granted} · never expires</p>;
  }

  const relative = formatRelative(grant.expiresAt, now);
  const left = Date.parse(grant.expiresAt) - now;

  if (left <= soonMs) {
    // Close to the deadline the exact moment matters, so it is spelled out rather than left to a hover.
    return (
      <Status
        state="warning"
        size="sm"
        label={left <= 0 ? `Expired ${relative}` : `Expires ${relative}`}
        detail={
          <>
            <time dateTime={grant.expiresAt}>{formatDayAndClock(grant.expiresAt)}</time> · {granted}
          </>
        }
        className={styles.term}
      />
    );
  }
  return (
    <p className={styles.term}>
      {granted} · expires{" "}
      <time dateTime={grant.expiresAt} title={formatDayAndClock(grant.expiresAt)}>
        {relative}
      </time>
    </p>
  );
}
