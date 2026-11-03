import { ChevronRight } from "lucide-react";
import { Link } from "react-router";
import type { AgentActionRecord } from "../api/contract";
import { ActorLabel } from "../releases/ActorLabel";
import { cx } from "../lib/cx";
import { formatDay, formatDayAndClock, formatRelative, utcDay } from "../lib/format";
import { useNow } from "../lib/useNow";
import { Card } from "../ui/Card";
import { Eyebrow } from "../ui/Eyebrow";
import { Status } from "../ui/Status";
import styles from "./AgentActivity.module.css";

type AgentActivityProps = {
  /** Newest first, as the API returns them. */
  records: AgentActionRecord[];
};

/** Every action agents took or tried, grouped by UTC day, with the policy decision and the skill version behind it. */
export function AgentActivity({ records }: AgentActivityProps) {
  const now = useNow();

  // Records arrive newest first, so each UTC day's records are already contiguous.
  const days: { day: string; label: string; records: AgentActionRecord[] }[] = [];
  for (const record of records) {
    const day = utcDay(record.at);
    const last = days.at(-1);
    if (last?.day === day) {
      last.records.push(record);
      continue;
    }
    days.push({ day, label: formatDay(record.at, now), records: [record] });
  }

  return (
    <Card padding="none">
      {days.map(({ day, label, records: dayRecords }) => (
        <div key={day} className={styles.group}>
          <Eyebrow role="heading" aria-level={3} className={styles.day}>
            {label}
          </Eyebrow>
          <ul className={styles.rows}>
            {dayRecords.map((record) => (
              <li key={record.id}>
                <ActionRow record={record} now={now} />
              </li>
            ))}
          </ul>
        </div>
      ))}
    </Card>
  );
}

type ActionRowProps = {
  record: AgentActionRecord;
  now: number;
};

function ActionRow({ record, now }: ActionRowProps) {
  const content = (
    <>
      <time className={styles.time} dateTime={record.at} title={formatDayAndClock(record.at)}>
        {formatRelative(record.at, now)}
      </time>
      <div className={styles.body}>
        <span className={styles.who}>
          <ActorLabel actor={record.agent} size="sm" />
        </span>
        <p className={styles.summary}>{record.summary}</p>
        <p className={styles.provenance}>
          {record.releaseId && <span className={styles.token}>{record.releaseId}</span>}
          {record.releaseId && " · "}
          <span className={styles.token}>
            {record.skill.name} <span title={record.skill.digest}>{shortDigest(record.skill.digest)}</span>
          </span>
          {" · "}
          <span className={styles.token}>{record.model}</span>
        </p>
      </div>
      {record.outcome === "allowed" ? (
        <Status state="success" size="sm" label="Allowed" className={styles.outcome} />
      ) : (
        <Status
          state="warning"
          size="sm"
          label="Denied"
          detail={record.deniedReason ?? undefined}
          className={styles.outcome}
        />
      )}
    </>
  );

  if (record.releaseId === null) {
    return <div className={styles.row}>{content}</div>;
  }
  return (
    <Link to={`/releases/${record.releaseId}`} className={cx(styles.row, styles.link)}>
      {content}
      <ChevronRight className={styles.chevron} aria-hidden="true" />
    </Link>
  );
}

/** "sha256:4c1f0e9a7b2d" → "4c1f0e9": enough to tell two skill versions apart. */
function shortDigest(digest: string): string {
  return digest.slice(digest.indexOf(":") + 1).slice(0, 7);
}
