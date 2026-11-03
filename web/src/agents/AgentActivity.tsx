import { ChevronRight } from "lucide-react";
import { Link } from "react-router";
import type { Agent, AgentActionRecord } from "../api/contract";
import { ActorLabel } from "../releases/ActorLabel";
import { cx } from "../lib/cx";
import { formatDayAndClock, formatRelative } from "../lib/format";
import { useNow } from "../lib/useNow";
import { Card } from "../ui/Card";
import { Eyebrow } from "../ui/Eyebrow";
import { Status } from "../ui/Status";
import styles from "./AgentActivity.module.css";

const dayLabel = new Intl.DateTimeFormat("en-GB", {
  weekday: "short",
  day: "numeric",
  month: "short",
  timeZone: "UTC",
});
const dayMs = 24 * 60 * 60 * 1000;

type AgentActivityProps = {
  /** Newest first, as the API returns them. */
  records: AgentActionRecord[];
  agents: Agent[];
};

/** Every action agents took or tried, grouped by UTC day, with the policy decision and the skill version behind it. */
export function AgentActivity({ records, agents }: AgentActivityProps) {
  const now = useNow();
  const today = new Date(now).toISOString().slice(0, 10);
  const yesterday = new Date(now - dayMs).toISOString().slice(0, 10);

  // Records arrive newest first, so each UTC day's records are already contiguous.
  const days: { day: string; label: string; records: AgentActionRecord[] }[] = [];
  for (const record of records) {
    const day = new Date(record.at).toISOString().slice(0, 10);
    const last = days.at(-1);
    if (last?.day === day) {
      last.records.push(record);
      continue;
    }
    const label = day === today ? "Today" : day === yesterday ? "Yesterday" : dayLabel.format(new Date(day));
    days.push({ day, label, records: [record] });
  }

  return (
    <Card padding="none">
      {days.map(({ day, label, records: dayRecords }) => (
        <section key={day} aria-label={label}>
          <Eyebrow className={styles.day}>{label}</Eyebrow>
          <ul className={styles.rows}>
            {dayRecords.map((record) => (
              <li key={record.id}>
                <ActionRow record={record} agent={agents.find((a) => a.id === record.agentId)} now={now} />
              </li>
            ))}
          </ul>
        </section>
      ))}
    </Card>
  );
}

type ActionRowProps = {
  record: AgentActionRecord;
  /** Missing when the agent has since been removed; the record still names it by id. */
  agent: Agent | undefined;
  now: number;
};

function ActionRow({ record, agent, now }: ActionRowProps) {
  const content = (
    <>
      <time className={styles.time} dateTime={record.at} title={formatDayAndClock(record.at)}>
        {formatRelative(record.at, now)}
      </time>
      <div className={styles.body}>
        <span className={styles.who}>
          <ActorLabel actor={{ kind: "agent", id: record.agentId, name: agent?.name ?? record.agentId }} size="sm" />
        </span>
        <p className={styles.summary}>{record.summary}</p>
        <p className={styles.provenance}>
          {record.releaseId && <>{record.releaseId} · </>}
          {record.skill.name} <span title={record.skill.digest}>{shortDigest(record.skill.digest)}</span> ·{" "}
          {record.model}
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
